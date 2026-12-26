// Package llm talks to language models, with the key of whoever asks. What a provider
// says when it refuses is never repeated: it may have the key in it.
package llm

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

// Provider answers in the format of OpenAI's chat completions.
type Provider struct {
	Name    string
	Address string // up to the version, without a slash at the end
	// Known are the models of a provider that has no list of them.
	Known []Model
	// options are added to every question.
	options map[string]any
}

type Model struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// Context is how many tokens fit, when that is known.
	Context int64 `json:"context,omitzero"`
}

const (
	OpenRouter = "openrouter"
	MiniMax    = "minimax"
)

// Providers are the ones that can be chosen, in the order people see them. The addresses
// are the ones of an installation.
func Providers(openRouter, miniMax string) []Provider {
	return []Provider{
		{Name: OpenRouter, Address: openRouter},
		// Without the option, what the model thinks comes inside its answer.
		{Name: MiniMax, Address: miniMax, Known: miniMaxModels, options: map[string]any{"reasoning_split": true}},
	}
}

// Find returns nil when there is none with the name.
func Find(providers []Provider, name string) *Provider {
	i := slices.IndexFunc(providers, func(p Provider) bool { return p.Name == name })
	if i < 0 {
		return nil
	}

	return &providers[i]
}

// Fitting is the model to ask for. A provider with models of its own does not know the
// names of the others, which have a slash.
func (p *Provider) Fitting(model string) string {
	if p.Known != nil && (model == "" || strings.Contains(model, "/")) {
		return p.Known[0].ID
	}

	return model
}

var miniMaxModels = []Model{
	{"MiniMax-M2", "MiniMax M2", 204_800},
	{"MiniMax-M2.1", "MiniMax M2.1", 204_800},
	{"MiniMax-M2.1-highspeed", "MiniMax M2.1 Highspeed", 204_800},
	{"MiniMax-M2.5", "MiniMax M2.5", 204_800},
	{"MiniMax-M2.5-highspeed", "MiniMax M2.5 Highspeed", 204_800},
	{"MiniMax-M2.7", "MiniMax M2.7", 204_800},
	{"MiniMax-M2.7-highspeed", "MiniMax M2.7 Highspeed", 204_800},
}

// Problem is why there is no answer.
type Problem string

const (
	KeyRefused  Problem = "key_refused"
	NoCredit    Problem = "no_credit"
	NoModel     Problem = "model_unavailable"
	TooMany     Problem = "too_many_requests"
	TooLong     Problem = "too_long"
	Refused     Problem = "refused"
	Slow        Problem = "timeout"
	Silent      Problem = "no_answer"
	Unavailable Problem = "unavailable"
)

// Error has only words of ours.
type Error struct {
	Provider string
	Problem  Problem
	Status   int // of the answer, or 0 when there was none
}

func (e *Error) Error() string {
	switch e.Problem {
	case KeyRefused:
		return fmt.Sprintf("%s refused the API key. Check it in the assistant settings.", e.Provider)
	case NoCredit:
		return fmt.Sprintf("The %s account has no credit left.", e.Provider)
	case NoModel:
		return fmt.Sprintf("%s does not offer the chosen model. Choose another in the assistant settings.", e.Provider)
	case TooMany:
		return fmt.Sprintf("%s is receiving too many requests with this key. Try again in a moment.", e.Provider)
	case TooLong:
		return "The conversation is too long for the model. Start a new one."
	case Refused:
		return fmt.Sprintf("%s did not accept the request. Another model may work.", e.Provider)
	case Silent:
		return "The model did not write an answer. Try again, or choose another model."
	case Slow:
		return fmt.Sprintf("%s took too long to answer.", e.Provider)
	default:
		return fmt.Sprintf("%s could not answer right now.", e.Provider)
	}
}

func (p *Provider) refused(status int) error {
	problem := Unavailable
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		problem = KeyRefused
	case http.StatusPaymentRequired:
		problem = NoCredit
	case http.StatusNotFound:
		problem = NoModel
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		problem = Slow
	case http.StatusRequestEntityTooLarge:
		problem = TooLong
	case http.StatusTooManyRequests:
		problem = TooMany
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		problem = Refused
	}

	return &Error{p.Name, problem, status}
}

// lost is about an answer that did not come, or stopped halfway. Whoever gave up gets the
// error of their own context.
func (p *Provider) lost(asked, call context.Context, err error) error {
	switch {
	case asked.Err() != nil:
		return context.Cause(asked)
	case call.Err() != nil, errors.Is(err, context.DeadlineExceeded):
		return &Error{p.Name, Slow, 0}
	default:
		return &Error{p.Name, Unavailable, 0}
	}
}
