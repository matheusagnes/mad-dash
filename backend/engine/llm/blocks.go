package llm

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"strings"
)

// part is a piece of an answer that comes in blocks: a text, a thought or a call.
type part struct {
	kind            string
	text, signature strings.Builder
	// hidden is a thought that only the provider can read.
	hidden string
	call   *building
}

const (
	aText    = "text"
	aThought = "thinking"
	aHidden  = "redacted_thinking"
	aCall    = "tool_use"
)

// parts are the blocks of one answer, by their number.
type parts []*part

// maxParts has room for a thought and a text before each call.
const maxParts = 4 * maxCalls

func (p *parts) at(index int) (*part, error) {
	if index < 0 || index >= maxParts {
		return nil, errTooMuch
	}
	for len(*p) <= index {
		*p = append(*p, &part{})
	}

	return (*p)[index], nil
}

// calling makes a part a call.
func (r *reader) calling(p *part, id, name string) error {
	call, err := r.call(len(r.calls))
	if err != nil {
		return err
	}
	call.id, call.name = id, name
	p.kind, p.call = aCall, call

	return nil
}

var errOrder = errors.New("the model sent a piece of nothing")

// whole writes the answer again, in the words of a dialect. A part it gives nil for is left out.
func (p parts) whole(written func(*part) any) (jsontext.Value, error) {
	blocks := []any{}
	for _, one := range p {
		if block := written(one); block != nil {
			blocks = append(blocks, block)
		}
	}

	return json.Marshal(blocks, json.Deterministic(true), jsontext.AllowInvalidUTF8(true))
}

// words are how a dialect writes what is in a message.
type words struct {
	text   func(string) any
	call   func(Call) any
	result func(Message) any
}

type spoken struct {
	Role    Role `json:"role"`
	Content any  `json:"content"`
}

// conversation puts what the tools gave, and what the person wrote after it, in one message:
// these dialects have only two sides, who take turns.
func (w words) conversation(messages []Message) []spoken {
	var told []spoken
	for _, message := range messages {
		role, blocks := User, []any{}
		switch message.Role {
		case Tool:
			blocks = append(blocks, w.result(message))
		case Assistant:
			role = Assistant
			if message.Raw != nil {
				told = append(told, spoken{role, message.Raw})

				continue
			}
			fallthrough
		default:
			if message.Text != "" {
				blocks = append(blocks, w.text(message.Text))
			}
			for _, call := range message.Calls {
				blocks = append(blocks, w.call(call))
			}
		}
		if len(blocks) == 0 {
			continue
		}
		if last := len(told) - 1; last >= 0 && told[last].Role == role {
			if before, ok := told[last].Content.([]any); ok {
				told[last].Content = append(before, blocks...)

				continue
			}
		}
		told = append(told, spoken{role, blocks})
	}

	return told
}
