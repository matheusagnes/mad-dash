package agents

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/access"
	"app/api"
	"app/audit"
	"app/engine/failure"
	"app/engine/ordered"
	"app/models"
	"app/prints"
	"app/tenant"
	"app/tools"
)

// Serve speaks MCP. It keeps nothing between two requests, so any server can take the next
// one.
func Serve(r *web.Request) *web.Response {
	// The protocol wants clients to say that they read both, and a script may forget. What
	// they get is always JSON.
	r.Header.Set("Accept", "application/json, text/event-stream")
	may, err := allowance(r)
	if err != nil {
		return web.Fail(err)
	}
	answer := &answer{header: http.Header{}}
	mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server(r, may) }, &mcp.StreamableHTTPOptions{
		Stateless: true, JSONResponse: true, PropagateRequestCancellation: true,
		// It is for servers without a password that a page could reach through the browser.
		// A page does not have the token, and behind a proxy every request comes from here.
		DisableLocalhostProtection: true,
	}).ServeHTTP(answer, r.Request)

	answer.header.Del("Cache-Control") // there is one for the whole API

	if may.missing != "" {
		// The program can ask the person for more, and has to hear it from the protocol.
		answer.status = http.StatusForbidden
		answer.header.Set("WWW-Authenticate", access.Challenge(r, "insufficient_scope", string(may.missing)))
	}

	return &web.Response{Status: answer.status, Header: answer.header, Body: answer.body.Bytes()}
}

// may is what a token lets a program do, whatever the role of the person allows.
type may struct {
	token *models.AgentToken
	// group are the tools of the groups of the person, or nil when none of them says.
	group []string
	// missing is the scope that a call would have needed.
	missing tools.Scope
}

func allowance(r *web.Request) (*may, error) {
	allowed := &may{token: access.AgentToken(r)}
	// Administrators are above their groups, as for downloads.
	if tenant.Role(r).Includes(models.Admin) {
		return allowed, nil
	}
	groups, err := tenant.Query[models.AccessGroup](r).WhereNotNull("agent_tools").
		WhereIn("id", db.Table("access_group_members").WhereEq("organization_id", tenant.Organization(r).ID).
			WhereEq("user_id", tenant.UserID(r)).Select("access_group_id")).Get(r)
	for i := range groups {
		// Together they allow what any of them does. An empty list is a choice too.
		allowed.group = append(append([]string{}, allowed.group...), groups[i].AgentTools.V...)
	}

	return allowed, err
}

// refuses says why a tool is not allowed, or "".
func (m *may) refuses(tool *tools.Tool) string {
	switch {
	case m.token.Scopes != nil && !slices.Contains(m.token.Scopes.V, string(tool.Scope())):
		return "insufficient_scope"
	case m.token.Scopes == nil && m.token.AllowedTools == nil && tool.MustBeChosen(),
		m.token.AllowedTools != nil && !slices.Contains(m.token.AllowedTools.V, tool.Name):
		return "tool_not_allowed"
	case m.group != nil && !slices.Contains(m.group, tool.Name):
		return "not_for_group"
	default:
		return ""
	}
}

var refusals = map[string]string{
	"insufficient_scope": "The person who connected this program did not allow it to call `%s`. They can connect it again and allow more.",
	"tool_not_allowed":   "This MCP token is not allowed to call `%s`. Its allowlist is set where the token was created, in Settings › MCP.",
	"not_for_group":      "An administrator does not let the group of this person call `%s` through MCP.",
}

// answer keeps what the protocol writes, to go through the middleware as any other.
type answer struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (a *answer) Header() http.Header { return a.header }

func (a *answer) WriteHeader(status int) {
	if a.status == 0 {
		a.status = status
	}
}

func (a *answer) Write(text []byte) (int, error) {
	a.WriteHeader(http.StatusOK)

	return a.body.Write(text)
}

// server is what one token can use, for one request.
func server(r *web.Request, allowed *may) *mcp.Server {
	of := tenant.Organization(r).Assistant()

	s := mcp.NewServer(&mcp.Implementation{Name: "mad-dash", Version: "1.0.0"}, &mcp.ServerOptions{
		Instructions: of.Guide(tools.Instructions(), of.Instructions),
		Capabilities: &mcp.ServerCapabilities{
			Tools: &mcp.ToolCapabilities{}, Resources: &mcp.ResourceCapabilities{}, Prompts: &mcp.PromptCapabilities{},
		},
	})
	for i := range tools.All {
		tool := &tools.All[i]
		var about mcp.Meta
		if tool.Draws {
			about = mcp.Meta{"ui": map[string]any{"resourceUri": tools.ChartURI}}
		}
		s.AddTool(&mcp.Tool{
			Meta: about, Name: tool.Name, Description: tool.Description, InputSchema: tool.Schema(),
			Annotations: &mcp.ToolAnnotations{
				ReadOnlyHint: tool.Scope() == tools.ToRead, DestructiveHint: &tool.Destructive, OpenWorldHint: new(false),
			},
		}, func(_ context.Context, asked *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			result := use(r, allowed, tool, jsontext.Value(asked.Params.Arguments))

			content := []mcp.Content{&mcp.TextContent{Text: string(result.JSON)}}
			if picture := drawn(r, result.Drawing); picture != nil {
				content = append(content, picture)
			}

			return &mcp.CallToolResult{Content: content, IsError: result.Code != ""}, nil
		})
	}
	s.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, request mcp.Request) (result mcp.Result, err error) {
			defer func() {
				// This is another goroutine, where a panic takes the whole server down.
				if panicked := recover(); panicked != nil {
					slog.ErrorContext(r, "MCP panicked.", "method", method, "panic", panicked, "stack", string(debug.Stack()))
					err = errors.New("unexpected error")
				}
			}()
			result, err = next(ctx, method, request)
			// To read about what will be refused only takes room from the agent. Asking for
			// it anyway still gets the reason.
			if listed, ok := result.(*mcp.ListToolsResult); ok && err == nil {
				listed.Tools = slices.DeleteFunc(listed.Tools, func(t *mcp.Tool) bool {
					tool := tools.Find(t.Name)

					return allowed.refuses(tool) != "" || !tenant.Role(r).Includes(tool.Minimum)
				})
			}

			return result, err
		}
	})
	for _, reference := range tools.References {
		s.AddResource(&mcp.Resource{
			URI: reference.URI(), Name: reference.Name, Description: reference.Description, MIMEType: "text/markdown",
		}, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{
				{URI: reference.URI(), MIMEType: "text/markdown", Text: reference.Text()},
			}}, nil
		})
	}
	s.AddResource(&mcp.Resource{
		URI: tools.ChartURI, Name: "chart", Description: "Shows a card that a tool drew.", MIMEType: chartType,
	}, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{
			URI: tools.ChartURI, MIMEType: chartType, Text: tools.ChartPage,
			// The picture comes in the answer: the page has nothing to ask from anybody.
			Meta: mcp.Meta{"ui": map[string]any{"csp": map[string]any{}, "prefersBorder": true}},
		}}}, nil
	})
	s.AddPrompt(&mcp.Prompt{
		Name: "build_dashboard", Description: "Build a whole dashboard from what it should answer, in plain words.",
		Arguments: []*mcp.PromptArgument{
			{Name: "brief", Description: "What the dashboard should answer.", Required: true},
			{Name: "dataSourceUlid", Description: "The connection. Leave it out to let the agent choose."},
		},
	}, func(_ context.Context, asked *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		sent := asked.Params.Arguments

		return &mcp.GetPromptResult{Messages: []*mcp.PromptMessage{
			{Role: "user", Content: &mcp.TextContent{Text: tools.BuildDashboard(sent["brief"], sent["dataSourceUlid"])}},
		}}, nil
	})

	return s
}

// chartType is how MCP Apps calls a page.
const chartType = "text/html;profile=mcp-app"

// drawn is the chart of a card as a picture for the person, or nil when it is not one. The
// numbers are in the text, so the answer is good without it.
func drawn(r *web.Request, written jsontext.Value) mcp.Content {
	if written == nil {
		return nil
	}
	picture, err := prints.Sent(r, written, r.User[models.User]().Locale)
	if err != nil {
		slog.WarnContext(r, "A card could not be drawn for an agent.", "error", err)
	}
	if len(picture) == 0 {
		return nil
	}

	return &mcp.ImageContent{Data: picture, MIMEType: "image/png", Annotations: &mcp.Annotations{Audience: []mcp.Role{"user"}}}
}

// use runs a tool and writes down that it did.
func use(r *web.Request, allowed *may, tool *tools.Tool, arguments jsontext.Value) tools.Result {
	began := date.Now(r)
	var result tools.Result
	// Before the role: asking an administrator would not help.
	if reason := allowed.refuses(tool); reason != "" {
		if reason == "insufficient_scope" {
			allowed.missing = tool.Scope()
		}
		result = tools.Refuse(r, api.Fail(http.StatusForbidden, api.AuthForbidden, fmt.Sprintf(refusals[reason], tool.Name),
			failure.Details("tool", tool.Name, "reason", reason)))
	} else {
		result = tool.Run(r, arguments)
	}

	call := &models.AgentCall{
		TokenID: allowed.token.ID, Tool: tool.Name, OK: result.Code == "", CreatedAt: began,
		DurationMS: new(int64(date.Now(r).Sub(began) / time.Millisecond)), ArgsSummary: summary(arguments),
	}
	if result.Code != "" {
		call.ErrorCode = &result.Code
	}
	// Whoever hung up still did it.
	if err := tenant.Create(context.WithoutCancel(r), call); err != nil {
		slog.ErrorContext(r, "What an agent did is missing from its log.", "tool", tool.Name, "error", err)
	}
	if result.Code == "" && tool.Scope() != tools.ToRead {
		if err := audit.Record(context.WithoutCancel(r), models.AgentActed, named(allowed.token.Name),
			audit.Details{"tool": tool.Name, "about": subjects(arguments)}); err != nil {
			slog.ErrorContext(r, "What an agent changed is missing from the audit trail.", "tool", tool.Name, "error", err)
		}
	}

	return result
}

// subjects are the names of what a call was about, as the agent wrote them: a ulid for what
// exists, and the name of what it made.
func subjects(arguments jsontext.Value) []string {
	var sent map[string]jsontext.Value
	if json.Unmarshal(arguments, &sent) != nil {
		return nil
	}
	var about []string
	for _, name := range slices.Sorted(maps.Keys(sent)) {
		var value string
		if (name == "name" || name == "title" || strings.HasSuffix(name, "Ulid")) && json.Unmarshal(sent[name], &value) == nil && value != "" {
			about = append(about, string([]rune(value)[:min(80, len([]rune(value)))]))
		}
	}

	return about
}

var secret = regexp.MustCompile(`(?i)pass|secret|token|key`)

const longestSummary = 500

// summary tells what a call was about, and is not enough to repeat it: a document is only
// its size.
func summary(arguments jsontext.Value) *string {
	decoded, _ := ordered.Decode(arguments)
	sent, ok := decoded.(*ordered.Map)
	if !ok || sent.Len() == 0 {
		return nil
	}
	short := &ordered.Map{} // in the order they were sent
	for name, value := range sent.All() {
		switch document, err := json.Marshal(value); {
		case secret.MatchString(name):
			short.Set(name, "[redacted]")
		case err == nil && (document[0] == '{' || document[0] == '['):
			short.Set(name, fmt.Sprintf("[%d bytes]", len(document)))
		default:
			short.Set(name, value)
		}
	}
	written, err := json.Marshal(short)
	if err != nil {
		return nil
	}
	if text := []rune(string(written)); len(text) > longestSummary {
		written = []byte(string(text[:longestSummary]))
	}

	return new(string(written))
}
