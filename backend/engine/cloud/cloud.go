// Package cloud enters a database as the machine that the product runs on. The cloud vouches for
// it with tokens that last minutes, so there is no password to store, to leak or to change.
package cloud

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// The clouds that vouch for their machines.
const (
	AWS    = "aws"
	Google = "google"
	Azure  = "azure"
)

// enters says which databases of each cloud take a token.
var enters = map[string][]string{
	AWS: {"pgsql", "mysql"}, Google: {"pgsql", "mysql", "bigquery"}, Azure: {"pgsql", "mysql", "sqlsrv"},
}

// Database is what a token is for.
type Database struct {
	Engine string // with the names of package transport
	Host   string
	Port   int // zero for the usual one
	User   string
}

// Identity gets the tokens. Where the machine is comes from the variables that each cloud sets in
// it, with the names that their own tools use.
type Identity struct {
	env    func(string) string
	client *http.Client
	now    func() time.Time

	mu   sync.Mutex
	kept map[string]kept
	keys keys // of AWS
}

type kept struct {
	token string
	until time.Time
}

func New(env func(string) string) *Identity {
	return &Identity{env: env, now: time.Now, kept: map[string]kept{}, client: &http.Client{
		Timeout: 10 * time.Second,
		// Neither goes to where somebody else says: a proxy would see the tokens.
		Transport:     &http.Transport{Proxy: nil, TLSHandshakeTimeout: 5 * time.Second, IdleConnTimeout: time.Minute},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Enters tells whether a cloud gives tokens for an engine.
func Enters(cloud, engine string) bool { return slices.Contains(enters[cloud], engine) }

// Token goes in the place of the password, and lasts for as long as it says.
func (i *Identity) Token(ctx context.Context, cloud string, database Database) (string, time.Duration, error) {
	switch {
	case !Enters(cloud, database.Engine):
		return "", 0, fmt.Errorf("the identity of %q does not enter %s", cloud, database.Engine)
	case cloud == AWS:
		return i.signed(ctx, database)
	case cloud == Google:
		scope := "https://www.googleapis.com/auth/sqlservice.login"
		if database.Engine == "bigquery" {
			scope = "https://www.googleapis.com/auth/bigquery"
		}

		return i.keep(ctx, scope, i.google)
	}
	resource := "https://ossrdbms-aad.database.windows.net"
	if database.Engine == "sqlsrv" {
		resource = "https://database.windows.net"
	}

	return i.keep(ctx, resource, i.azure)
}

// margin is before the end of what a token says, for the clocks and for the way to the database.
const margin = 2 * time.Minute

func (i *Identity) keep(ctx context.Context, what string, get func(context.Context, string) (string, time.Duration, error)) (string, time.Duration, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if one := i.kept[what]; one.token != "" && i.now().Before(one.until) {
		return one.token, one.until.Sub(i.now()), nil
	}
	token, lasts, err := get(ctx, what)
	if err != nil {
		return "", 0, err
	}
	if token == "" || lasts <= 0 {
		return "", 0, errors.New("the cloud gave no token to this machine")
	}
	lasts = max(lasts-margin, lasts/2)
	i.kept[what] = kept{token, i.now().Add(lasts)}

	return token, lasts, nil
}

// ask sends a request to the cloud. What it answers may have a secret, so no error repeats it.
func (i *Identity) ask(ctx context.Context, method, address string, headers map[string]string, form url.Values) ([]byte, error) {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	request, err := http.NewRequestWithContext(ctx, method, address, body)
	if err != nil {
		return nil, errors.New("the address of the identity of this machine is not valid")
	}
	if form != nil {
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	response, err := i.client.Do(request)
	if err != nil {
		if wrapped := (*url.Error)(nil); errors.As(err, &wrapped) {
			err = wrapped.Err // the address may have what is asked for
		}

		return nil, fmt.Errorf("this machine has no identity in the cloud, or it does not answer: %w", err)
	}
	defer response.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the cloud does not vouch for this machine (HTTP %d)", response.StatusCode)
	}

	return answer, nil
}

// seconds is a number that some answers have in quotes.
type seconds int64

func (s *seconds) UnmarshalJSON(text []byte) error {
	_, err := fmt.Sscan(strings.Trim(string(text), `"`), (*int64)(s))

	return err
}

// oauth is the answer of Google and of Azure.
type oauth struct {
	Token string  `json:"access_token"`
	Lasts seconds `json:"expires_in"`
}

func (i *Identity) oauth(ctx context.Context, method, address string, headers map[string]string, form url.Values) (string, time.Duration, error) {
	answer, err := i.ask(ctx, method, address, headers, form)
	if err != nil {
		return "", 0, err
	}
	var found oauth
	if err := unmarshal(answer, &found); err != nil {
		return "", 0, err
	}

	return found.Token, time.Duration(found.Lasts) * time.Second, nil
}

func unmarshal(answer []byte, into any) error {
	if json.Unmarshal(answer, into) != nil {
		return errors.New("the answer about the identity of this machine cannot be read")
	}

	return nil
}

func (i *Identity) or(name, fallback string) string { return cmp.Or(i.env(name), fallback) }
