package llm

import (
	"context"
	"encoding/json/v2"
	"errors"
)

// Trial is what is known of a model after asking it something small.
type Trial struct {
	// Tools tells whether it can use them. Without tools a model cannot look at anything.
	Tools bool
	Usage Usage
}

const ready = "ready"

// Try asks a model to use a tool. Its error is about a model that does not even answer.
func (c *Client) Try(ctx context.Context, q Question) (Trial, error) {
	q.Instructions, q.MaxTokens = "You are being checked before people work with you.", 2048 // some think first
	q.Messages = []Message{{Role: User, Text: `Call the tool "ready" with the word "yes". Write nothing else.`}}
	q.Tools = []Function{{ready, "Says that you can use tools.", map[string]any{
		"type": "object", "properties": map[string]any{"word": map[string]any{"type": "string"}}, "required": []string{"word"},
	}}}
	answer, err := c.Ask(ctx, q, nil)
	if refused, ok := errors.AsType[*Error](err); ok && (refused.Problem == Refused || refused.Problem == NoModel) {
		// It may be the tools that it does not accept.
		q.Tools = nil
		q.Messages[0].Text = `Write the word "yes".`
		answer, err = c.Ask(ctx, q, nil)
	}
	trial := Trial{Usage: answer.Usage}
	for _, call := range answer.Calls {
		var sent struct {
			Word string `json:"word"`
		}
		trial.Tools = trial.Tools || call.Name == ready && json.Unmarshal(call.Arguments, &sent) == nil && sent.Word != ""
	}

	return trial, err
}
