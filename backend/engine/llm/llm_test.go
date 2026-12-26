package llm

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

const secret = "sk-or-v1-very-secret-key"

// fake answers each request with the next of the bodies.
func fake(t *testing.T, bodies ...string) (*Client, Question, *[]string) {
	t.Helper()
	asked := &[]string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body jsontext.Value
		if err := json.UnmarshalRead(r.Body, &body); err != nil {
			t.Error(err)
		}
		*asked = append(*asked, string(body))
		if r.Header.Get("Authorization") != "Bearer "+secret {
			t.Error("the key did not come")
		}
		if len(*asked) > len(bodies) {
			t.Error("asked too many times")

			return
		}
		fmt.Fprint(w, bodies[len(*asked)-1])
	}))
	t.Cleanup(server.Close)
	provider := &Provider{Name: "openrouter", Address: server.URL, speaks: completions{}}

	return &Client{HTTP: server.Client(), Timeout: 5 * time.Second}, Question{Provider: provider, Key: secret, Model: "m"}, asked
}

func says(text string) string {
	return fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", text)
}

func wants(index int, id, name, arguments string) string {
	return fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":%d,\"id\":%q,\"function\":{\"name\":%q,\"arguments\":%q}}]}}]}\n\n",
		index, id, name, arguments)
}

const (
	stop = "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n" +
		"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":3}}\n\ndata: [DONE]\n\n"
	cut = "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"length\"}]}\n\ndata: [DONE]\n\n"
)

func TestAnAnswerArrivesInPieces(t *testing.T) {
	client, question, asked := fake(t, ": waiting\n\n"+says("Hel")+says("lo")+wants(0, "a", "look", `{"x"`)+wants(0, "", "", `: 1}`)+wants(1, "b", "list", "")+stop)
	question.Instructions, question.Messages = "Be brief.", []Message{
		{Role: User, Text: "hi"}, {Role: Assistant, Calls: []Call{{ID: "z", Name: "look", Arguments: jsontext.Value(`{"y":2}`)}}}, {Role: Tool, Text: "[]", CallID: "z"},
	}
	question.Tools = []Function{{"look", "Look.", map[string]any{"type": "object"}}}
	var told []string
	answer, err := client.Ask(t.Context(), question, func(delta string) error { told = append(told, delta); return nil })
	if err != nil {
		t.Fatal(err)
	}
	if answer.Text != "Hello" || !slices.Equal(told, []string{"Hel", "lo"}) || answer.Usage != (Usage{Input: 10, Output: 3}) {
		t.Errorf("%+v, told %q", answer, told)
	}
	if len(answer.Calls) != 2 || string(answer.Calls[0].Arguments) != `{"x":1}` || string(answer.Calls[1].Arguments) != `{}` {
		t.Errorf("calls %v", answer.Calls)
	}
	for _, part := range []string{`"content":"Be brief."`, `"tool_call_id":"z"`, `"arguments":"{\"y\":2}"`, `"tool_choice":"auto"`, `"include_usage":true`} {
		if !strings.Contains((*asked)[0], part) {
			t.Errorf("the request has no %s: %s", part, (*asked)[0])
		}
	}
}

func TestArgumentsThatAreNotAnObjectAreKeptToBeRead(t *testing.T) {
	for _, sent := range []string{`[1]`, `{"a":`, `null`, `"text"`, "\xff"} {
		value := argumentsOf(sent)
		if !value.IsValid() || value.Kind() != '{' || !strings.Contains(string(value), "invalid") {
			t.Errorf("%q became %s", sent, value)
		}
	}
}

func TestARefusalNeverRepeatsTheProvider(t *testing.T) {
	for status, want := range map[int]Problem{401: KeyRefused, 402: NoCredit, 404: NoModel, 429: TooMany, 400: Refused, 500: Unavailable, 302: Unavailable} {
		client, question, _ := fake(t)
		question.Provider.Address = serve(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", "https://elsewhere.example.test")
			w.WriteHeader(status)
			fmt.Fprintf(w, `{"error":{"message":"the key %s is bad"}}`, secret)
		})
		client.HTTP = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		_, err := client.Ask(t.Context(), question, nil)
		problem, ok := errors.AsType[*Error](err)
		if !ok || problem.Problem != want || strings.Contains(err.Error(), secret) {
			t.Errorf("status %d: %v", status, err)
		}
	}
	for body, want := range map[string]Problem{
		says("so") + `data: {"error":{"code":402,"message":"` + secret + `"}}` + "\n\n":     NoCredit,
		`data: {"error":{"code":"server_error","message":"` + secret + `"}}` + "\n\n":       Unavailable,
		`data: {"choices":null,"base_resp":{"status_code":1004,"status_msg":"x"}}` + "\n\n": KeyRefused,
		says("half of it"):  Unavailable, // it never said that it ended
		"data: {broken\n\n": Unavailable,
		"":                  Unavailable,
	} {
		client, question, _ := fake(t, body)
		_, err := client.Ask(t.Context(), question, nil)
		problem, ok := errors.AsType[*Error](err)
		if !ok || problem.Problem != want || strings.Contains(err.Error(), secret) {
			t.Errorf("%q: %v", body, err)
		}
	}
}

func serve(t *testing.T, handler http.HandlerFunc) string {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body) // or the server does not notice that the client left
		handler(w, r)
	}))
	t.Cleanup(server.Close)

	return server.URL
}

func TestWhoeverStopsListeningEndsTheRequest(t *testing.T) {
	gone := make(chan struct{})
	client, question, _ := fake(t)
	question.Provider.Address = serve(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, says("one"))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(gone)
	})
	bored := errors.New("bored")
	if _, err := client.Ask(t.Context(), question, func(string) error { return bored }); !errors.Is(err, bored) {
		t.Error(err)
	}
	select {
	case <-gone:
	case <-time.After(5 * time.Second):
		t.Error("the provider goes on")
	}
}

func TestAProviderThatHangsIsLeft(t *testing.T) {
	client, question, _ := fake(t)
	question.Provider.Address = serve(t, func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	client.Timeout = 50 * time.Millisecond
	_, err := client.Ask(t.Context(), question, nil)
	if problem, ok := errors.AsType[*Error](err); !ok || problem.Problem != Slow {
		t.Error(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := client.Ask(ctx, question, nil); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
}

func TestATurnUsesToolsUntilThereIsAnAnswer(t *testing.T) {
	client, question, asked := fake(t, says("Let me see.")+wants(0, "a", "look", `{}`)+wants(1, "a", "erase", `{}`)+stop)
	var ran, held []string
	talk := Talk{
		Client: client, Question: question, MaxSteps: 5,
		Run: func(_ context.Context, c Call) Result {
			ran = append(ran, c.ID)
			return Result{Value: jsontext.Value(`{}`)}
		},
		Holds: func(_ context.Context, c Call) bool { return c.Name == "erase" },
		On: func(_ context.Context, event Event) error {
			if event, ok := event.(Held); ok {
				held = append(held, event.ID)
			}

			return nil
		},
	}
	out, err := talk.Go(t.Context())
	if err != nil || !out.Waits || len(*asked) != 1 {
		t.Fatalf("%+v %v", out, err)
	}
	if !slices.Equal(ran, []string{"a"}) || len(held) != 1 || held[0] == "a" {
		t.Errorf("two calls with one id: ran %v, held %v", ran, held)
	}
}

func TestTheLastAnswerIsWithoutTools(t *testing.T) {
	again := wants(0, "a", "look", `{}`) + stop
	for name, limits := range map[string]Talk{"steps": {MaxSteps: 3}, "tokens": {MaxSteps: 50, MaxTokens: 20}} {
		client, question, asked := fake(t, again, again, says("Enough.")+again)
		question.Tools = []Function{{"look", "Look.", map[string]any{"type": "object"}}}
		limits.Client, limits.Question = client, question
		limits.Run = func(context.Context, Call) Result { return Result{Value: jsontext.Value(`{}`)} }
		out, err := limits.Go(t.Context())
		if err != nil || out.Text != "Enough." || len(*asked) != 3 || !strings.Contains((*asked)[2], `"tool_choice":"none"`) {
			t.Errorf("%s: %+v %v after %d", name, out, err, len(*asked))
		}
		if strings.Contains((*asked)[1], `"tool_choice":"none"`) {
			t.Errorf("%s: it stopped too early", name)
		}
	}
}

func TestAnEmptyAnswerIsAProblem(t *testing.T) {
	for _, body := range []string{stop, wants(0, "a", "look", `{"half`) + cut} {
		client, question, _ := fake(t, body)
		_, err := (&Talk{Client: client, Question: question, MaxSteps: 3}).Go(t.Context())
		if problem, ok := errors.AsType[*Error](err); !ok || problem.Problem != Silent {
			t.Error(err)
		}
	}
}
