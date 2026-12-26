package deliveries

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"regexp"
	"strings"

	"go.laravel.com/lang"

	"app/aikeys"
	"app/engine/insight"
	"app/engine/llm"
	"app/notify"
	"app/services"
)

//go:embed narrator.md
var narrator string

// What a model gets to read, may spend, and may write.
const maxNarrated, narratorTokens, maxNarrative = 8, 2048, 1500

// address finds what an email program would turn into a link. The text comes from the names
// in the data, and nobody checks it before it is sent.
var address = regexp.MustCompile(`(?i)://|www\.|\S@\S|[\p{L}\d-]\.[a-z]{2,}(/|\b)`)

// narrate asks for a text about the findings, with the key of the organization. A report
// goes out all the same without it.
func narrate(ctx context.Context, report *notify.Report) string {
	settings := &services.From(ctx).Settings.AI
	if len(report.Findings) == 0 || !settings.Digests {
		return ""
	}
	text, err := narrative(ctx, report, settings)
	if err != nil {
		if ctx.Err() == nil {
			slog.WarnContext(ctx, "No model wrote about a report.", "error", err)
		}

		return ""
	}

	return text
}

var errAddress = errors.New("the text has an address")

func narrative(ctx context.Context, report *notify.Report, settings *services.AISettings) (string, error) {
	chosen, err := aikeys.OfOrganization(ctx)
	if err != nil || chosen == nil {
		return "", err
	}
	document, err := json.Marshal(struct {
		Language string            `json:"language"`
		Findings []insight.Finding `json:"findings"`
		Drills   []insight.Drill   `json:"drills"`
	}{lang.Locale(ctx), report.Findings[:min(len(report.Findings), maxNarrated)], report.Drills[:min(len(report.Drills), maxNarrated)]})
	if err != nil {
		return "", err
	}
	reserved, _, err := aikeys.Reserve(ctx, aikeys.Digests, 0)
	if err != nil {
		return "", err
	}
	question := chosen.Question()
	question.Instructions, question.MaxTokens = narrator, min(settings.Answer, narratorTokens)
	question.Messages = []llm.Message{{Role: llm.User, Text: string(document)}}
	call, cancel := context.WithTimeout(ctx, settings.DigestTimeout)
	defer cancel()
	answer, failed := services.From(ctx).Models.Ask(call, question, nil)
	if err := errors.Join(failed, reserved.Settle(context.WithoutCancel(ctx), answer.Usage, failed == nil)); err != nil {
		return "", err
	}
	text := strings.TrimSpace(answer.Text)
	if address.MatchString(text) {
		return "", errAddress
	}
	if letters := []rune(text); len(letters) > maxNarrative {
		text = strings.TrimSpace(string(letters[:maxNarrative])) + "…"
	}

	return text, nil
}
