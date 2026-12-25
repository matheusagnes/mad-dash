package contract

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"go.laravel.com/crypt"
	"go.laravel.com/laraveltest"

	"app/services"
	"app/tests"
)

// sealKeys encrypts the stored keys of the language models again. PHP did it with a key
// that was not kept. Only how each one ends is known.
func (c *recorded) sealKeys(t *testing.T) {
	t.Helper()
	type key struct {
		Encrypted *string `json:"encrypted_key"`
		Suffix    string  `json:"key_suffix"`
	}
	var before struct {
		Personal     []key `json:"user_llm_keys"`
		Organization []key `json:"organization_llm_keys"`
	}
	if json.Unmarshal(c.Before, &before) != nil || len(before.Personal)+len(before.Organization) == 0 {
		return
	}
	ctx := tests.New(t, nil).Context()
	for _, stored := range append(before.Personal, before.Organization...) {
		if stored.Encrypted == nil {
			continue
		}
		sealed, err := crypt.EncryptString(ctx, "sk-or-v1-of-the-recording-"+stored.Suffix)
		if err != nil {
			t.Fatal(err)
		}
		// It is base64, which JSON may write with escaped slashes.
		for _, written := range []string{*stored.Encrypted, strings.ReplaceAll(*stored.Encrypted, "/", `\/`)} {
			c.Before = bytes.ReplaceAll(c.Before, []byte(written), []byte(sealed))
			c.Changes = bytes.ReplaceAll(c.Changes, []byte(written), []byte(sealed))
		}
	}
}

// modelled are the tests of PHP that had a model that was not there.
var modelled = regexp.MustCompile(`/(AiChatTest|AiChatStreamTest|EmbedAssistantEndpointTest)/`)

func (c *recorded) asksModel() bool {
	return strings.HasSuffix(c.Route, "ai/chat") || strings.HasSuffix(c.Route, "/assistant")
}

// answerAsModel says again what the model said to PHP, which is in the answer: PHP was
// tested without a provider.
func (c *recorded) answerAsModel(t *testing.T, client *laraveltest.Client) {
	t.Helper()
	said := c.said(t)
	in := services.From(client.Context())
	in.Models.HTTP.Transport = outside(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodGet {
			return c.outside(t, r)
		}
		if len(said) == 0 {
			t.Errorf("the model was asked more than PHP asked it")

			return nil, http.ErrServerClosed
		}
		answer := said[0]
		said = said[1:]

		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(answer)), Request: r}, nil
	})
}

// said has the streams of a provider, one for each answer of the model.
func (c *recorded) said(t *testing.T) []string {
	if c.Response.Body == nil || c.Response.Status != http.StatusOK {
		return nil
	}
	body := c.Response.Body.Value
	var one struct {
		Data struct{ Answer string } `json:"data"`
	}
	if strings.HasSuffix(c.Route, "/assistant") && json.Unmarshal([]byte(body), &one, json.MatchCaseInsensitiveNames(true)) == nil {
		return []string{uttered(map[string]any{"content": one.Data.Answer}) + ended}
	}
	if !strings.HasSuffix(c.Route, "ai/chat") {
		return nil
	}

	var streams []string
	stream, ran, calls := "", false, 0
	for line := range strings.Lines(body) {
		written, ok := strings.CutPrefix(strings.TrimSpace(line), "data: ")
		if !ok || written == "[DONE]" {
			continue
		}
		var frame struct {
			Type, Delta, ToolCallID, ToolName string
			Input                             jsontext.Value
		}
		if err := json.Unmarshal([]byte(written), &frame, json.MatchCaseInsensitiveNames(true)); err != nil {
			t.Fatal(err)
		}
		if ran && (frame.Type == "text-delta" || frame.Type == "tool-input-available") {
			streams, stream, ran, calls = append(streams, stream+ended), "", false, 0
		}
		switch frame.Type {
		case "text-delta":
			stream += uttered(map[string]any{"content": frame.Delta})
		case "tool-input-available":
			arguments := string(frame.Input)
			if arguments == "[]" { // of PHP
				arguments = "{}"
			}
			stream += uttered(map[string]any{"tool_calls": []any{map[string]any{
				"index": calls, "id": frame.ToolCallID, "type": "function",
				"function": map[string]string{"name": frame.ToolName, "arguments": arguments},
			}}})
			calls++
		case "tool-output-available", "tool-output-error":
			ran = true
		}
	}

	return append(streams, stream+ended)
}

const ended = "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"

func uttered(delta map[string]any) string {
	written, err := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": delta}}})
	if err != nil {
		panic(err)
	}

	return fmt.Sprintf("data: %s\n\n", written)
}
