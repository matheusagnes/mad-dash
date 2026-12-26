package llm

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

type heard struct{ path, body, key, version string }

// here stands for the address of the server of the test.
const here = "here"

// speaking is a provider of the list, which answers with each body in turn.
func speaking(t *testing.T, name, place string, bodies ...string) (*Client, Question, *[]heard) {
	t.Helper()
	asked := &[]heard{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		key := r.Header.Get("Authorization") + r.Header.Get("X-Api-Key") + r.Header.Get("Api-Key")
		*asked = append(*asked, heard{r.URL.EscapedPath(), string(body), key, r.Header.Get("Anthropic-Version")})
		if len(*asked) > len(bodies) {
			t.Error("asked too many times")

			return
		}
		body = []byte(bodies[len(*asked)-1])
		if status, ok := map[string]int{"400": 400, "404": 404}[string(body)]; ok {
			w.WriteHeader(status)

			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(server.Close)
	all := Providers(Addresses{server.URL, server.URL, server.URL, server.URL, server.URL, server.URL + "/{region}"})
	if place == here {
		place = server.URL
	}
	provider, ok := Find(all, name).At(place)
	if !ok {
		t.Fatalf("%s is not at %q", name, place)
	}

	return &Client{HTTP: server.Client(), Timeout: 5 * time.Second}, Question{Provider: provider, Key: secret, Model: "m"}, asked
}

func sse(events ...string) string {
	var out strings.Builder
	for _, event := range events {
		fmt.Fprintf(&out, "event: x\ndata: %s\n\n", event)
	}

	return out.String()
}

var thinks = sse(
	`{"type":"message_start","message":{"usage":{"input_tokens":10,"cache_read_input_tokens":90,"cache_creation_input_tokens":5,"output_tokens":1}}}`,
	`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`,
	`{"type":"ping"}`,
	`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"c2ln"}}`,
	`{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`,
	`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"Let me "}}`,
	`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"see."}}`,
	`{"type":"content_block_start","index":2,"content_block":{"type":"redacted_thinking","data":"aGlk"}}`,
	`{"type":"content_block_start","index":3,"content_block":{"type":"tool_use","id":"toolu_1","name":"look","input":{}}}`,
	`{"type":"content_block_delta","index":3,"delta":{"type":"input_json_delta","partial_json":"{\"x\""}}`,
	`{"type":"content_block_delta","index":3,"delta":{"type":"input_json_delta","partial_json":":1}"}}`,
	`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":12}}`,
	`{"type":"message_stop"}`,
)

var answers = sse(
	`{"type":"message_start","message":{"usage":{"input_tokens":7}}}`,
	`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
	`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"35."}}`,
	`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}`,
)

// turn has a question, a tool and the answer that comes after it.
func turn(t *testing.T, client *Client, question Question) Outcome {
	t.Helper()
	question.Instructions = "Be brief."
	question.Messages = []Message{
		{Role: User, Text: "before"}, {Role: Assistant, Calls: []Call{{ID: "old", Name: "look", Arguments: jsontext.Value(`{"y":2}`), Signature: "c2lnMA=="}}},
		{Role: Tool, Text: "[]", CallID: "old"}, {Role: User, Text: "How much?"},
	}
	question.Tools = []Function{{"look", "Look.", map[string]any{"type": "object"}}}
	talk := Talk{Client: client, Question: question, MaxSteps: 2, Run: func(_ context.Context, call Call) Result {
		if string(call.Arguments) != `{"x":1}` {
			t.Errorf("arguments %s", call.Arguments)
		}

		return Result{Value: jsontext.Value(`{"total":35}`)}
	}}
	out, err := talk.Go(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	return out
}

func hasAll(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			t.Errorf("no %s in %s", part, text)
		}
	}
}

func TestAnthropicGetsItsAnswersBackAsTheyWere(t *testing.T) {
	client, question, asked := speaking(t, Anthropic, "", thinks, answers)
	out := turn(t, client, question)
	if out.Text != "35." || out.Usage != (Usage{Input: 112, Output: 14, Cached: 90}) {
		t.Errorf("%+v", out)
	}
	first, second := (*asked)[0], (*asked)[1]
	// The guide of this version sends the key in X-Api-Key. Only the libraries moved to Authorization.
	if first.path != "/messages" || first.key != secret || first.version != "2026-10-21" {
		t.Errorf("%+v", first)
	}
	hasAll(t, first.body, `"system":[{"cache_control":{"type":"ephemeral"},"text":"Be brief.","type":"text"}]`, `"max_tokens":4096`,
		`{"role":"assistant","content":[{"id":"old","input":{"y":2},"name":"look","type":"tool_use"}]}`,
		`{"role":"user","content":[{"content":"[]","tool_use_id":"old","type":"tool_result"},{"text":"How much?","type":"text"}]}`,
		`"input_schema":{"type":"object"}`)
	hasAll(t, second.body, `{"role":"assistant","content":[{"signature":"c2ln","thinking":"","type":"thinking"},{"text":"Let me see.","type":"text"},`+
		`{"data":"aGlk","type":"redacted_thinking"},{"id":"toolu_1","input":{"x":1},"name":"look","type":"tool_use"}]}`,
		`"tool_choice":{"type":"none"}`)
}

func TestARefusalOfAnthropicIsNotAnAnswer(t *testing.T) {
	for event, want := range map[string]Problem{
		`{"type":"message_delta","delta":{"stop_reason":"refusal"}}`:                              Declined,
		`{"type":"error","error":{"type":"overloaded_error","message":"` + secret + `"}}`:         Unavailable,
		`{"type":"error","error":{"type":"authentication_error"}}`:                                KeyRefused,
		`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta"}}`:            Unavailable,
		`{"type":"content_block_start","index":99999,"content_block":{"type":"text"}}`:            Unavailable,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"half..."}}`: Unavailable,
	} {
		client, question, _ := speaking(t, Anthropic, "", sse(event))
		_, err := client.Ask(t.Context(), question, nil)
		if problem, ok := errors.AsType[*Error](err); !ok || problem.Problem != want || strings.Contains(err.Error(), secret) {
			t.Errorf("%s: %v", event, err)
		}
	}
}

func framed(kind, name, payload string) string {
	var headers bytes.Buffer
	for _, header := range [][2]string{{":" + kind + "-type", name}, {":message-type", kind}} {
		headers.WriteByte(byte(len(header[0])))
		headers.WriteString(header[0])
		headers.WriteByte(aString)
		_ = binary.Write(&headers, binary.BigEndian, uint16(len(header[1])))
		headers.WriteString(header[1])
	}
	var out bytes.Buffer
	_ = binary.Write(&out, binary.BigEndian, [2]uint32{uint32(16 + headers.Len() + len(payload)), uint32(headers.Len())})
	_ = binary.Write(&out, binary.BigEndian, crc32.ChecksumIEEE(out.Bytes()))
	out.Write(headers.Bytes())
	out.WriteString(payload)
	_ = binary.Write(&out, binary.BigEndian, crc32.ChecksumIEEE(out.Bytes()))

	return out.String()
}

func TestBedrockSpeaksInFrames(t *testing.T) {
	client, question, asked := speaking(t, Bedrock, "us-east-1",
		framed("event", "messageStart", `{"role":"assistant"}`)+
			framed("event", "contentBlockDelta", `{"contentBlockIndex":0,"delta":{"reasoningContent":{"text":"hm"}}}`)+
			framed("event", "contentBlockDelta", `{"contentBlockIndex":0,"delta":{"reasoningContent":{"signature":"c2ln"}}}`)+
			framed("event", "contentBlockDelta", `{"contentBlockIndex":1,"delta":{"text":"Let me see."}}`)+
			framed("event", "contentBlockStart", `{"contentBlockIndex":2,"start":{"toolUse":{"toolUseId":"t1","name":"look"}}}`)+
			framed("event", "contentBlockDelta", `{"contentBlockIndex":2,"delta":{"toolUse":{"input":"{\"x\":1}"}}}`)+
			framed("event", "messageStop", `{"stopReason":"tool_use"}`)+
			framed("event", "metadata", `{"usage":{"inputTokens":10,"outputTokens":3,"cacheReadInputTokens":4}}`),
		framed("event", "contentBlockDelta", `{"contentBlockIndex":0,"delta":{"text":"35."}}`)+framed("event", "messageStop", `{"stopReason":"end_turn"}`))
	question.Model = "us.anthropic.some-model-v1:0"
	out := turn(t, client, question)
	if out.Text != "35." || out.Usage != (Usage{Input: 14, Output: 3, Cached: 4}) {
		t.Errorf("%+v", out)
	}
	first, second := (*asked)[0], (*asked)[1]
	if first.path != "/us-east-1/model/us.anthropic.some-model-v1:0/converse-stream" || first.key != "Bearer "+secret {
		t.Errorf("%+v", first)
	}
	hasAll(t, first.body, `"system":[{"text":"Be brief."}]`, `"toolSpec":{"description":"Look.","inputSchema":{"json":{"type":"object"}},"name":"look"}`)
	hasAll(t, second.body, `{"reasoningContent":{"reasoningText":{"signature":"c2ln","text":"hm"}}}`,
		`{"toolUse":{"input":{"x":1},"name":"look","toolUseId":"t1"}}`, `{"toolResult":{"content":[{"text":"{\"total\":35}"}],"toolUseId":"t1"}}`,
		`No more tools can be used.`)
}

func TestABrokenFrameIsNotAnAnswer(t *testing.T) {
	good := framed("event", "contentBlockDelta", `{"contentBlockIndex":0,"delta":{"text":"so"}}`) + framed("event", "messageStop", `{"stopReason":"end_turn"}`)
	for body, want := range map[string]Problem{
		good[:len(good)-3]: Unavailable, good[:20] + "?" + good[21:]: Unavailable, "": Unavailable,
		framed("exception", "throttlingException", `{"message":"`+secret+`"}`):       TooMany,
		framed("event", "messageStop", `{"stopReason":"guardrail_intervened"}`):      Declined,
		framed("event", "contentBlockDelta", `{"delta":{"toolUse":{"input":"{}"}}}`): Unavailable,
		framed("event", "contentBlockDelta", `{"contentBlockIndex":-1,"delta":{}}`):  Unavailable,
	} {
		client, question, _ := speaking(t, Bedrock, "sa-east-1", body)
		_, err := client.Ask(t.Context(), question, nil)
		if problem, ok := errors.AsType[*Error](err); !ok || problem.Problem != want || strings.Contains(err.Error(), secret) {
			t.Errorf("%q: %v", body, err)
		}
	}
}

func FuzzFrame(f *testing.F) {
	f.Add([]byte(framed("event", "messageStop", `{}`)))
	f.Fuzz(func(t *testing.T, sent []byte) {
		if got, err := nextFrame(bytes.NewReader(sent)); err == nil && len(got.payload) > len(sent) {
			t.Error("there is more inside than outside")
		}
	})
}

func TestEachProviderGetsItsKeyAndItsLimit(t *testing.T) {
	for name, want := range map[string]heard{
		OpenAI:     {"/chat/completions", `"max_completion_tokens":9`, "Bearer " + secret, ""},
		Gemini:     {"/chat/completions", `"max_tokens":9`, "Bearer " + secret, ""},
		Azure:      {"/openai/v1/chat/completions", `"max_completion_tokens":9`, secret, ""},
		Compatible: {"/chat/completions", `"max_tokens":9`, "Bearer " + secret, ""},
		MiniMax:    {"/chat/completions", `"reasoning_split":true`, "Bearer " + secret, ""},
	} {
		place := ""
		if name == Azure || name == Compatible {
			place = here
		}
		client, question, asked := speaking(t, name, place, says("ok")+stop)
		question.MaxTokens = 9
		if _, err := client.Ask(t.Context(), question, nil); err != nil {
			t.Fatal(name, err)
		}
		if got := (*asked)[0]; got.path != want.path || got.key != want.key || !strings.Contains(got.body, want.body) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestGeminiGetsTheSignatureOfACallBack(t *testing.T) {
	call := `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","function":{"name":"look","arguments":"{\"x\":1}"},"extra_content":{"google":{"thought_signature":"c2lnMQ=="}}}]}}]}` + "\n\n"
	client, question, asked := speaking(t, Gemini, "", call+stop, says("35.")+stop)
	turn(t, client, question)
	hasAll(t, (*asked)[1].body, `"extra_content":{"google":{"thought_signature":"c2lnMA=="}}`, `"extra_content":{"google":{"thought_signature":"c2lnMQ=="}}`)

	client, question, asked = speaking(t, OpenAI, "", call+stop, says("35.")+stop)
	turn(t, client, question)
	if strings.Contains((*asked)[1].body, "extra_content") {
		t.Error("another provider got it")
	}
}

func TestCallsWithTheSameNumberAreNotOne(t *testing.T) {
	client, question, _ := speaking(t, OpenAI, "", wants(0, "a", "look", `{"x":1}`)+wants(0, "b", "list", `{"y"`)+wants(0, "", "", `:2}`)+stop)
	answer, err := client.Ask(t.Context(), question, nil)
	if err != nil || len(answer.Calls) != 2 || string(answer.Calls[0].Arguments) != `{"x":1}` || string(answer.Calls[1].Arguments) != `{"y":2}` {
		t.Errorf("%+v %v", answer.Calls, err)
	}
}

func TestWhereAnAccountMayBe(t *testing.T) {
	all := Providers(Addresses{Bedrock: "https://bedrock-runtime.{region}.amazonaws.com"})
	for _, one := range []struct{ name, place, address string }{
		{Azure, "https://acme.openai.azure.com/", "https://acme.openai.azure.com/openai/v1"},
		{Azure, "https://gateway.example.com/azure/v1/", "https://gateway.example.com/azure/v1"},
		{Compatible, "http://10.0.0.5:11434/v1", "http://10.0.0.5:11434/v1"},
		{Bedrock, "eu-west-1", "https://bedrock-runtime.eu-west-1.amazonaws.com"},
		{Bedrock, "us-gov-west-1", "https://bedrock-runtime.us-gov-west-1.amazonaws.com"},
	} {
		at, ok := Find(all, one.name).At(one.place)
		if !ok || at.Address != one.address {
			t.Errorf("%s at %s: %v %v", one.name, one.place, at, ok)
		}
	}
	for name, places := range map[string][]string{
		Compatible: {"", "10.0.0.5", "ftp://example.com", "https://", "https://user:pass@example.com", "https://example.com/v1?key=1", "https://example.com/v1?", "https://example.com/#a", "file:///etc/passwd"},
		Bedrock:    {"", "us-east-1.evil.com/", "us-east-1#", "US-EAST-1", "https://example.com"},
		OpenAI:     {"https://example.com"},
	} {
		for _, place := range places {
			if _, ok := Find(all, name).At(place); ok {
				t.Errorf("%s is at %q", name, place)
			}
		}
	}
}

func TestTryingAModelTellsWhetherItUsesTools(t *testing.T) {
	uses := wants(0, "a", "ready", `{"word":"yes"}`) + stop
	for name, one := range map[string]struct {
		bodies []string
		tools  bool
	}{
		"it does":               {[]string{uses}, true},
		"it writes instead":     {[]string{says(`ready("yes")`) + stop}, false},
		"it makes up a tool":    {[]string{wants(0, "a", "go", `{"word":"yes"}`) + stop}, false},
		"it breaks the schema":  {[]string{wants(0, "a", "ready", `yes`) + stop}, false},
		"the server refuses":    {[]string{"400", says("yes") + stop}, false},
		"nobody offers it with": {[]string{"404", says("yes") + stop}, false},
	} {
		client, question, _ := speaking(t, OpenRouter, "", one.bodies...)
		trial, err := client.Try(t.Context(), question)
		if err != nil || trial.Tools != one.tools {
			t.Errorf("%s: %+v %v", name, trial, err)
		}
	}
	client, question, _ := speaking(t, OpenRouter, "", "404", "404")
	if _, err := client.Try(t.Context(), question); err == nil {
		t.Error("a model that does not exist passed")
	}
}

func TestTheModelsOfAProvider(t *testing.T) {
	client, question, asked := speaking(t, Anthropic, "", `{"data":[{"type":"model","id":"claude-x","display_name":"Claude X","max_input_tokens":1000000}]}`)
	models, err := client.Models(t.Context(), question.Provider, secret)
	if err != nil || !slices.Equal(models, []Model{{"claude-x", "Claude X", 1_000_000}}) || (*asked)[0].path != "/models" {
		t.Errorf("%v %v", models, err)
	}
	client, question, _ = speaking(t, Bedrock, "us-east-1")
	if models, err := client.Models(t.Context(), question.Provider, secret); err != nil || len(models) != 0 {
		t.Errorf("%v %v", models, err)
	}
}

func TestAModelThatNobodyChoseIsNotAsked(t *testing.T) {
	client, question, _ := speaking(t, OpenAI, "")
	question.Model = ""
	_, err := client.Ask(t.Context(), question, nil)
	if problem, ok := errors.AsType[*Error](err); !ok || problem.Problem != Unchosen {
		t.Error(err)
	}
}
