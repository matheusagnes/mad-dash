// Package drafts asks a model for a text that a program can check, as a formula or a SELECT.
// Only one that passes comes out, and nothing is done with it: a person accepts it first.
package drafts

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"go.laravel.com/web"

	"app/aikeys"
	"app/api"
	"app/engine/llm"
	"app/services"
)

// What a draft may cost.
const (
	tries    = 2
	patience = 60 * time.Second
)

// Draft is what somebody asks for.
type Draft struct {
	Instructions string
	// Request is what the person sent and what the text is about. It is data for the model, and
	// never a part of the instructions.
	Request   any
	MaxTokens int
	// Check gives the text as it is to be shown, or says what is wrong with it.
	Check func(text string) (string, error)
}

// Write asks with the account of the person, or with the one that the organization shares, and
// counts as one question of the month. The text is empty when no try passed.
func Write(r *web.Request, draft Draft) (string, error) {
	request, err := json.Marshal(draft.Request, json.Deterministic(true))
	if err != nil {
		return "", err
	}
	chosen, err := aikeys.ForMember(r, "", "")
	if err != nil {
		return "", err
	}
	reserved, err := aikeys.Reserve(r, chosen.Surface())
	if err != nil {
		return "", aikeys.Refused(err)
	}
	question := chosen.Question()
	question.Instructions, question.MaxTokens = draft.Instructions, draft.MaxTokens
	question.Messages = []llm.Message{{Role: llm.User, Text: string(request)}}

	ctx, cancel := context.WithTimeout(r, patience)
	defer cancel()
	text, spent, failed := draft.write(ctx, question)
	if err := reserved.Settle(context.WithoutCancel(r), spent, failed == nil); err != nil {
		return "", err
	}
	if refused, ok := errors.AsType[*llm.Error](failed); ok {
		return "", api.Fail(http.StatusBadGateway, api.AIUnavailable, refused.Error(), map[string]string{"provider": refused.Provider})
	}

	return text, failed
}

func (d Draft) write(ctx context.Context, question llm.Question) (text string, spent llm.Usage, err error) {
	for range tries {
		answer, err := services.From(ctx).Models.Ask(ctx, question, nil)
		if err != nil {
			return "", spent, err
		}
		spent.Input += answer.Usage.Input
		spent.Output += answer.Usage.Output
		text := bare(answer.Text)
		if text == "" {
			return "", spent, nil
		}
		checked, wrong := d.Check(text)
		if wrong == nil {
			return checked, spent, nil
		}
		question.Messages = append(question.Messages, llm.Message{Role: llm.Assistant, Text: answer.Text},
			llm.Message{Role: llm.User, Text: "That was refused: " + wrong.Error() + ". Send all of it again, corrected, and nothing else."})
	}

	return "", spent, nil
}

// bare takes a text out of the marks that models like to put around code.
func bare(text string) string {
	text = strings.TrimSpace(text)
	if fenced, ok := strings.CutPrefix(text, "```"); ok {
		lines := strings.Split(strings.TrimSuffix(strings.TrimSpace(fenced), "```"), "\n")
		if len(lines) > 1 && !slices.ContainsFunc([]rune(strings.TrimSpace(lines[0])), func(r rune) bool { return r < 'a' || r > 'z' }) {
			lines = lines[1:] // the name of a language
		}

		return strings.TrimSpace(strings.Join(lines, "\n"))
	}
	if inside := strings.Trim(text, "`"); strings.HasPrefix(text, "`") && strings.HasSuffix(text, "`") && !strings.Contains(inside, "`") {
		return strings.TrimSpace(inside)
	}

	return text
}
