// Package oidc signs people in at the identity provider of the whole installation, which
// the environment names.
package oidc

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	openid "github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"app/attributes"
	"app/engine/network"
	"app/engine/ordered"
	"app/input"
)

// Settings are the MD_OIDC_* variables.
type Settings struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	Scopes       []string
	Attributes   string        // "seller_code=employee_number; region", for the rules about rows
	Callback     string        // where the provider sends the browser back to
	DiscoveryAge time.Duration // for how long the addresses and the keys of the provider are kept
	Timeout      time.Duration // of each request to the provider
}

// Client talks to the provider. It is shared by every request.
type Client struct {
	settings Settings
	names    map[string]string // of the attributes
	http     *http.Client

	mu    sync.Mutex
	found *provider
}

type provider struct {
	*openid.Provider
	style oauth2.AuthStyle
	until time.Time
}

func New(settings Settings) *Client {
	names, _ := attributes.Names(settings.Attributes)

	return &Client{settings: settings, names: names, http: network.Client(&network.Guard{}, settings.Timeout)}
}

// Problem is why it could not work.
func (s Settings) Problem() error {
	if _, err := attributes.Names(s.Attributes); err != nil {
		return fmt.Errorf("MD_OIDC_ATTRIBUTES: %w", err)
	}

	return nil
}

func (c *Client) Enabled() bool {
	return c.settings.Issuer != "" && c.settings.ClientID != "" && c.settings.ClientSecret != ""
}

// Callback is the address registered at the provider.
func (c *Client) Callback() string { return c.settings.Callback }

// Handshake is what the browser keeps while the person is at the provider. It is secret,
// and only the browser that started can finish: with the answer of somebody else, a person
// would work inside the account of whoever sent them the link.
type Handshake struct {
	State    string    `json:"state"`
	Nonce    string    `json:"nonce"`
	Verifier string    `json:"verifier"`
	Until    time.Time `json:"until"`
}

// Start returns the address at the provider to send the browser to.
func (c *Client) Start(ctx context.Context, until, now time.Time) (string, Handshake, error) {
	provider, err := c.discover(ctx, now)
	if err != nil {
		return "", Handshake{}, err
	}
	handshake := Handshake{rand.Text(), rand.Text(), oauth2.GenerateVerifier(), until}

	return c.config(provider).AuthCodeURL(handshake.State,
		openid.Nonce(handshake.Nonce), oauth2.S256ChallengeOption(handshake.Verifier)), handshake, nil
}

// Identity is who the provider says that came.
type Identity struct {
	Email  string
	Name   string
	Locale string // empty when the provider does not say

	Attributes attributes.Values
}

// Finish trades the answer of the provider, which came in the query, for who the person
// is. The errors are for the log: the browser is only told that it did not work.
func (c *Client) Finish(ctx context.Context, answer url.Values, handshake Handshake, now time.Time) (Identity, error) {
	if refusal := answer.Get("error"); refusal != "" {
		return Identity{}, fmt.Errorf("oidc: the provider answered %.100q", refusal)
	}
	if handshake.State == "" || !now.Before(handshake.Until) || !same(answer.Get("state"), handshake.State) {
		return Identity{}, errors.New("oidc: the answer is not for a sign-in of this browser")
	}
	provider, err := c.discover(ctx, now)
	if err != nil {
		return Identity{}, err
	}

	token, err := c.config(provider).Exchange(openid.ClientContext(ctx, c.http), answer.Get("code"), oauth2.VerifierOption(handshake.Verifier))
	if refused, ok := errors.AsType[*oauth2.RetrieveError](err); ok {
		// Its text has the whole answer of the provider.
		return Identity{}, fmt.Errorf("oidc: the code was refused with %d %.100q", refused.Response.StatusCode, refused.ErrorCode)
	}
	if err != nil {
		return Identity{}, fmt.Errorf("oidc: exchanging the code: %w", err)
	}
	raw, _ := token.Extra("id_token").(string)
	verified, err := provider.Verifier(&openid.Config{
		ClientID: c.settings.ClientID,
		// Never what the token says of itself.
		SupportedSigningAlgs: []string{openid.RS256},
		// The clocks of two servers are never the same.
		Now: func() time.Time { return now.Add(-time.Minute) },
	}).Verify(ctx, raw)
	if err != nil {
		return Identity{}, err
	}
	if !same(verified.Nonce, handshake.Nonce) {
		return Identity{}, errors.New("oidc: the token was issued for another sign-in")
	}
	var claims claims
	if err := verified.Claims(&claims); err != nil {
		return Identity{}, fmt.Errorf("oidc: reading the claims: %w", err)
	}
	if party := claims.AuthorizedParty; party != c.settings.ClientID && (party != "" || len(verified.Audience) > 1) {
		return Identity{}, errors.New("oidc: the token was issued to another client")
	}

	identity, err := claims.identity()
	if err != nil || len(c.names) == 0 {
		return identity, err
	}
	var every map[string]jsontext.Value
	if err := verified.Claims(&every); err != nil {
		return Identity{}, fmt.Errorf("oidc: reading the claims: %w", err)
	}
	identity.Attributes = attributes.From(c.names, func(claim string) []string {
		value, err := ordered.Decode(every[claim])
		if err != nil {
			return nil
		}

		return attributes.Text(value)
	})

	return identity, nil
}

func same(got, want string) bool {
	return want != "" && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

type claims struct {
	AuthorizedParty   string `json:"azp"`
	Email             any    `json:"email"`
	EmailVerified     any    `json:"email_verified"`
	Name              any    `json:"name"`
	PreferredUsername any    `json:"preferred_username"`
	GivenName         any    `json:"given_name"`
	FamilyName        any    `json:"family_name"`
	Locale            any    `json:"locale"`
}

func (c claims) identity() (Identity, error) {
	text := func(claim any) string {
		read, _ := claim.(string)

		return strings.TrimSpace(strings.ReplaceAll(read, "\x00", ""))
	}
	email := strings.ToLower(text(c.Email))
	if !input.IsEmail(email) || len([]rune(email)) > 255 {
		return Identity{}, errors.New("oidc: the token has no email address")
	}
	// Some providers send text, and some send nothing, which is up to who chose them.
	if c.EmailVerified != nil && c.EmailVerified != true && c.EmailVerified != "true" {
		return Identity{}, errors.New("oidc: the provider did not verify the email address")
	}
	local, _, _ := strings.Cut(email, "@")
	name := []rune(cmp.Or(text(c.Name), text(c.PreferredUsername), strings.TrimSpace(text(c.GivenName)+" "+text(c.FamilyName)), local))

	return Identity{Email: email, Name: string(name[:min(len(name), 255)]), Locale: strings.ToLower(text(c.Locale))}, nil
}

func (c *Client) config(p *provider) *oauth2.Config {
	endpoint := p.Endpoint()
	endpoint.AuthStyle = p.style

	return &oauth2.Config{
		ClientID: c.settings.ClientID, ClientSecret: c.settings.ClientSecret, Endpoint: endpoint,
		RedirectURL: c.settings.Callback, Scopes: c.settings.Scopes,
	}
}

// discover reads where everything is at the provider, and starts over with its keys, so
// that one it took away stops working.
func (c *Client) discover(ctx context.Context, now time.Time) (*provider, error) {
	c.mu.Lock()
	found := c.found
	c.mu.Unlock()
	if found != nil && now.Before(found.until) {
		return found, nil
	}

	var document struct {
		Issuer        string   `json:"issuer"`
		Authorization string   `json:"authorization_endpoint"`
		Token         string   `json:"token_endpoint"`
		Keys          string   `json:"jwks_uri"`
		TokenAuth     []string `json:"token_endpoint_auth_methods_supported"`
	}
	issuer := strings.TrimRight(c.settings.Issuer, "/")
	if err := c.read(ctx, issuer+"/.well-known/openid-configuration", &document); err != nil {
		return nil, err
	}
	// The slash at the end is easy to forget, and part of the name for some providers.
	if strings.TrimRight(document.Issuer, "/") != issuer {
		return nil, fmt.Errorf("oidc: the provider calls itself %.200q", document.Issuer)
	}
	for _, address := range []string{document.Authorization, document.Token, document.Keys} {
		// Without TLS the code and the secret go in the clear. That is only for a provider
		// in development, which has no TLS at all.
		to, err := url.Parse(address)
		if err != nil || to.Host == "" || to.Scheme != "https" && !(to.Scheme == "http" && strings.HasPrefix(issuer, "http://")) {
			return nil, fmt.Errorf("oidc: the provider has an address that cannot be used: %.200q", address)
		}
	}

	style := oauth2.AuthStyleInParams
	if len(document.TokenAuth) > 0 && !slices.Contains(document.TokenAuth, "client_secret_post") {
		style = oauth2.AuthStyleInHeader
	}
	config := openid.ProviderConfig{
		IssuerURL: document.Issuer, AuthURL: document.Authorization, TokenURL: document.Token, JWKSURL: document.Keys,
	}
	found = &provider{
		// The keys are read again long after this request is over.
		Provider: config.NewProvider(openid.ClientContext(context.WithoutCancel(ctx), c.http)),
		style:    style, until: now.Add(c.settings.DiscoveryAge),
	}
	c.mu.Lock()
	c.found = found
	c.mu.Unlock()

	return found, nil
}

func (c *Client) read(ctx context.Context, address string, into any) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Accept", "application/json")
	response, err := c.http.Do(request)
	if err != nil {
		return fmt.Errorf("oidc: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("oidc: %s answered %d", address, response.StatusCode)
	}
	if err := json.UnmarshalRead(response.Body, into); err != nil {
		return fmt.Errorf("oidc: %s: %w", address, err)
	}

	return nil
}
