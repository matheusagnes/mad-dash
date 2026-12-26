// Package captcha asks a service whether a person, and not a program, filled in a form. It is
// off unless the installation turns it on: the limits of attempts do more, and whoever signs
// in does not have to load the program of another company.
package captcha

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"go.laravel.com/httpclient"
)

// Settings are the ones of the service.
type Settings struct {
	Provider string // MD_CAPTCHA_PROVIDER, a name of services
	SiteKey  string // MD_CAPTCHA_SITE_KEY, which the browser knows
	Secret   string // MD_CAPTCHA_SECRET
}

// services are where each one answers. They speak the same protocol.
var services = map[string]string{
	"turnstile": "https://challenges.cloudflare.com/turnstile/v0/siteverify",
	"hcaptcha":  "https://api.hcaptcha.com/siteverify",
}

// origins are where the browser loads the program of each one from.
var origins = map[string][]string{
	"turnstile": {"https://challenges.cloudflare.com"},
	"hcaptcha":  {"https://hcaptcha.com", "https://*.hcaptcha.com"},
}

// Origins are the addresses that the page of the sign-in needs, none when it is off.
func (s Settings) Origins() []string { return origins[s.Provider] }

type verdict struct {
	Success bool     `json:"success"`
	Errors  []string `json:"error-codes"`
}

func (s Settings) Enabled() bool { return s.Provider != "" }

// Problem is why it could not work.
func (s Settings) Problem() error {
	if !s.Enabled() {
		return nil
	}
	if services[s.Provider] == "" {
		return fmt.Errorf("MD_CAPTCHA_PROVIDER is turnstile or hcaptcha, not %q", s.Provider)
	}
	if s.SiteKey == "" || s.Secret == "" {
		return errors.New("MD_CAPTCHA_PROVIDER also needs MD_CAPTCHA_SITE_KEY and MD_CAPTCHA_SECRET")
	}

	return nil
}

// Check tells whether the answer of a browser is good. An error is of the service, and says
// nothing about who asks. The address of the person is not sent.
func (s Settings) Check(ctx context.Context, answer string) (bool, error) {
	if answer == "" {
		return false, nil
	}
	res, err := httpclient.Timeout(5*time.Second).
		Form(url.Values{"secret": {s.Secret}, "sitekey": {s.SiteKey}, "response": {answer}}).
		EnsureSuccessful().Post(ctx, services[s.Provider])
	if err != nil {
		return false, err
	}
	said, err := res.JSON[verdict]()
	if err != nil {
		return false, err
	}
	for _, code := range said.Errors {
		switch code {
		case "missing-input-secret", "invalid-input-secret", "sitekey-secret-mismatch", "internal-error":
			return false, fmt.Errorf("captcha: %s", code)
		}
	}

	return said.Success, nil
}
