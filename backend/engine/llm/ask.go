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
	// Raw is an answer as the provider wrote it, thoughts included. Some want it back without
	// a change while the turn goes on.
	Raw jsontext.Value
}

// Call is a tool that the model wants to use.
type Call struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Arguments are always an object.
	Arguments jsontext.Value `json:"arguments"`
	// Signature is what the provider wants back with the call, or nothing.
	Signature string `json:"signature,omitzero"`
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
	Raw jsontext.Value
}

// What a model may send in one answer. A stream has far more bytes than text.
const (
	MaxStream    = 32 << 20
	maxLine      = 1 << 20
	maxCalls     = 32
	maxArguments = 512 << 10
)

// dialect is the format that a provider speaks.
type dialect interface {
	// request is where to ask, after the address, and what.
	request(q *Question) (path string, body map[string]any)
	sign(headers http.Header, key string)
	// read gives what the body has to the reader, until it ends.
	read(body io.Reader, r *reader) error
}

// Ask gives the text to tell as it arrives. An error of tell ends the request.
func (c *Client) Ask(asked context.Context, q Question, tell func(delta string) error) (Answer, error) {
	if q.Model == "" {
		return Answer{}, &Error{q.Provider.Name, Unchosen, 0}
	}
	ctx, cancel := context.WithTimeout(asked, c.Timeout)
	defer cancel()
	path, sent := q.Provider.speaks.request(&q)
	maps.Copy(sent, q.Provider.options)
	body, err := json.Marshal(sent, json.Deterministic(true))
	if err != nil {
		return Answer{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, q.Provider.Address+path, bytes.NewReader(body))
	if err != nil {
		return Answer{}, &Error{q.Provider.Name, Unavailable, 0}
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "text/event-stream, application/vnd.amazon.eventstream")
	response, err := c.send(request, q.Provider, q.Key)
	if err != nil {
		return Answer{}, q.Provider.lost(asked, ctx, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return Answer{}, q.Provider.refused(response.StatusCode)
	}

	read := reader{tell: tell, provider: q.Provider}
	err = q.Provider.speaks.read(response.Body, &read)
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

func (c *Client) send(request *http.Request, provider *Provider, key string) (*http.Response, error) {
	if key != "" {
		provider.speaks.sign(request.Header, key)
	}
	request.Header.Set("X-Title", "mad-dash")

	return c.HTTP.Do(request)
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
	raw      jsontext.Value // see Message
}

type building struct {
	id, name, signature string
	arguments           strings.Builder
}

// say adds to the answer, and tells.
func (r *reader) say(text string) error {
	if text == "" {
		return nil
	}
	r.text.WriteString(text)
	if r.tell != nil {
		r.quit = r.tell(text)
	}

	return r.quit
}

// call is the one with a number, which may be new.
func (r *reader) call(index int) (*building, error) {
	if index < 0 || index >= maxCalls {
		return nil, errTooMuch
	}
	for len(r.calls) <= index {
		r.calls = append(r.calls, &building{})
	}

	return r.calls[index], nil
}

func (b *building) add(arguments string) error {
	if b.arguments.Len()+len(arguments) > maxArguments {
		return errTooMuch
	}
	b.arguments.WriteString(arguments)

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
		answer.Calls = append(answer.Calls, Call{call.id, call.name, argumentsOf(call.arguments.String()), call.signature})
	}
	answer.Raw = r.raw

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
