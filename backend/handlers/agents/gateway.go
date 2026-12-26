package agents

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"runtime/debug"
	"slices"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.laravel.com/date"
	"go.laravel.com/web"

	"app/access"
	"app/api"
	"app/engine/failure"
	"app/engine/ordered"
	"app/models"
	"app/tenant"
	"app/tools"
)

// Serve speaks MCP. It keeps nothing between two requests, so any server can take the next
// one.
func Serve(r *web.Request) *web.Response {
	// The protocol wants clients to say that they read both, and a script may forget. What
	// they get is always JSON.
	r.Header.Set("Accept", "application/json, text/event-stream")
	answer := &answer{header: http.Header{}}
	mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server(r) }, &mcp.StreamableHTTPOptions{
		Stateless: true, JSONResponse: true, PropagateRequestCancellation: true,
		// It is for servers without a password that a page could reach through the browser.
		// A page does not have the token, and behind a proxy every request comes from here.
		DisableLocalhostProtection: true,
	}).ServeHTTP(answer, r.Request)

	answer.header.Del("Cache-Control") // there is one for the whole API

	return &web.Response{Status: answer.status, Header: answer.header, Body: answer.body.Bytes()}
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
func server(r *web.Request) *mcp.Server {
	token := access.AgentToken(r)
	of := tenant.Organization(r).Assistant()

	s := mcp.NewServer(&mcp.Implementation{Name: "mad-dash", Version: "1.0.0"}, &mcp.ServerOptions{
		Instructions: of.Guide(tools.Instructions(), of.Instructions),
		Capabilities: &mcp.ServerCapabilities{
			Tools: &mcp.ToolCapabilities{}, Resources: &mcp.ResourceCapabilities{}, Prompts: &mcp.PromptCapabilities{},
		},
	})
	for i := range tools.All {
		tool := &tools.All[i]
		s.AddTool(&mcp.Tool{
			Name: tool.Name, Description: tool.Description, InputSchema: tool.Schema(),
			Annotations: &mcp.ToolAnnotations{DestructiveHint: &tool.Destructive, OpenWorldHint: new(false)},
		}, func(_ context.Context, asked *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			result := use(r, token, tool, jsontext.Value(asked.Params.Arguments))

			return &mcp.CallToolResult{
				Content: []mcp.Content{&mcp.TextContent{Text: string(result.JSON)}}, IsError: result.Code != "",
			}, nil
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

					return !allows(token, tool) || !tenant.Role(r).Includes(tool.Minimum)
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

func allows(token *models.AgentToken, tool *tools.Tool) bool {
	if token.AllowedTools == nil {
		return !tool.Destructive
	}

	return slices.Contains(token.AllowedTools.V, tool.Name)
}

// use runs a tool and writes down that it did.
func use(r *web.Request, token *models.AgentToken, tool *tools.Tool, arguments jsontext.Value) tools.Result {
	began := date.Now(r)
	var result tools.Result
	if allows(token, tool) {
		result = tool.Run(r, arguments)
	} else {
		// Before the role: asking an administrator would not help.
		result = tools.Refuse(r, api.Fail(http.StatusForbidden, api.AuthForbidden,
			fmt.Sprintf("This MCP token is not allowed to call `%s`. Its allowlist is set where the token was created, in Settings › MCP.", tool.Name),
			failure.Details("tool", tool.Name, "reason", "tool_not_allowed")))
	}

	call := &models.AgentCall{
		TokenID: token.ID, Tool: tool.Name, OK: result.Code == "", CreatedAt: began,
		DurationMS: new(int64(date.Now(r).Sub(began) / time.Millisecond)), ArgsSummary: summary(arguments),
	}
	if result.Code != "" {
		call.ErrorCode = &result.Code
	}
	// Whoever hung up still did it.
	if err := tenant.Create(context.WithoutCancel(r), call); err != nil {
		slog.ErrorContext(r, "What an agent did is missing from its log.", "tool", tool.Name, "error", err)
	}

	return result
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
