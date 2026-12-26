// Package explainer answers questions about one published dashboard, for people without an
// account. All it can do is read the cards of the version that the visitor sees, with the
// filters that hold for them.
package explainer

import (
	"context"
	_ "embed"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"go.laravel.com/rate"

	"app/aikeys"
	"app/api"
	"app/boards"
	"app/connectors"
	"app/engine/connector"
	"app/engine/failure"
	"app/engine/llm"
	"app/models"
	"app/outside"
	"app/services"
	"app/tenant"
)

//go:embed instructions.md
var instructions string

// What one question may cost, besides the limits of the settings.
const maxTokens, maxAnswer, maxReads = 200_000, 4096, 12

type Answer struct {
	Text  string
	Quota aikeys.Quota
}

// Ask spends the key of the organization of the dashboard. Nothing that a provider says
// goes to the visitor: it may be about the account of the organization.
func Ask(ctx context.Context, visit *outside.Visit, document *boards.Document, question string) (*Answer, error) {
	settings := &services.From(ctx).Settings.AI
	limits := &settings.Visitors
	if !visit.AI || !services.From(ctx).Settings.Embed.AI {
		return nil, api.Fail(http.StatusForbidden, api.AIEmbedDisabled, "The assistant is not enabled for this dashboard.")
	}
	question = strings.TrimSpace(question)
	if question == "" {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "Ask a question.", map[string]string{"field": "q"})
	}
	if letters := []rune(question); len(letters) > limits.Question {
		question = string(letters[:limits.Question])
	}
	chosen, err := aikeys.OfOrganization(ctx)
	if err != nil {
		return nil, err
	}
	if chosen == nil {
		return nil, unavailable("The assistant is not available on this dashboard.")
	}
	if err := slowDown(ctx, visit); err != nil {
		return nil, err
	}
	surface := aikeys.Links
	if visit.Channel == models.EmbedChannel {
		surface = aikeys.Embeds
	}
	reserved, err := aikeys.Reserve(ctx, surface)
	if over, ok := errors.AsType[*aikeys.Exhausted](err); ok {
		return nil, api.Fail(http.StatusTooManyRequests, api.AIEmbedLimitReached, "This dashboard has reached its monthly assistant limit.",
			failure.Details("limit", over.Quota.Limit, "period", over.Period))
	}
	if err != nil {
		return nil, err
	}

	turn, cancel := context.WithTimeout(ctx, limits.Timeout)
	defer cancel()
	sources, _ := document.Sources()
	guides, err := connectors.Shown(ctx, sources)
	if err != nil {
		return nil, err
	}
	reader := &reader{visit: visit, document: document, limits: limits}
	asked := chosen.Question()
	of := tenant.Organization(ctx).Assistant()
	asked.Instructions, asked.Tools, asked.MaxTokens = of.Guide(instructed(guides), of.VisitorInstructions), functions, min(settings.Answer, maxAnswer)
	asked.Messages = []llm.Message{{Role: llm.User, Text: question}}
	talk := llm.Talk{Client: services.From(ctx).Models, Question: asked, MaxSteps: limits.Steps, MaxTokens: maxTokens, Run: reader.run}
	outcome, failed := talk.Go(turn)
	if err := reserved.Settle(context.WithoutCancel(ctx), outcome.Usage, failed == nil || ctx.Err() != nil); err != nil {
		return nil, err
	}
	if failed != nil {
		if ctx.Err() == nil {
			slog.WarnContext(ctx, "The assistant did not answer a visitor.", "error", failed, "dashboard", visit.Dashboard.ULID)
		}

		return nil, unavailable("The assistant could not answer right now.")
	}
	left := aikeys.Quota{Remaining: -1}
	if limit, err := aikeys.Tightest(ctx, surface); err != nil {
		return nil, err
	} else if limit != nil {
		left = limit.Quota
	}

	return &Answer{strings.TrimSpace(outcome.Text), left}, nil
}

// instructed adds how the numbers of the services in the dashboard are counted.
func instructed(guides map[string]string) string {
	text := instructions
	if len(guides) > 0 {
		text += "\nHow the numbers of this dashboard are counted:\n"
	}
	for _, name := range slices.Sorted(maps.Keys(guides)) {
		text += "\n- " + connector.Find(name).Spec().Title + ": " + guides[name] + "\n"
	}

	return text
}

func unavailable(message string) error {
	return api.Fail(http.StatusServiceUnavailable, api.AIEmbedUnavailable, message)
}

// slowDown counts each token or link, and all of the ones of the organization, which pays.
func slowDown(ctx context.Context, visit *outside.Visit) error {
	limits := &services.From(ctx).Settings.AI.Visitors
	home := "md-ai-visitors:" + strconv.FormatInt(tenant.Organization(ctx).ID, 10)
	for _, bucket := range []struct {
		key string
		max int
	}{{home + ":" + visit.Credential(), limits.PerCredential}, {home, limits.PerHome}} {
		if bucket.max <= 0 {
			continue
		}
		_, err := rate.Attempt(ctx, bucket.key, rate.PerMinute(bucket.max))
		if many, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
			return api.Fail(http.StatusTooManyRequests, api.RateLimitExceeded, "Too many questions in a short time. Try again in a moment.",
				map[string]int{"retryAfter": max(1, int(many.RetryAfter.Seconds()+0.999))})
		}
		if err != nil {
			return err
		}
	}

	return nil
}
