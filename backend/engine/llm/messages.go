package llm

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io"
	"net/http"
)

// messagesAPI is the format of Anthropic.
type messagesAPI struct{}

const messagesVersion = "2026-10-21"

func (messagesAPI) sign(headers http.Header, key string) {
	headers.Set("X-Api-Key", key)
	headers.Set("Anthropic-Version", messagesVersion)
}

var messageWords = words{
	text: func(text string) any { return map[string]any{"type": aText, "text": text} },
	call: func(c Call) any {
		return map[string]any{"type": aCall, "id": c.ID, "name": c.Name, "input": c.Arguments}
	},
	result: func(m Message) any {
		return map[string]any{"type": "tool_result", "tool_use_id": m.CallID, "content": m.Text}
	},
}

// remembered asks the provider to keep what came before, which the next question repeats.
var remembered = map[string]string{"type": "ephemeral"}

func (messagesAPI) request(q *Question) (string, map[string]any) {
	body := map[string]any{
		"model": q.Model, "messages": messageWords.conversation(q.Messages), "stream": true,
		"max_tokens": cmp.Or(q.MaxTokens, 4096), "cache_control": remembered,
	}
	if q.Instructions != "" {
		body["system"] = []any{map[string]any{"type": aText, "text": q.Instructions, "cache_control": remembered}}
	}
	if len(q.Tools) > 0 {
		tools := make([]any, len(q.Tools))
		for i, tool := range q.Tools {
			tools[i] = map[string]any{"name": tool.Name, "description": tool.Description, "input_schema": tool.Schema}
		}
		body["tools"] = tools
		if q.WithoutTools {
			body["tool_choice"] = map[string]string{"type": "none"}
		}
	}

	return "/messages", body
}

type messageUsage struct {
	Input   *int64 `json:"input_tokens"`
	Written *int64 `json:"cache_creation_input_tokens"`
	Cached  *int64 `json:"cache_read_input_tokens"`
	Output  *int64 `json:"output_tokens"`
}

type messageEvent struct {
	Type    string `json:"type"`
	Index   int    `json:"index"`
	Message struct {
		Usage messageUsage `json:"usage"`
	} `json:"message"`
	Block struct {
		Type string `json:"type"`
		ID   string `json:"id"`
		Name string `json:"name"`
		Text string `json:"text"`
		Data string `json:"data"`
	} `json:"content_block"`
	Delta struct {
		Type       string `json:"type"`
		Text       string `json:"text"`
		Arguments  string `json:"partial_json"`
		Thinking   string `json:"thinking"`
		Signature  string `json:"signature"`
		StopReason string `json:"stop_reason"`
	} `json:"delta"`
	Usage messageUsage `json:"usage"`
	Error struct {
		Type string `json:"type"`
	} `json:"error"`
}

// What Anthropic calls its errors, as the status that means the same.
var messageErrors = map[string]int{
	"invalid_request_error": http.StatusBadRequest, "authentication_error": http.StatusUnauthorized,
	"billing_error": http.StatusPaymentRequired, "permission_error": http.StatusForbidden,
	"not_found_error": http.StatusNotFound, "request_too_large": http.StatusRequestEntityTooLarge,
	"rate_limit_error": http.StatusTooManyRequests, "timeout_error": http.StatusGatewayTimeout,
}

func (messagesAPI) read(body io.Reader, r *reader) error {
	var blocks parts
	var spent struct{ fresh, written, cached int64 }
	count := func(usage messageUsage) {
		// Each one has the total until then, of what it says.
		for _, one := range []struct {
			to   *int64
			from *int64
		}{{&spent.fresh, usage.Input}, {&spent.written, usage.Written}, {&spent.cached, usage.Cached}, {&r.usage.Output, usage.Output}} {
			if one.from != nil {
				*one.to = *one.from
			}
		}
		r.usage.Input, r.usage.Cached = spent.fresh+spent.written+spent.cached, spent.cached
	}
	err := events(body, func(data []byte) error {
		var got messageEvent
		if err := json.Unmarshal(data, &got, jsontext.AllowInvalidUTF8(true)); err != nil {
			return err
		}
		switch got.Type {
		case "error":
			return r.provider.refused(messageErrors[got.Error.Type])
		case "message_start":
			count(got.Message.Usage)
		case "message_delta":
			count(got.Usage)

			return r.stopped(got.Delta.StopReason)
		case "content_block_start":
			block, err := blocks.at(got.Index)
			if err != nil {
				return err
			}
			block.kind, block.hidden = got.Block.Type, got.Block.Data
			if block.kind == aCall {
				return r.calling(block, got.Block.ID, got.Block.Name)
			}
			if block.kind == aText {
				block.text.WriteString(got.Block.Text)

				return r.say(got.Block.Text)
			}
		case "content_block_delta":
			block, err := blocks.at(got.Index)
			if err != nil {
				return err
			}
			switch got.Delta.Type {
			case "text_delta":
				block.text.WriteString(got.Delta.Text)

				return r.say(got.Delta.Text)
			case "input_json_delta":
				if block.call == nil {
					return errOrder
				}

				return block.call.add(got.Delta.Arguments)
			case "thinking_delta":
				block.text.WriteString(got.Delta.Thinking)
			case "signature_delta":
				block.signature.WriteString(got.Delta.Signature)
			}
		}

		return nil
	})
	if err != nil {
		return err
	}
	r.raw, err = blocks.whole(func(p *part) any {
		switch {
		case p.kind == aText && p.text.Len() > 0:
			return messageWords.text(p.text.String())
		case p.kind == aThought:
			return map[string]any{"type": aThought, "thinking": p.text.String(), "signature": p.signature.String()}
		case p.kind == aHidden:
			return map[string]any{"type": aHidden, "data": p.hidden}
		case p.kind == aCall:
			return messageWords.call(Call{ID: p.call.id, Name: p.call.name, Arguments: argumentsOf(p.call.arguments.String())})
		}

		return nil
	})

	return err
}

// stopped reads why an answer ended, in the words that Anthropic and Bedrock share.
func (r *reader) stopped(reason string) error {
	switch reason {
	case "":
		return nil
	case "refusal", "guardrail_intervened", "content_filtered":
		return &Error{r.provider.Name, Declined, 0}
	case "malformed_tool_use", "malformed_model_output", "schema_enforcement_failed":
		return &Error{r.provider.Name, Refused, 0}
	}
	r.finished, r.cut = true, reason == "max_tokens" || reason == "model_context_window_exceeded"

	return nil
}
