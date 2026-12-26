package llm

import (
	"context"
	"encoding/json/jsontext"
	"strconv"
)

// Talk is one turn: the model answers, uses tools, reads what they gave, and answers
// again, until it has nothing more to use.
type Talk struct {
	Client   *Client
	Question Question
	// MaxSteps is how many times the model may answer. The last one is without tools.
	MaxSteps int
	// MaxTokens is for all of the answers and what was read for them. The model gets one
	// last answer after it. Zero is no limit.
	MaxTokens int64

	// Run never fails: what went wrong is for the model to read.
	Run func(context.Context, Call) Result
	// Holds is for a call that a person has to approve. It does not run. Nil holds none.
	Holds func(context.Context, Call) bool
	// On is told what happens, in order. Its error ends the turn. Nil is for who only
	// wants the end.
	On func(context.Context, Event) error
}

type Result struct {
	Value  jsontext.Value `json:"result"`
	Failed bool           `json:"failed,omitzero"`
}

// Event is one of the types below.
type Event interface{ event() }

type (
	// Delta is a piece of the text.
	Delta string
	// Answered comes after all of the text of an answer, and before its calls run.
	Answered struct{ Answer }
	Ran      struct {
		Call
		Result
	}
	Held struct{ Call }
)

func (Delta) event()    {}
func (Answered) event() {}
func (Ran) event()      {}
func (Held) event()     {}

// Outcome is how a turn ended.
type Outcome struct {
	Text  string // of the last answer
	Usage Usage  // of all of them
	// Waits is for calls that were held.
	Waits bool
}

func (t *Talk) Go(ctx context.Context) (Outcome, error) {
	var out Outcome
	question := t.Question
	question.Messages = append([]Message(nil), question.Messages...)
	names := map[string]bool{}
	for step := 1; ; step++ {
		question.WithoutTools = step >= t.MaxSteps || t.MaxTokens > 0 && out.Usage.Input+out.Usage.Output >= t.MaxTokens
		answer, err := t.Client.Ask(ctx, question, func(delta string) error { return t.tell(ctx, Delta(delta)) })
		if err != nil {
			return out, err
		}
		if question.WithoutTools {
			answer.Calls = nil
		}
		for i := range answer.Calls {
			// A call is known by its ID from here on, and some providers repeat them.
			id := &answer.Calls[i].ID
			if *id == "" || len(*id) > 64 || names[*id] {
				*id = "call_" + strconv.Itoa(step) + "_" + strconv.Itoa(i+1)
				answer.Raw = nil // it has the other one
			}
			names[*id] = true
		}
		if answer.Text == "" && len(answer.Calls) == 0 {
			out.Usage.add(answer.Usage)

			return out, &Error{Provider: question.Provider.Name, Problem: Silent}
		}
		out.Text = answer.Text
		out.Usage.add(answer.Usage)
		if err := t.tell(ctx, Answered{answer}); err != nil {
			return out, err
		}
		if len(answer.Calls) == 0 {
			return out, nil
		}

		question.Messages = append(question.Messages, Message{Role: Assistant, Text: answer.Text, Calls: answer.Calls, Raw: answer.Raw})
		for _, call := range answer.Calls {
			if err := ctx.Err(); err != nil {
				return out, context.Cause(ctx)
			}
			if t.Holds != nil && t.Holds(ctx, call) {
				out.Waits = true
				if err := t.tell(ctx, Held{call}); err != nil {
					return out, err
				}
				continue
			}
			result := t.Run(ctx, call)
			question.Messages = append(question.Messages, Message{Role: Tool, Text: string(result.Value), CallID: call.ID})
			if err := t.tell(ctx, Ran{call, result}); err != nil {
				return out, err
			}
		}
		if out.Waits {
			return out, nil
		}
	}
}

func (t *Talk) tell(ctx context.Context, event Event) error {
	if t.On == nil {
		return nil
	}

	return t.On(ctx, event)
}
