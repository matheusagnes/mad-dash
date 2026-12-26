// Package whatsapp sends approved templates through the official API of WhatsApp, and reads what the
// people who got them answer.
//
// https://developers.facebook.com/documentation/business-messaging/whatsapp/templates/overview
package whatsapp

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const Graph = "https://graph.facebook.com/v27.0"

// Account is the number that sends, with the token of a system user.
type Account struct {
	Number   string // the id that the service gives it, and not the number itself
	Business string // the id of the account of WhatsApp that the number and the templates are of
	Token    string
}

// Client talks to the service.
type Client struct {
	HTTP *http.Client
	Base string // Graph, but for a test
}

// Kind is what to do about a message that was not sent.
type Kind string

const (
	Later     Kind = "later"     // the same request may work in a while
	Unsure    Kind = "unsure"    // nobody knows whether it arrived, so it is not asked again
	Access    Kind = "access"    // the token or the account
	Template  Kind = "template"  // it is not approved any more, or takes other values
	Recipient Kind = "recipient" // this person does not get it, and the others do
	Stopped   Kind = "stopped"   // the person does not want them
	Refused   Kind = "refused"
)

// Failure has the number that the service gives to an error, and never its text, which may repeat what
// was sent.
type Failure struct {
	Kind Kind
	Code int
}

func (f *Failure) Error() string { return "whatsapp: " + string(f.Kind) + " " + strconv.Itoa(f.Code) }

// kinds are from https://developers.facebook.com/documentation/business-messaging/whatsapp/support/error-codes
var kinds = map[int]Kind{
	0: Access, 3: Access, 10: Access, 190: Access, 368: Access, 131005: Access, 131031: Access, 131042: Access, 131045: Access,
	1: Later, 2: Later, 4: Later, 80007: Later, 130429: Later, 131000: Later, 131016: Later, 131048: Later, 131056: Later, 131057: Later, 133004: Later,
	131021: Recipient, 131026: Recipient, 131030: Recipient, 131049: Recipient, 130403: Recipient, 130472: Recipient, 130497: Recipient,
	131050: Stopped,
	131063: Template, 132000: Template, 132001: Template, 132005: Template, 132007: Template, 132012: Template, 132015: Template, 132016: Template,
}

// KindOf is what an error of the service means, also one that comes after the message left.
func KindOf(code int) Kind { return cmp.Or(kinds[code], Refused) }

// Approved is a template as the service has it.
type Approved struct {
	Name      string   `json:"name"`
	Language  string   `json:"language"`
	Category  string   `json:"category"`
	Body      string   `json:"body"`
	Footer    string   `json:"footer"`
	Variables []string `json:"variables"` // of the body, in the order to send them
	Named     bool     `json:"named"`
	// Problem is why it cannot be used here, or empty.
	Problem Problem `json:"problem"`
}

type Problem string

const (
	NotApproved Problem = "not_approved"
	HasMedia    Problem = "has_media"
	NoWayOut    Problem = "no_way_out" // it does not tell the person how to stop
	OtherUse    Problem = "other_use"
)

type component struct {
	Type    string `json:"type"`
	Format  string `json:"format"`
	Text    string `json:"text"`
	Buttons []struct {
		Type string `json:"type"`
		Text string `json:"text"`
		URL  string `json:"url"`
	} `json:"buttons"`
}

type stored struct {
	Name            string      `json:"name"`
	Language        string      `json:"language"`
	Status          string      `json:"status"`
	Category        string      `json:"category"`
	ParameterFormat string      `json:"parameter_format"`
	Components      []component `json:"components"`
}

const mostPages = 20

// Templates gives the ones of the account, also the ones that cannot be used, with the reason.
func (c *Client) Templates(ctx context.Context, of Account) ([]Approved, error) {
	found, after := []Approved{}, ""
	for range mostPages {
		query := url.Values{"fields": {"name,language,status,category,parameter_format,components"}, "limit": {"100"}}
		if after != "" {
			query.Set("after", after)
		}
		var page struct {
			Data   []stored `json:"data"`
			Paging struct {
				Cursors struct {
					After string `json:"after"`
				} `json:"cursors"`
				Next string `json:"next"`
			} `json:"paging"`
		}
		if err := c.call(ctx, of.Token, http.MethodGet, "/"+url.PathEscape(of.Business)+"/message_templates?"+query.Encode(), nil, &page); err != nil {
			return nil, err
		}
		for i := range page.Data {
			found = append(found, page.Data[i].read())
		}
		if after = page.Paging.Cursors.After; after == "" || page.Paging.Next == "" {
			break
		}
	}

	return found, nil
}

// Find asks for a template now, because one that was approved may be paused at any time.
func (c *Client) Find(ctx context.Context, of Account, name, language string) (*Approved, error) {
	query := url.Values{"fields": {"name,language,status,category,parameter_format,components"}, "name": {name}, "limit": {"100"}}
	var page struct {
		Data []stored `json:"data"`
	}
	if err := c.call(ctx, of.Token, http.MethodGet, "/"+url.PathEscape(of.Business)+"/message_templates?"+query.Encode(), nil, &page); err != nil {
		return nil, err
	}
	for i := range page.Data {
		if page.Data[i].Name == name && page.Data[i].Language == language {
			return new(page.Data[i].read()), nil
		}
	}

	return nil, &Failure{Template, 132001}
}

var variable = regexp.MustCompile(`{{\s*([a-z0-9_]+)\s*}}`)

func (s *stored) read() Approved {
	template := Approved{Name: s.Name, Language: s.Language, Category: s.Category, Variables: []string{}, Named: strings.EqualFold(s.ParameterFormat, "named")}
	words := []string{}
	for _, part := range s.Components {
		switch strings.ToUpper(part.Type) {
		case "BODY":
			template.Body = part.Text
			for _, found := range variable.FindAllStringSubmatch(part.Text, -1) {
				if !slices.Contains(template.Variables, found[1]) {
					template.Variables = append(template.Variables, found[1])
				}
			}
			words = append(words, part.Text)
		case "FOOTER":
			template.Footer = part.Text
			words = append(words, part.Text)
		case "HEADER":
			if !strings.EqualFold(part.Format, "text") || variable.MatchString(part.Text) {
				template.Problem = HasMedia
			}
		case "BUTTONS":
			for _, button := range part.Buttons {
				words = append(words, button.Text)
				if variable.MatchString(button.URL) || !slices.Contains([]string{"URL", "PHONE_NUMBER", "QUICK_REPLY"}, strings.ToUpper(button.Type)) {
					template.Problem = HasMedia
				}
			}
		default:
			template.Problem = HasMedia
		}
	}
	if !template.Named {
		slices.SortFunc(template.Variables, func(a, b string) int {
			first, _ := strconv.Atoi(a)
			second, _ := strconv.Atoi(b)

			return cmp.Compare(first, second)
		})
	}
	switch {
	case !strings.EqualFold(s.Status, "approved"):
		template.Problem = NotApproved
	case strings.EqualFold(s.Category, "authentication"):
		template.Problem = OtherUse
	case template.Problem == "" && !slices.ContainsFunc(words, tellsHowToStop):
		template.Problem = NoWayOut
	}

	return template
}

// Sent is what the service gave to a message that it took. User is how it calls the person, who may hide the
// number later, and Phone is the number as the service writes it, which in some countries has other digits.
type Sent struct{ ID, User, Phone string }

// mostText is the size of a value. A body has 1,024 letters with all of them.
const mostText = 600

// Send sends a template to one number, with the values of its variables in their order.
func (c *Client) Send(ctx context.Context, from Account, to string, template *Approved, values []string) (Sent, error) {
	if template.Problem != "" || len(values) != len(template.Variables) {
		return Sent{}, &Failure{Template, 132000}
	}
	parameters := make([]map[string]string, len(values))
	for i, value := range values {
		parameters[i] = map[string]string{"type": "text", "text": clean(value)}
		if template.Named {
			parameters[i]["parameter_name"] = template.Variables[i]
		}
	}
	content := map[string]any{"name": template.Name, "language": map[string]string{"code": template.Language}}
	if len(parameters) > 0 {
		content["components"] = []any{map[string]any{"type": "body", "parameters": parameters}}
	}
	var answer struct {
		Contacts []struct {
			Phone string `json:"wa_id"`
			User  string `json:"user_id"`
		} `json:"contacts"`
		Messages []struct {
			ID string `json:"id"`
		} `json:"messages"`
	}
	if err := c.call(ctx, from.Token, http.MethodPost, "/"+url.PathEscape(from.Number)+"/messages", map[string]any{
		"messaging_product": "whatsapp", "recipient_type": "individual", "to": to, "type": "template", "template": content,
	}, &answer); err != nil {
		return Sent{}, err
	}
	if len(answer.Messages) == 0 || answer.Messages[0].ID == "" {
		return Sent{}, &Failure{Kind: Unsure}
	}
	sent := Sent{ID: answer.Messages[0].ID}
	if len(answer.Contacts) > 0 {
		sent.User, sent.Phone = answer.Contacts[0].User, answer.Contacts[0].Phone
	}

	return sent, nil
}

// clean writes a value in one line, for the service refuses one with more.
func clean(value string) string {
	value = strings.Join(strings.Fields(value), " ")
	if letters := []rune(value); len(letters) > mostText {
		value = string(letters[:mostText-1]) + "…"
	}

	return cmp.Or(value, "—") // nor an empty one
}

const mostBytes = 4 << 20

func (c *Client) call(ctx context.Context, token, method, path string, question, answer any) error {
	var body io.Reader
	if question != nil {
		written, err := json.Marshal(question, json.Deterministic(true))
		if err != nil {
			return err
		}
		body = bytes.NewReader(written)
	}
	request, err := http.NewRequestWithContext(ctx, method, c.Base+path, body)
	if err != nil {
		return &Failure{Kind: Refused}
	}
	request.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := c.HTTP.Do(request)
	if err != nil {
		// The text of the error has the address, so it is not repeated.
		if dial, ok := errors.AsType[*net.OpError](err); method == http.MethodGet || ok && dial.Op == "dial" {
			return &Failure{Kind: Later}
		}

		return &Failure{Kind: Unsure}
	}
	defer response.Body.Close()
	text, err := io.ReadAll(io.LimitReader(response.Body, mostBytes))
	if err != nil {
		return &Failure{Kind: Unsure}
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return wrong(response.StatusCode, text)
	}
	if err := json.Unmarshal(text, answer); err != nil {
		return &Failure{Kind: Unsure}
	}

	return nil
}

func wrong(status int, text []byte) error {
	var said struct {
		Error struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	failure := &Failure{Kind: Refused}
	if json.Unmarshal(text, &said) == nil && said.Error.Code != 0 {
		failure.Code = said.Error.Code
		failure.Kind = KindOf(failure.Code)
	}
	if failure.Kind == Refused {
		switch {
		case status == http.StatusTooManyRequests || status >= 500:
			failure.Kind = Later
		case status == http.StatusUnauthorized || status == http.StatusForbidden:
			failure.Kind = Access
		}
	}

	return failure
}

// Is tells whether an error is a failure of one of the kinds.
func Is(err error, wanted ...Kind) bool {
	failure, ok := errors.AsType[*Failure](err)

	return ok && slices.Contains(wanted, failure.Kind)
}
