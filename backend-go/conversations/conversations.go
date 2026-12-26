// Package conversations is the chat of the studio: what was said, the turns of the model,
// and what a person has to approve. A conversation is only of who made it.
package conversations

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/str"

	"app/api"
	"app/engine/llm"
	"app/models"
	"app/tenant"
)

// agent is what the messages of this chat are written down to.
const agent = `App\Ai\Agents\StudioAssistant`

// Mine are the conversations of the member in the current organization.
func Mine(ctx context.Context) *model.Builder[models.Conversation] {
	return tenant.Query[models.Conversation](ctx).
		WhereEq("participant_type", models.UserType).WhereEq("participant_id", tenant.UserID(ctx))
}

func Find(ctx context.Context, id string) (*models.Conversation, error) {
	found, err := Mine(ctx).WhereEq("id", id).First(ctx)
	if db.IsNotFound(err) {
		return nil, api.Fail(http.StatusNotFound, api.AIConversationNotFound, "Conversation not found.", map[string]string{"conversationId": id})
	}

	return &found, err
}

// Start makes one that has the first message for a title.
func Start(ctx context.Context, message string) (*models.Conversation, error) {
	conversation := models.Conversation{
		ID: str.UUID7(), ParticipantType: models.UserType, ParticipantID: tenant.UserID(ctx), Title: titleOf(message),
	}

	return &conversation, tenant.Create(ctx, &conversation)
}

const maxTitle = 100

// titleOf cuts between words.
func titleOf(message string) string {
	message = strings.TrimSpace(message)
	if utf8.RuneCountInString(message) <= maxTitle {
		return message
	}
	letters := []rune(message)
	title := string(letters[:maxTitle])
	if at := strings.LastIndexAny(title, " \t\r\n"); at > 0 && letters[maxTitle] != ' ' {
		title = title[:at]
	}

	return strings.TrimSpace(title) + "..."
}

func messages(conversation *models.Conversation) *model.Builder[models.ConversationMessage] {
	return model.Query[models.ConversationMessage]().WhereEq("conversation_id", conversation.ID)
}

// Last are the newest messages, from the oldest of them.
func Last(ctx context.Context, conversation *models.Conversation, most int) ([]models.ConversationMessage, error) {
	found, err := messages(conversation).OrderByDesc("id").Limit(most).Get(ctx)
	slices.Reverse(found)

	return found, err
}

// add stores a message after the others: an ID has the time, but two of the same
// millisecond have no order.
func add(ctx context.Context, conversation *models.Conversation, message *models.ConversationMessage) error {
	last, err := messages(conversation).OrderByDesc("id").Limit(1).Get(ctx)
	if err != nil {
		return err
	}
	for message.ID == "" || len(last) > 0 && message.ID <= last[0].ID {
		message.ID = str.UUID7()
	}
	message.ConversationID, message.Agent = conversation.ID, agent
	message.ParticipantType, message.ParticipantID = &conversation.ParticipantType, &conversation.ParticipantID
	for _, list := range []*string{&message.Attachments, &message.ToolCalls, &message.ToolResults, &message.Usage, &message.Meta} {
		if *list == "" {
			*list = "[]"
		}
	}
	if err := model.Create(ctx, message); err != nil {
		return err
	}

	return model.Update(ctx, conversation, db.Values{"updated_at": date.Now(ctx)})
}

// Result is what a tool gave, as it is stored.
type Result struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	llm.Result
}

// Calls are the tools that a message wanted to use, and Results what they gave.
func Calls(message *models.ConversationMessage) ([]llm.Call, error) {
	var calls []llm.Call
	err := json.Unmarshal([]byte(message.ToolCalls), &calls)

	return slices.DeleteFunc(calls, func(c llm.Call) bool { return c.ID == "" }), err
}

func Results(message *models.ConversationMessage) ([]Result, error) {
	var results []Result
	err := json.Unmarshal([]byte(message.ToolResults), &results)

	return slices.DeleteFunc(results, func(r Result) bool { return r.ID == "" }), err
}

// Ask stores what the person wrote. What was waiting for them is not going to happen.
func Ask(ctx context.Context, conversation *models.Conversation, text string) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		waiting, err := messages(conversation).WhereNotNull("approval_state").LockForUpdate().Get(ctx)
		if err != nil {
			return err
		}
		for i := range waiting {
			row := &waiting[i]
			calls, err := pending(row)
			if err != nil {
				return err
			}
			for _, call := range calls {
				if err := addResult(ctx, row, call, denied("")); err != nil {
					return err
				}
			}
			if err := model.Update(ctx, row, db.Values{"approval_state": nil}); err != nil {
				return err
			}
		}

		return add(ctx, conversation, &models.ConversationMessage{Role: string(llm.User), Content: text})
	})
}

// Decision is what a person says about one call.
type Decision struct {
	Approved bool
	Reason   string
}

// Decided are the calls that a person decided about, taken out of the ones that wait: none
// of them can be decided twice.
type Decided struct {
	message *models.ConversationMessage
	calls   []llm.Call
	by      map[string]Decision
	// left is for others that still wait.
	left bool
}

// Decide takes the calls before they run, with the arguments that were stored when the
// model asked. Neither the model nor the request can change them.
func Decide(ctx context.Context, conversation *models.Conversation, decisions map[string]Decision) (*Decided, error) {
	decided := &Decided{by: decisions}
	err := db.Transaction(ctx, func(ctx context.Context) error {
		waiting, err := messages(conversation).WhereNotNull("approval_state").LockForUpdate().Get(ctx)
		if err != nil {
			return err
		}
		for i := range waiting {
			calls, err := pending(&waiting[i])
			if err != nil {
				return err
			}
			var left []string
			for _, call := range calls {
				if _, ok := decisions[call.ID]; ok {
					decided.calls = append(decided.calls, call)
				} else {
					left = append(left, call.ID)
				}
			}
			if len(left) < len(calls) {
				decided.message, decided.left = &waiting[i], len(left) > 0

				break
			}
		}
		if len(decided.calls) != len(decisions) {
			return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "This action is no longer waiting for approval.",
				map[string]string{"field": "decisions"})
		}
		calls, err := pending(decided.message)
		if err != nil {
			return err
		}
		left := slices.DeleteFunc(calls, func(c llm.Call) bool { _, ok := decisions[c.ID]; return ok })

		return model.Update(ctx, decided.message, db.Values{"approval_state": stateOf(left)})
	})

	return decided, err
}

// stateOf writes down the calls that wait, or nil when none does.
func stateOf(calls []llm.Call) any {
	if len(calls) == 0 {
		return nil
	}
	ids := make([]string, len(calls))
	for i, call := range calls {
		ids[i] = call.ID
	}
	written, _ := json.Marshal(ids) // texts can always be written

	return string(written)
}

// pending are the calls of a message that wait for a person.
func pending(message *models.ConversationMessage) ([]llm.Call, error) {
	var ids []string
	if err := json.Unmarshal([]byte(*message.ApprovalState), &ids); err != nil {
		return nil, err
	}
	calls, err := Calls(message)

	return slices.DeleteFunc(calls, func(c llm.Call) bool { return !slices.Contains(ids, c.ID) }), err
}

// addResult reads the row again, because another decision may have added one.
func addResult(ctx context.Context, message *models.ConversationMessage, call llm.Call, result llm.Result) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		row, err := model.Query[models.ConversationMessage]().WhereEq("id", message.ID).LockForUpdate().First(ctx)
		if err != nil {
			return err
		}
		results, err := Results(&row)
		if err != nil {
			return err
		}
		written, err := json.Marshal(append(results, Result{call.ID, call.Name, result}))
		if err != nil {
			return err
		}

		return model.Update(ctx, &row, db.Values{"tool_results": string(written)})
	})
}

func denied(reason string) llm.Result {
	if reason == "" {
		reason = "The person did not approve it."
	}
	value, err := json.Marshal(map[string]any{
		"denied": true, "reason": reason, "note": "It was not done. Do not try the same thing in another way: ask the person what they want.",
	})
	if err != nil {
		value = jsontext.Value(`{"denied":true}`)
	}

	return llm.Result{Value: value, Failed: true}
}
