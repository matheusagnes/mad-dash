// Package llm talks to language models, with the key of whoever asks. What a provider
// says when it refuses is never repeated: it may have the key in it.
package llm

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// Provider is where models answer.
type Provider struct {
	Name    string
	Address string // up to the version, without a slash at the end
	// Known are the models of a provider that has no list of them.
	Known []Model
	// Place is what whoever has the account types about where it is.
	Place Place
	// Keyless is for a server that may ask for no key.
	Keyless bool
	// Typed is for a provider that cannot tell which models the key may use.
	Typed bool

	speaks dialect
	// options are added to every question.
	options map[string]any
}

// Place is how somebody says where their account is.
type Place string

const (
	Fixed  Place = ""
	Site   Place = "address" // the address of a server
	Region Place = "region"  // of a cloud
)

type Model struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// Context is how many tokens fit, when that is known.
	Context int64 `json:"context,omitzero"`
}

const (
	OpenRouter = "openrouter"
	MiniMax    = "minimax"
	Anthropic  = "anthropic"
	OpenAI     = "openai"
	Gemini     = "gemini"
	Azure      = "azure"
	Bedrock    = "bedrock"
	Compatible = "compatible"
)

// Addresses are the ones of an installation. The one of Bedrock has {region} in it.
type Addresses struct{ OpenRouter, MiniMax, Anthropic, OpenAI, Gemini, Bedrock string }

// Providers are the ones that can be chosen, in the order people see them.
func Providers(at Addresses) []Provider {
	return []Provider{
		{Name: OpenRouter, Address: at.OpenRouter, speaks: completions{}},
		{Name: Anthropic, Address: at.Anthropic, speaks: messagesAPI{}},
		// Its newer models refuse max_tokens, as the ones that Azure has of it.
		{Name: OpenAI, Address: at.OpenAI, speaks: completions{limit: "max_completion_tokens"}},
		{Name: Gemini, Address: at.Gemini, speaks: completions{signed: true}},
		{Name: Azure, Place: Site, Typed: true, speaks: completions{limit: "max_completion_tokens", header: "api-key"}},
		{Name: Bedrock, Address: at.Bedrock, Place: Region, Typed: true, speaks: converse{}},
		// Without the option, what the model thinks comes inside its answer.
		{Name: MiniMax, Address: at.MiniMax, Known: miniMaxModels, speaks: completions{}, options: map[string]any{"reasoning_split": true}},
		{Name: Compatible, Place: Site, Keyless: true, speaks: completions{}},
	}
}

var region = regexp.MustCompile(`\A[a-z]{2}(-[a-z]+)+-[0-9]\z`)

// At is the provider where an account is, or false for a place that cannot be one. Whether the
// address may be reached is decided when it is.
func (p *Provider) At(place string) (*Provider, bool) {
	there := *p
	switch p.Place {
	case Fixed:
		return p, place == ""
	case Region:
		if !region.MatchString(place) {
			return nil, false
		}
		there.Address = strings.ReplaceAll(p.Address, "{region}", place)
	case Site:
		site, err := url.Parse(place)
		if err != nil || site.Scheme != "https" && site.Scheme != "http" || site.Hostname() == "" ||
			site.User != nil || site.RawQuery != "" || site.ForceQuery || site.Fragment != "" {
			return nil, false
		}
		site.Path = strings.TrimRight(site.Path, "/")
		if p.Name == Azure && site.Path == "" {
			site.Path = "/openai/v1"
		}
		there.Address = site.String()
	}

	return &there, true
}

// Find returns nil when there is none with the name.
func Find(providers []Provider, name string) *Provider {
	i := slices.IndexFunc(providers, func(p Provider) bool { return p.Name == name })
	if i < 0 {
		return nil
	}

	return &providers[i]
}

// Fitting is the model to ask for when nobody chose one of this provider, or empty when only
// a person can say. The default of an installation is of the provider it names.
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
	Declined    Problem = "declined"
	Unchosen    Problem = "no_model_chosen"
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
	case Unchosen:
		return fmt.Sprintf("Choose a model of %s in the assistant settings.", e.Provider)
	case Declined:
		return "The model declined to answer this. Ask in another way, or choose another model."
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
	case http.StatusBadRequest, http.StatusUnprocessableEntity, http.StatusFailedDependency:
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
