package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"maps"
	"net/http"
	"strings"
	"time"
)

// Client asks the models.
type Client struct {
	// HTTP decides which addresses may be reached. It has no time limit of its own.
	HTTP *http.Client
	// Timeout is for one answer, from the first byte to the last.
	Timeout time.Duration
}

type Role string

const (
	User      Role = "user"
	Assistant Role = "assistant"
	// Tool is what a call gave back.
	Tool Role = "tool"
)

type Message struct {
	Role  Role
	Text  string
	Calls []Call // of the assistant
	// CallID is the call that a message of a tool answers.
	CallID string
}

// Call is a tool that the model wants to use.
type Call struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Arguments are always an object.
	Arguments jsontext.Value `json:"arguments"`
}

// Function describes a tool to the model. Schema is of its arguments.
type Function struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Schema      map[string]any `json:"parameters"`
}

type Usage struct{ Input, Output, Cached, Reasoning int64 }

func (u *Usage) add(more Usage) {
	u.Input += more.Input
	u.Output += more.Output
	u.Cached += more.Cached
	u.Reasoning += more.Reasoning
}

type Question struct {
	Provider     *Provider
	Key, Model   string
	Instructions string
	Messages     []Message
	Tools        []Function
	// WithoutTools makes the model answer with what it already knows.
	WithoutTools bool
	MaxTokens    int
}

type Answer struct {
	Text  string
	Calls []Call
	Usage Usage
	// Cut is for a text that reached the limit of tokens.
	Cut bool
}

// What a model may send in one answer. A stream has far more bytes than text.
const (
	MaxStream    = 32 << 20
	maxLine      = 1 << 20
	maxCalls     = 32
	maxArguments = 512 << 10
)

// Ask gives the text to tell as it arrives. An error of tell ends the request.
func (c *Client) Ask(asked context.Context, q Question, tell func(delta string) error) (Answer, error) {
	ctx, cancel := context.WithTimeout(asked, c.Timeout)
	defer cancel()
	body, err := json.Marshal(q.body(), json.Deterministic(true))
	if err != nil {
		return Answer{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, q.Provider.Address+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return Answer{}, &Error{q.Provider.Name, Unavailable, 0}
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "text/event-stream")
	response, err := c.send(request, q.Key)
	if err != nil {
		return Answer{}, q.Provider.lost(asked, ctx, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return Answer{}, q.Provider.refused(response.StatusCode)
	}

	read := reader{tell: tell, provider: q.Provider}
	err = events(response.Body, read.event)
	var told *Error
	switch {
	case errors.As(err, &told):
		return Answer{}, told
	case read.quit != nil:
		return Answer{}, read.quit
	case err != nil:
		return Answer{}, q.Provider.lost(asked, ctx, err)
	case !read.finished:
		// What came is not known to be all of it, and half a call must not run.
		return Answer{}, q.Provider.lost(asked, ctx, io.ErrUnexpectedEOF)
	}

	return read.answer(), nil
}

func (c *Client) send(request *http.Request, key string) (*http.Response, error) {
	request.Header.Set("Authorization", "Bearer "+key)
	request.Header.Set("X-Title", "mad-dash")

	return c.HTTP.Do(request)
}

func (q *Question) body() map[string]any {
	type function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	}
	type call struct {
		ID       string   `json:"id"`
		Type     string   `json:"type"`
		Function function `json:"function"`
	}
	type message struct {
		Role    string `json:"role"`
		Content string `json:"content"`
		Calls   []call `json:"tool_calls,omitempty"`
		CallID  string `json:"tool_call_id,omitzero"`
	}
	messages := []message{{Role: "system", Content: q.Instructions}}
	for _, from := range q.Messages {
		to := message{Role: string(from.Role), Content: from.Text, CallID: from.CallID}
		for _, wanted := range from.Calls {
			to.Calls = append(to.Calls, call{wanted.ID, "function", function{wanted.Name, string(wanted.Arguments)}})
		}
		messages = append(messages, to)
	}

	body := maps.Clone(q.Provider.options)
	if body == nil {
		body = map[string]any{}
	}
	body["model"], body["messages"], body["stream"] = q.Model, messages, true
	body["stream_options"] = map[string]bool{"include_usage": true}
	if q.MaxTokens > 0 {
		body["max_tokens"] = q.MaxTokens
	}
	if len(q.Tools) > 0 {
		type tool struct {
			Type     string   `json:"type"`
			Function Function `json:"function"`
		}
		tools := make([]tool, len(q.Tools))
		for i, described := range q.Tools {
			tools[i] = tool{"function", described}
		}
		body["tools"], body["tool_choice"] = tools, "auto"
		if q.WithoutTools {
			body["tool_choice"] = "none"
		}
	}

	return body
}

// events reads server-sent events, and gives the data of each one until it is [DONE].
func events(from io.Reader, each func(data []byte) error) error {
	lines := bufio.NewScanner(from)
	lines.Buffer(make([]byte, 0, 64<<10), maxLine)
	var data []byte
	end := func() (bool, error) {
		if len(data) == 0 {
			return false, nil
		}
		defer func() { data = data[:0] }()
		if string(data) == "[DONE]" {
			return true, nil
		}

		return false, each(data)
	}
	for lines.Scan() {
		line := lines.Bytes()
		if len(line) == 0 {
			if done, err := end(); done || err != nil {
				return err
			}
			continue
		}
		value, ok := bytes.CutPrefix(line, []byte("data:"))
		if !ok {
			continue
		}
		if len(data)+len(value) > maxLine {
			return bufio.ErrTooLong
		}
		if len(data) > 0 {
			data = append(data, '\n')
		}
		data = append(data, bytes.TrimPrefix(value, []byte(" "))...)
	}
	if err := lines.Err(); err != nil {
		return err
	}
	_, err := end()

	return err
}

// reader puts an answer together from its pieces.
type reader struct {
	provider *Provider
	tell     func(string) error
	quit     error // of tell
	text     strings.Builder
	calls    []*building
	usage    Usage
	finished bool
	cut      bool
}

type building struct {
	id, name  string
	arguments strings.Builder
}

type chunk struct {
	Choices []struct {
		Delta struct {
			Content   *string `json:"content"`
			ToolCalls []struct {
				Index    int    `json:"index"`
				ID       string `json:"id"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"delta"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		Input   int64 `json:"prompt_tokens"`
		Output  int64 `json:"completion_tokens"`
		OfInput struct {
			Cached int64 `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
		OfOutput struct {
			Reasoning int64 `json:"reasoning_tokens"`
		} `json:"completion_tokens_details"`
	} `json:"usage"`
	Error *struct {
		Code jsontext.Value `json:"code"`
	} `json:"error"`
	// Base is how MiniMax refuses with status 200.
	Base *struct {
		Code int `json:"status_code"`
	} `json:"base_resp"`
}

// Codes of MiniMax, as the status that means the same.
var miniMaxCodes = map[int]int{
	1001: http.StatusGatewayTimeout, 1002: http.StatusTooManyRequests, 1004: http.StatusUnauthorized,
	1008: http.StatusPaymentRequired, 1039: http.StatusTooManyRequests, 2013: http.StatusBadRequest, 2049: http.StatusUnauthorized,
}

func (r *reader) event(data []byte) error {
	var got chunk
	// Providers repeat names, and send null where there is nothing.
	if err := json.Unmarshal(data, &got, jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true)); err != nil {
		return err
	}
	if got.Error != nil {
		status := 0
		_ = json.Unmarshal(got.Error.Code, &status) // it may be a word

		return r.provider.refused(status)
	}
	if got.Base != nil && got.Base.Code != 0 {
		return r.provider.refused(miniMaxCodes[got.Base.Code])
	}
	if got.Usage != nil {
		// Each one has the total until then.
		r.usage = Usage{got.Usage.Input, got.Usage.Output, got.Usage.OfInput.Cached, got.Usage.OfOutput.Reasoning}
	}
	if len(got.Choices) == 0 {
		return nil
	}

	choice := got.Choices[0]
	if text := choice.Delta.Content; text != nil && *text != "" {
		r.text.WriteString(*text)
		if r.tell != nil {
			if r.quit = r.tell(*text); r.quit != nil {
				return r.quit
			}
		}
	}
	for _, piece := range choice.Delta.ToolCalls {
		if piece.Index < 0 || piece.Index >= maxCalls {
			return errTooMuch
		}
		for len(r.calls) <= piece.Index {
			r.calls = append(r.calls, &building{})
		}
		call := r.calls[piece.Index]
		if piece.ID != "" {
			call.id = piece.ID
		}
		if piece.Function.Name != "" {
			call.name = piece.Function.Name
		}
		if call.arguments.Len()+len(piece.Function.Arguments) > maxArguments {
			return errTooMuch
		}
		call.arguments.WriteString(piece.Function.Arguments)
	}
	if choice.FinishReason != nil && *choice.FinishReason != "" {
		r.finished, r.cut = true, *choice.FinishReason == "length"
	}

	return nil
}

var errTooMuch = errors.New("the model asked for too much")

func (r *reader) answer() Answer {
	answer := Answer{Text: r.text.String(), Usage: r.usage, Cut: r.cut}
	if r.cut {
		return answer // the last call may be half of one
	}
	for _, call := range r.calls {
		if call.name == "" {
			continue
		}
		answer.Calls = append(answer.Calls, Call{call.id, call.name, argumentsOf(call.arguments.String())})
	}

	return answer
}

// argumentsOf keeps what is not an object, so that the model reads what it did wrong.
func argumentsOf(text string) jsontext.Value {
	value := jsontext.Value(strings.TrimSpace(text))
	if len(value) == 0 {
		return jsontext.Value("{}")
	}
	if value.IsValid() && value.Kind() == '{' && value.Compact() == nil {
		return value
	}
	kept, err := json.Marshal(map[string]string{"invalid": text}, jsontext.AllowInvalidUTF8(true))
	if err != nil {
		return jsontext.Value("{}")
	}

	return kept
}
