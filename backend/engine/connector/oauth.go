package connector

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// OAuth is how to ask a person to let an app read their account. The app is one that each
// installation or organization registers: there is no secret in the source.
type OAuth struct {
	// App is what the app is registered as. Connectors of the same company have one in common.
	App       string
	Authorize string
	Token     string
	Revoke    string
	Scopes    []string
	// Separator is what goes between the scopes, when it is not a space.
	Separator string
	PKCE      bool
	Params    map[string]string
	// Basic sends the client in the header, and not in the form.
	Basic bool
	// JSON sends the exchange as an object, and not as a form.
	JSON bool
	// Keep are the values of the answer that every request needs later, by the name of the field
	// of the connection that has them.
	Keep map[string]string
	// AppFields are asked besides the client, such as a developer token.
	AppFields []Field
	// Granular is for a page where the person can say no to a part. The answer has the scopes
	// that they allowed.
	Granular bool
	// Lasts is how long a way to renew lasts, when the service does not say. Zero is for ever.
	Lasts time.Duration
	// Longer trades a token that ends soon for one that lasts, in the services that have no
	// other way to renew.
	Longer func(ctx context.Context, s *Session, app *App, token string, now time.Time) (*Tokens, error)
	// Again renews what Longer gave, when the service does it in another way.
	Again func(ctx context.Context, s *Session, app *App, token string, now time.Time) (*Tokens, error)
	// Trade takes the place of the exchange of the standard.
	Trade func(ctx context.Context, s *Session, app *App, code string, now time.Time) (*Tokens, error)
	// ClientName is what the service calls the client in a request, when it is not client_id.
	ClientName string
	// Public is for a service whose apps have no secret: the exchange is proved by PKCE alone.
	Public bool
	// WritesToo is for a service that has no permission only to read. The person is told so before
	// the login, and a test asks for the list of the Auth.
	WritesToo bool
}

func (o *OAuth) clientName() string { return cmp.Or(o.ClientName, "client_id") }

// App is what somebody registered at the service.
type App struct {
	ClientID, ClientSecret string
	Fields                 map[string]string
}

// Prove shows that whoever sends a token also has the secret of the app.
func (a *App) Prove(token string) string {
	sum := hmac.New(sha256.New, []byte(a.ClientSecret))
	sum.Write([]byte(token))

	return hex.EncodeToString(sum.Sum(nil))
}

// Tokens are what a service gives. Without Refresh, the access is all that there is.
type Tokens struct {
	Access  string
	Refresh string
	// Until and RefreshUntil are zero when they do not end, or nobody says when.
	Until, RefreshUntil time.Time
	Scopes              []string
	Kept                map[string]string
}

// Start is where to send the browser.
func (o *OAuth) Start(s *Session, app *App, callback, state, verifier string) string {
	separator := o.Separator
	if separator == "" {
		separator = " "
	}
	query := url.Values{
		"response_type": {"code"}, o.clientName(): {app.ClientID}, "redirect_uri": {callback}, "state": {state},
	}
	if len(o.Scopes) > 0 {
		query.Set("scope", strings.Join(o.Scopes, separator))
	}
	for name, value := range o.Params {
		query.Set(name, value)
	}
	if o.PKCE {
		sum := sha256.Sum256([]byte(verifier))
		query.Set("code_challenge", base64.RawURLEncoding.EncodeToString(sum[:]))
		query.Set("code_challenge_method", "S256")
	}

	return strings.ReplaceAll(o.at(s, o.Authorize), "{client_id}", url.PathEscape(app.ClientID)) + "?" + query.Encode()
}

// at puts what the person typed in an address, for the services with one for each customer.
func (o *OAuth) at(s *Session, address string) string {
	if to := s.Base(address); to != address {
		return to
	}
	for name, value := range s.Fields {
		address = strings.ReplaceAll(address, "{"+name+"}", url.PathEscape(value))
	}

	return address
}

// Finish trades the code that the browser came back with.
func (o *OAuth) Finish(ctx context.Context, s *Session, app *App, callback, code, verifier string, now time.Time) (*Tokens, error) {
	if o.Trade != nil {
		return o.Trade(ctx, s, app, code, now)
	}
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {callback}}
	if o.PKCE {
		form.Set("code_verifier", verifier)
	}
	tokens, err := o.trade(ctx, s, app, form, now)
	if err == nil && o.Granular && slices.ContainsFunc(o.Scopes, func(scope string) bool {
		return strings.HasPrefix(scope, "https://") && !slices.Contains(tokens.Scopes, scope)
	}) {
		return nil, fail(Forbidden, "scope")
	}
	if err != nil || o.Longer == nil {
		return tokens, err
	}

	return o.Longer(ctx, s, app, tokens.Access, now)
}

// Renew gets another access. The way to renew may change with it, and then the one from
// before does not work any more.
func (o *OAuth) Renew(ctx context.Context, s *Session, app *App, had *Tokens, now time.Time) (*Tokens, error) {
	if had.Refresh == "" {
		if o.Again != nil {
			return o.Again(ctx, s, app, had.Access, now)
		}
		if o.Longer != nil {
			return o.Longer(ctx, s, app, had.Access, now)
		}

		return nil, fail(Unauthorized, "no_refresh")
	}
	tokens, err := o.trade(ctx, s, app, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {had.Refresh}}, now)
	if err != nil {
		return nil, err
	}
	if tokens.Refresh == "" {
		tokens.Refresh, tokens.RefreshUntil = had.Refresh, had.RefreshUntil
	}

	return tokens, nil
}

func (o *OAuth) trade(ctx context.Context, s *Session, app *App, form url.Values, now time.Time) (*Tokens, error) {
	call := &Call{URL: o.at(s, o.Token), Form: maps.Clone(form)}
	if o.Basic {
		call.Sign = func(r *http.Request) {
			r.SetBasicAuth(url.QueryEscape(app.ClientID), url.QueryEscape(app.ClientSecret))
		}
	} else {
		call.Form.Set(o.clientName(), app.ClientID)
		if !o.Public {
			call.Form.Set("client_secret", app.ClientSecret)
		}
	}
	if o.JSON {
		body := map[string]any{}
		for name := range call.Form {
			body[name] = call.Form.Get(name)
		}
		call.Form, call.JSON = nil, body
	}
	// The one for the data has nothing to do here.
	plainly := *s
	plainly.Renew, plainly.Wait = nil, nil
	answer, err := plainly.Ask(ctx, call)
	if Is(err, Rejected, Unauthorized, Forbidden) {
		failure := err.(*Failure)
		// invalid_client is about the app, and not about the person.
		if failure.Reason == "invalid_client" || failure.Reason == "unauthorized_client" {
			return nil, fail(Rejected, failure.Reason)
		}

		return nil, fail(Unauthorized, failure.Reason)
	}
	if err != nil {
		return nil, err
	}

	tokens, err := TokensFrom(answer, o.Lasts, now)
	if err != nil {
		return nil, err
	}
	for path, name := range o.Keep {
		if tokens.Kept == nil {
			tokens.Kept = map[string]string{}
		}
		if tokens.Kept[name] = plain(At(answer, path)); tokens.Kept[name] == "" {
			return nil, fail(Unexpected, path)
		}
	}

	return tokens, nil
}

// TokensFrom reads the answer that the standard describes.
func TokensFrom(answer any, lasts time.Duration, now time.Time) (*Tokens, error) {
	tokens := &Tokens{Access: plain(At(answer, "access_token")), Refresh: plain(At(answer, "refresh_token"))}
	expires := "expires_in"
	if tokens.Access == "" {
		tokens.Access, expires = plain(At(answer, "accessToken")), "expiresIn"
	}
	if tokens.Access == "" {
		return nil, fail(Unexpected, "access_token")
	}
	until := func(name string) time.Time {
		seconds, err := strconv.ParseFloat(plain(At(answer, name)), 64)
		if err != nil || seconds <= 0 || seconds > 1e10 {
			return time.Time{}
		}

		return now.Add(time.Duration(seconds) * time.Second)
	}
	tokens.Until, tokens.RefreshUntil = until(expires), until("refresh_token_expires_in")
	if tokens.RefreshUntil.IsZero() {
		tokens.RefreshUntil = until("refresh_expires_in")
	}
	if tokens.RefreshUntil.IsZero() && lasts > 0 && tokens.Refresh != "" {
		tokens.RefreshUntil = now.Add(lasts)
	}
	tokens.Scopes = strings.FieldsFunc(plain(At(answer, "scope")), func(r rune) bool { return r == ' ' || r == ',' })

	return tokens, nil
}

// Withdraw tells the service that nobody needs the access any more. A service without a way
// to say it keeps it until the person takes it away there.
func (o *OAuth) Withdraw(ctx context.Context, s *Session, clientID string, tokens *Tokens) error {
	if o.Revoke == "" {
		return nil
	}
	token := tokens.Refresh
	if token == "" {
		token = tokens.Access
	}
	form := url.Values{"token": {token}}
	if o.Public {
		form.Set(o.clientName(), clientID)
	}
	plainly := *s
	plainly.Renew = nil
	_, err := plainly.Do(ctx, &Call{URL: s.Base(o.Revoke), Form: form})

	return err
}
