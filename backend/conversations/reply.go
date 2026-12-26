package conversations

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"errors"
	"net/http"
	"slices"
	"strings"

	"go.laravel.com/web"

	"app/aikeys"
	"app/api"
	"app/engine/llm"
	"app/models"
	"app/tools"
)

// Reply is an answer in one piece, for what is not the chat of the studio.
type Reply struct {
	Conversation *models.Conversation
	Text         string
	Steps        []Step
}

// Step is something that the model looked at on the way.
type Step struct {
	Tool   string         `json:"tool"`
	Input  jsontext.Value `json:"input"`
	Output jsontext.Value `json:"output,omitzero"`
	Error  string         `json:"error,omitzero"`
}

// Answer asks as the member of the request, and waits. The model only has tools that read: there
// is nobody in front of it to agree with a change. A conversation goes on by its ID, or a new one
// begins.
func Answer(r *web.Request, question, id string) (*Reply, error) {
	chosen, err := aikeys.ForMember(r, "", "")
	if err != nil {
		return nil, err
	}
	turn := &Turn{Chosen: chosen, OnlyReads: true}
	if id != "" {
		if turn.Conversation, err = Find(r, id); err != nil {
			return nil, err
		}
	}
	if turn.Reserved, err = aikeys.Reserve(r, chosen.Surface()); err != nil {
		return nil, aikeys.Refused(err)
	}
	if turn.Conversation == nil {
		turn.Conversation, err = Start(r, question, "", false)
	}
	if err == nil {
		err = Ask(r, turn.Conversation, question, false)
	}
	if err != nil {
		return nil, errors.Join(err, turn.Reserved.Settle(r, llm.Usage{}, false))
	}

	reply := &Reply{Conversation: turn.Conversation, Steps: []Step{}}
	var said strings.Builder
	at := map[string]int{}
	turn.Emit = func(frame Frame) error {
		switch frame.Type {
		case "text-start":
			said.Reset() // what was said before a tool ran is about what it was going to do
		case "text-delta":
			said.WriteString(frame.Delta)
		case "tool-input-available":
			at[frame.ToolCallID] = len(reply.Steps)
			reply.Steps = append(reply.Steps, Step{Tool: frame.ToolName, Input: frame.Input})
		case "tool-output-available":
			reply.Steps[at[frame.ToolCallID]].Output = frame.Output
		case "tool-output-error":
			reply.Steps[at[frame.ToolCallID]].Error = frame.ErrorText
		}

		return nil
	}
	err = turn.Go(r)
	reply.Text = strings.TrimSpace(said.String())

	return reply, unanswered(r, err)
}

// unanswered gives a code to what stops a turn.
func unanswered(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	details := map[string]string{"reason": "failed"}
	if refused, ok := errors.AsType[*llm.Error](err); ok {
		details["provider"], details["reason"] = refused.Provider, string(refused.Problem)
	} else if errors.Is(err, context.DeadlineExceeded) {
		details["reason"] = string(llm.Slow)
	}

	return api.Fail(http.StatusBadGateway, api.AIUnavailable, cmp.Or(Problem(ctx, err), "The question was interrupted."), details)
}

// onlyReads takes out of the tools what changes anything.
func onlyReads(usable []*tools.Tool) []*tools.Tool {
	return slices.DeleteFunc(usable, func(tool *tools.Tool) bool { return tool.Scope() != tools.ToRead })
}

const readingOnly = `

## From outside of the studio

This question came from another program, and nobody can approve anything here. You only have tools that
read. When the person wants to create, change, share or delete something, say that it is done in the studio.
Answer in one message, without asking to click anywhere in it.`
