package llm

import (
	"bufio"
	"encoding/binary"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"hash/crc32"
	"io"
	"net/http"
	"net/url"
)

// converse is the format of Amazon Bedrock, the same for the models of every company there.
type converse struct{}

func (converse) sign(headers http.Header, key string) { headers.Set("Authorization", "Bearer "+key) }

var converseWords = words{
	text: func(text string) any { return map[string]any{"text": text} },
	call: func(c Call) any {
		return map[string]any{"toolUse": map[string]any{"toolUseId": c.ID, "name": c.Name, "input": c.Arguments}}
	},
	result: func(m Message) any {
		return map[string]any{"toolResult": map[string]any{"toolUseId": m.CallID, "content": []any{map[string]any{"text": m.Text}}}}
	},
}

func (converse) request(q *Question) (string, map[string]any) {
	told := q.Messages
	if len(q.Tools) > 0 && q.WithoutTools {
		// The tools have to stay, because of the calls that were made, and nothing forbids them.
		told = append(told[:len(told):len(told)], Message{Role: User, Text: "No more tools can be used. Answer now, with what you already know."})
	}
	body := map[string]any{"messages": converseWords.conversation(told)}
	if q.Instructions != "" {
		body["system"] = []any{converseWords.text(q.Instructions)}
	}
	if q.MaxTokens > 0 {
		body["inferenceConfig"] = map[string]int{"maxTokens": q.MaxTokens}
	}
	if len(q.Tools) > 0 {
		tools := make([]any, len(q.Tools))
		for i, tool := range q.Tools {
			tools[i] = map[string]any{"toolSpec": map[string]any{
				"name": tool.Name, "description": tool.Description, "inputSchema": map[string]any{"json": tool.Schema},
			}}
		}
		body["toolConfig"] = map[string]any{"tools": tools}
	}

	return "/model/" + url.PathEscape(q.Model) + "/converse-stream", body
}

type converseEvent struct {
	Index int `json:"contentBlockIndex"`
	Start struct {
		Call *struct {
			ID   string `json:"toolUseId"`
			Name string `json:"name"`
		} `json:"toolUse"`
	} `json:"start"`
	Delta struct {
		Text string `json:"text"`
		Call struct {
			Input string `json:"input"`
		} `json:"toolUse"`
		Thought *struct {
			Text      string `json:"text"`
			Signature string `json:"signature"`
			Hidden    string `json:"redactedContent"`
		} `json:"reasoningContent"`
	} `json:"delta"`
	StopReason string `json:"stopReason"`
	Usage      struct {
		Input   int64 `json:"inputTokens"`
		Written int64 `json:"cacheWriteInputTokens"`
		Cached  int64 `json:"cacheReadInputTokens"`
		Output  int64 `json:"outputTokens"`
	} `json:"usage"`
}

var converseErrors = map[string]int{
	"validationException": http.StatusBadRequest, "throttlingException": http.StatusTooManyRequests,
	"accessDeniedException": http.StatusForbidden, "modelTimeoutException": http.StatusRequestTimeout,
	"resourceNotFoundException": http.StatusNotFound,
}

func (converse) read(body io.Reader, r *reader) error {
	var blocks parts
	from := bufio.NewReader(body)
	for {
		sent, err := nextFrame(from)
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if sent.headers[":message-type"] != "event" {
			return r.provider.refused(converseErrors[sent.headers[":exception-type"]])
		}
		if err := r.converse(sent.headers[":event-type"], sent.payload, &blocks); err != nil {
			return err
		}
	}
	var err error
	r.raw, err = blocks.whole(func(p *part) any {
		switch {
		case p.kind == aText && p.text.Len() > 0:
			return converseWords.text(p.text.String())
		case p.kind == aThought:
			return map[string]any{"reasoningContent": map[string]any{
				"reasoningText": map[string]any{"text": p.text.String(), "signature": p.signature.String()},
			}}
		case p.kind == aHidden:
			return map[string]any{"reasoningContent": map[string]any{"redactedContent": p.hidden}}
		case p.kind == aCall:
			return converseWords.call(Call{ID: p.call.id, Name: p.call.name, Arguments: argumentsOf(p.call.arguments.String())})
		}

		return nil
	})

	return err
}

func (r *reader) converse(kind string, payload []byte, blocks *parts) error {
	var got converseEvent
	if err := json.Unmarshal(payload, &got, jsontext.AllowInvalidUTF8(true)); err != nil {
		return err
	}
	switch kind {
	case "metadata":
		r.usage = Usage{Input: got.Usage.Input + got.Usage.Written + got.Usage.Cached, Output: got.Usage.Output, Cached: got.Usage.Cached}
	case "messageStop":
		return r.stopped(got.StopReason)
	case "contentBlockStart":
		block, err := blocks.at(got.Index)
		if err != nil || got.Start.Call == nil {
			return err
		}

		return r.calling(block, got.Start.Call.ID, got.Start.Call.Name)
	case "contentBlockDelta":
		block, err := blocks.at(got.Index)
		if err != nil {
			return err
		}
		switch thought := got.Delta.Thought; {
		case thought != nil && thought.Hidden != "":
			block.kind = aHidden
			block.hidden += thought.Hidden
		case thought != nil:
			block.kind = aThought
			block.text.WriteString(thought.Text)
			block.signature.WriteString(thought.Signature)
		case block.call != nil:
			return block.call.add(got.Delta.Call.Input)
		case got.Delta.Call.Input != "":
			return errOrder
		default:
			block.kind = aText
			block.text.WriteString(got.Delta.Text)

			return r.say(got.Delta.Text)
		}
	}

	return nil
}

// frame is a message of the binary streams of Amazon.
type frame struct {
	headers map[string]string
	payload []byte
}

var errFrame = errors.New("the stream is broken")

// nextFrame reads one: the length of all of it and of its headers, a sum of these, the headers,
// the payload, and a sum of everything.
func nextFrame(from io.Reader) (*frame, error) {
	start := make([]byte, 12)
	if _, err := io.ReadFull(from, start); err != nil {
		return nil, err // io.EOF only when nothing was read
	}
	total, headers := binary.BigEndian.Uint32(start), binary.BigEndian.Uint32(start[4:])
	if binary.BigEndian.Uint32(start[8:]) != crc32.ChecksumIEEE(start[:8]) || total > maxLine || total < 16 || headers > total-16 {
		return nil, errFrame
	}
	rest := make([]byte, total-12)
	if _, err := io.ReadFull(from, rest); err != nil {
		return nil, io.ErrUnexpectedEOF
	}
	content, sum := rest[:len(rest)-4], binary.BigEndian.Uint32(rest[len(rest)-4:])
	if crc32.Update(crc32.ChecksumIEEE(start), crc32.IEEETable, content) != sum {
		return nil, errFrame
	}
	named, err := frameHeaders(content[:headers])

	return &frame{named, content[headers:]}, err
}

// aString is the only type of header that says something here.
const aString = 7

func frameHeaders(from []byte) (map[string]string, error) {
	named := map[string]string{}
	for len(from) > 0 {
		size := int(from[0])
		if len(from) < size+4 || from[1+size] != aString {
			return nil, errFrame
		}
		name := string(from[1 : 1+size])
		from = from[size+2:]
		length := int(binary.BigEndian.Uint16(from))
		if len(from) < 2+length {
			return nil, errFrame
		}
		named[name], from = string(from[2:2+length]), from[2+length:]
	}

	return named, nil
}
