package llm

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io"
	"net/http"
)

// completions is the format of OpenAI's chat completions, which most servers have.
type completions struct {
	limit  string // the field with the most tokens of an answer, or empty for max_tokens
	header string // with the key, or empty for Authorization
	// signed is for a provider that refuses a call without the signature that came with it.
	signed bool
}

func (c completions) sign(headers http.Header, key string) {
	if c.header != "" {
		headers.Set(c.header, key)

		return
	}
	headers.Set("Authorization", "Bearer "+key)
}

type signature struct {
	Google struct {
		Thought string `json:"thought_signature,omitzero"`
	} `json:"google,omitzero"`
}

func (c completions) request(q *Question) (string, map[string]any) {
	type function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	}
	type call struct {
		ID       string    `json:"id"`
		Type     string    `json:"type"`
		Function function  `json:"function"`
		Extra    signature `json:"extra_content,omitzero"`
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
			one := call{ID: wanted.ID, Type: "function", Function: function{wanted.Name, string(wanted.Arguments)}}
			if c.signed {
				one.Extra.Google.Thought = wanted.Signature
			}
			to.Calls = append(to.Calls, one)
		}
		messages = append(messages, to)
	}

	body := map[string]any{"model": q.Model, "messages": messages, "stream": true, "stream_options": map[string]bool{"include_usage": true}}
	if q.MaxTokens > 0 {
		body[cmp.Or(c.limit, "max_tokens")] = q.MaxTokens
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

	return "/chat/completions", body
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
				Extra signature `json:"extra_content"`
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

func (completions) read(body io.Reader, r *reader) error {
	// Some servers give the same number to every call, and only the ID tells them apart.
	numbers := map[int]int{}

	return events(body, func(data []byte) error { return r.chunk(data, numbers) })
}

func (r *reader) chunk(data []byte, numbers map[int]int) error {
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
	if choice.Delta.Content != nil {
		if err := r.say(*choice.Delta.Content); err != nil {
			return err
		}
	}
	for _, piece := range choice.Delta.ToolCalls {
		at, known := numbers[piece.Index]
		if !known {
			at = max(piece.Index, len(r.calls))
		}
		call, err := r.call(at)
		if err != nil {
			return err
		}
		if piece.ID != "" && call.id != "" && call.id != piece.ID && piece.Function.Name != "" {
			at = len(r.calls)
			if call, err = r.call(at); err != nil {
				return err
			}
		}
		numbers[piece.Index] = at
		call.id = cmp.Or(piece.ID, call.id)
		call.name = cmp.Or(piece.Function.Name, call.name)
		call.signature = cmp.Or(piece.Extra.Google.Thought, call.signature)
		if err := call.add(piece.Function.Arguments); err != nil {
			return err
		}
	}
	if choice.FinishReason != nil && *choice.FinishReason != "" {
		r.finished, r.cut = true, *choice.FinishReason == "length"
	}

	return nil
}
