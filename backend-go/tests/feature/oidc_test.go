package feature_test

import (
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json/v2"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.laravel.com/hash"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/models"
	"app/tenant"
	"app/tests"
)

const installation = "https://bi.example.test"

// issuer is an identity provider. What it answers can be changed before each sign-in.
type issuer struct {
	*httptest.Server
	key       *rsa.PrivateKey
	discovery map[string]any
	claims    map[string]any
	sign      func(claims map[string]any) string // instead of RS256 with key
	token     func(w http.ResponseWriter, r *http.Request)
	asked     url.Values // the last request for a token
	keysRead  atomic.Int64
}

func newKey(t testing.TB) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}

	return key
}

func newIssuer(t testing.TB) *issuer {
	t.Helper()
	provider := &issuer{key: newKey(t), claims: map[string]any{}}
	answer := func(w http.ResponseWriter, value any) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.MarshalWrite(w, value); err != nil {
			t.Error(err)
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) { answer(w, provider.discovery) })
	mux.HandleFunc("GET /keys", func(w http.ResponseWriter, _ *http.Request) {
		provider.keysRead.Add(1)
		answer(w, map[string]any{"keys": []any{map[string]any{
			"kty": "RSA", "use": "sig", "alg": "RS256", "kid": "one",
			"n": encoded(provider.key.N.Bytes()), "e": encoded(big.NewInt(int64(provider.key.E)).Bytes()),
		}}})
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		provider.asked = r.PostForm
		if provider.token != nil {
			provider.token(w, r)

			return
		}
		sign := provider.sign
		if sign == nil {
			sign = func(claims map[string]any) string { return signed(t, provider.key, "RS256", "one", claims) }
		}
		answer(w, map[string]any{"access_token": "unused", "token_type": "Bearer", "id_token": sign(provider.claims)})
	})
	provider.Server = httptest.NewServer(mux)
	t.Cleanup(provider.Close)
	provider.discovery = map[string]any{
		"issuer": provider.URL, "authorization_endpoint": provider.URL + "/authorize",
		"token_endpoint": provider.URL + "/token", "jwks_uri": provider.URL + "/keys",
	}

	return provider
}

func encoded(content []byte) string { return base64.RawURLEncoding.EncodeToString(content) }

func unsigned(t testing.TB, algorithm, key string, claims map[string]any) string {
	t.Helper()
	header, err := json.Marshal(map[string]any{"alg": algorithm, "typ": "JWT", "kid": key})
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}

	return encoded(header) + "." + encoded(payload)
}

func signed(t testing.TB, key *rsa.PrivateKey, algorithm, id string, claims map[string]any) string {
	t.Helper()
	content := unsigned(t, algorithm, id, claims)
	sum := sha256.Sum256([]byte(content))
	signature, err := rsa.SignPKCS1v15(nil, key, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatal(err)
	}

	return content + "." + encoded(signature)
}

func (i *issuer) variables() map[string]string {
	return map[string]string{
		"APP_URL": installation, "MD_STUDIO_URL": "https://studio.example.test",
		"MD_OIDC_ISSUER": i.URL, "MD_OIDC_CLIENT_ID": "this-client", "MD_OIDC_CLIENT_SECRET": "very secret",
	}
}

// browser is somebody at the sign-in page.
type browser struct {
	t testing.TB
	*laraveltest.Client
}

func visitor(t testing.TB, client *laraveltest.Client) browser {
	return browser{t, client.NewBrowser()}
}

func (b browser) visit(address string) *webtest.Response {
	b.t.Helper()
	request, err := http.NewRequest("GET", address, nil)
	if err != nil {
		b.t.Fatal(err)
	}

	return b.WithoutRedirects().Do(request)
}

// leave starts a sign-in, and returns what the provider is asked.
func (b browser) leave() url.Values {
	b.t.Helper()
	response := b.visit(installation + "/api/v1/auth/oidc/redirect")
	response.AssertStatus(http.StatusFound)
	to, err := url.Parse(response.Header.Get("Location"))
	if err != nil {
		b.t.Fatal(err)
	}

	return to.Query()
}

// back returns the token, or else the error, that the studio receives.
func (b browser) back(query string) (token, failure string) {
	b.t.Helper()
	response := b.visit(installation + "/api/v1/auth/oidc/callback?" + query)
	response.AssertStatus(http.StatusFound)
	location := response.Header.Get("Location")
	fragment, ok := strings.CutPrefix(location, "https://studio.example.test/sso/callback#")
	if !ok {
		b.t.Fatalf("the browser went to %s", location)
	}
	values, err := url.ParseQuery(fragment)
	if err != nil {
		b.t.Fatal(err)
	}

	return values.Get("token"), values.Get("error")
}

func (i *issuer) person(client *laraveltest.Client, asked url.Values, email string) map[string]any {
	now := client.Now()

	return map[string]any{
		"iss": i.URL, "aud": "this-client", "sub": "42", "nonce": asked.Get("nonce"),
		"iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
		"email": email, "email_verified": true, "name": "Ada Lovelace",
	}
}

// signIn goes through everything. change edits the claims before they are signed.
func (i *issuer) signIn(t testing.TB, client *laraveltest.Client, email string, change func(claims map[string]any)) (token, failure string) {
	t.Helper()
	ada := visitor(t, client)
	asked := ada.leave()
	i.claims = i.person(client, asked, email)
	if change != nil {
		change(i.claims)
	}

	return ada.back("code=abc&state=" + asked.Get("state"))
}

func accountsOf(t testing.TB, client *laraveltest.Client) int64 {
	t.Helper()
	count, err := model.Query[models.User]().Count(client.Context())
	if err != nil {
		t.Fatal(err)
	}

	return int64(count)
}

func TestSigningInAtTheProvider(t *testing.T) {
	t.Parallel()
	provider := newIssuer(t)
	client := tests.New(t, provider.variables())

	ada := visitor(t, client)
	asked := ada.leave()
	for name, want := range map[string]string{
		"response_type": "code", "client_id": "this-client", "scope": "openid email profile",
		"redirect_uri": installation + "/api/v1/auth/oidc/callback", "code_challenge_method": "S256",
	} {
		if asked.Get(name) != want {
			t.Errorf("%s is %q", name, asked.Get(name))
		}
	}
	provider.claims = provider.person(client, asked, "Ada@Example.test")
	provider.claims["locale"] = "pt-BR"
	token, failure := ada.back("code=abc&state=" + asked.Get("state"))
	if token == "" {
		t.Fatalf("not signed in: %s", failure)
	}
	verifier := sha256.Sum256([]byte(provider.asked.Get("code_verifier")))
	if encoded(verifier[:]) != asked.Get("code_challenge") || provider.asked.Get("client_secret") != "very secret" || provider.asked.Get("code") != "abc" {
		t.Errorf("asked for the token with %v", provider.asked)
	}

	me := client.WithToken(token).GetJSON("/api/v1/auth/me").AssertOK().Body
	for _, want := range []string{`"email":"ada@example.test"`, `"locale":"pt-BR"`, `"Espaço de Ada Lovelace"`, `"owner"`} {
		if !strings.Contains(me, want) {
			t.Errorf("no %s in %s", want, me)
		}
	}
	if token, _ := ada.back("code=abc&state=" + asked.Get("state")); token != "" {
		t.Error("the handshake was kept")
	}

	// The second time it is the same account.
	if token, failure := provider.signIn(t, client, "ada@example.test", nil); token == "" {
		t.Fatal(failure)
	}
	if count := accountsOf(t, client); count != 1 {
		t.Errorf("%d accounts", count)
	}
}

func TestAnInvitedPersonJoinsWhoInvitedThem(t *testing.T) {
	t.Parallel()
	provider := newIssuer(t)
	client := tests.New(t, provider.variables())
	owner := tests.Join(t, client, "owner@acme.test", models.Owner, nil)
	client.WithToken(owner.Token).PostJSON("/api/v1/organizations/current/invitations", map[string]any{"email": "Ada@example.test", "role": "editor"}).AssertStatus(http.StatusCreated)

	token, failure := provider.signIn(t, client, "ada@example.test", nil)
	if token == "" {
		t.Fatal(failure)
	}
	me := client.WithToken(token).GetJSON("/api/v1/auth/me").AssertOK().Body
	if !strings.Contains(me, `"`+owner.Organization.Name+`"`) || !strings.Contains(me, `"editor"`) || strings.Contains(me, "workspace") {
		t.Errorf("signed in as %s", me)
	}
}

func TestAnswersThatDoNotSignIn(t *testing.T) {
	t.Parallel()
	provider := newIssuer(t)
	client := tests.New(t, provider.variables())
	other := newKey(t)
	public, err := x509.MarshalPKIXPublicKey(&provider.key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	now := client.Now()

	claims := map[string]func(claims map[string]any){
		"another provider":            func(c map[string]any) { c["iss"] = "https://evil.example.test" },
		"no provider":                 func(c map[string]any) { delete(c, "iss") },
		"another client":              func(c map[string]any) { c["aud"] = "other-client" },
		"no client":                   func(c map[string]any) { delete(c, "aud") },
		"issued to another client":    func(c map[string]any) { c["azp"] = "other-client" },
		"two clients, none named":     func(c map[string]any) { c["aud"] = []string{"this-client", "other-client"} },
		"expired":                     func(c map[string]any) { c["exp"] = now.Add(-2 * time.Minute).Unix() },
		"without an end":              func(c map[string]any) { delete(c, "exp") },
		"not valid yet":               func(c map[string]any) { c["nbf"] = now.Add(time.Hour).Unix() },
		"of another sign-in":          func(c map[string]any) { c["nonce"] = "another" },
		"without a nonce":             func(c map[string]any) { delete(c, "nonce") },
		"no address":                  func(c map[string]any) { delete(c, "email") },
		"address that is not one":     func(c map[string]any) { c["email"] = "nobody" },
		"address in a list":           func(c map[string]any) { c["email"] = []string{"ada@example.test"} },
		"address not verified":        func(c map[string]any) { c["email_verified"] = false },
		"address not verified (text)": func(c map[string]any) { c["email_verified"] = "false" },
	}
	for name, change := range claims {
		if token, failure := provider.signIn(t, client, "ada@example.test", change); token != "" || failure != "sso.failed" {
			t.Errorf("%s: token %q, error %q", name, token, failure)
		}
	}

	signatures := map[string]func(claims map[string]any) string{
		"another key":          func(c map[string]any) string { return signed(t, other, "RS256", "one", c) },
		"another key, unknown": func(c map[string]any) string { return signed(t, other, "RS256", "two", c) },
		"no signature":         func(c map[string]any) string { return unsigned(t, "none", "one", c) + "." },
		"no signature, RS256":  func(c map[string]any) string { return unsigned(t, "RS256", "one", c) + "." },
		"another algorithm":    func(c map[string]any) string { return signed(t, provider.key, "RS384", "one", c) },
		"not a token":          func(map[string]any) string { return "abc" },
		"nothing":              func(map[string]any) string { return "" },
		"the claims were edited": func(c map[string]any) string {
			parts := strings.Split(signed(t, provider.key, "RS256", "one", c), ".")
			c["email"] = "boss@example.test"
			edited := strings.Split(unsigned(t, "RS256", "one", c), ".")

			return parts[0] + "." + edited[1] + "." + parts[2]
		},
		"the public key as a password": func(c map[string]any) string {
			content := unsigned(t, "HS256", "one", c)
			mac := hmac.New(sha256.New, public)
			mac.Write([]byte(content))

			return content + "." + encoded(mac.Sum(nil))
		},
	}
	for name, sign := range signatures {
		provider.sign = sign
		if token, failure := provider.signIn(t, client, "ada@example.test", nil); token != "" || failure != "sso.failed" {
			t.Errorf("%s: token %q, error %q", name, token, failure)
		}
	}
	provider.sign = nil

	for name, answer := range map[string]func(w http.ResponseWriter, r *http.Request){
		"refused code": func(w http.ResponseWriter, _ *http.Request) { http.Error(w, `{"error":"invalid_grant"}`, 400) },
		"redirect": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, provider.URL+"/elsewhere", http.StatusTemporaryRedirect)
		},
		"too long": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"access_token":"a","id_token":"` + strings.Repeat("a", 2<<20) + `"}`))
		},
	} {
		provider.token = answer
		if token, failure := provider.signIn(t, client, "ada@example.test", nil); token != "" || failure != "sso.failed" {
			t.Errorf("%s: token %q, error %q", name, token, failure)
		}
	}
	if count := accountsOf(t, client); count != 0 {
		t.Errorf("%d accounts were created", count)
	}
	provider.token = nil
	if token, _ := provider.signIn(t, client, "ada@example.test", nil); token == "" {
		t.Error("nothing signs in any more")
	}
}

func TestOnlyTheBrowserThatLeftComesBack(t *testing.T) {
	t.Parallel()
	provider := newIssuer(t)
	client := tests.New(t, provider.variables())
	refused := func(name string, b browser, query string) {
		t.Helper()
		if token, failure := b.back(query); token != "" || failure != "sso.failed" {
			t.Errorf("%s: token %q, error %q", name, token, failure)
		}
	}
	started := func() (browser, url.Values) {
		b := visitor(t, client)
		asked := b.leave()
		provider.claims = provider.person(client, asked, "ada@example.test")

		return b, asked
	}

	mine, asked := started()
	finish := "code=abc&state=" + asked.Get("state")
	refused("somebody else, with the link", visitor(t, client), finish)
	victim, _ := started()
	refused("somebody else, who also left", victim, finish)

	provider.claims = provider.person(client, asked, "ada@example.test")
	if token, failure := mine.back(finish); token == "" {
		t.Fatal(failure)
	}
	refused("twice", mine, finish)

	for name, query := range map[string]string{
		"no state": "code=abc", "empty state": "code=abc&state=", "another state": "code=abc&state=other",
		"the person refused": "error=access_denied&state=",
	} {
		b, _ := started()
		refused(name, b, query)
	}
	forged := visitor(t, client).WithCookie("md_oidc", `{"state":"a","nonce":"b","until":"2999-01-01T00:00:00Z"}`)
	refused("a cookie that we did not write", browser{t, forged}, "code=abc&state=a")

	late, asked := started()
	client.Travel(11 * time.Minute)
	refused("too late", late, "code=abc&state="+asked.Get("state"))
}

func TestTheAddressToReturnToIsNotInTheRequest(t *testing.T) {
	t.Parallel()
	provider := newIssuer(t)
	client := tests.New(t, provider.variables())

	ada := visitor(t, client)
	response := ada.visit(installation + "/api/v1/auth/oidc/redirect?redirect_uri=https://evil.example.test&next=//evil.example.test")
	if to := response.Header.Get("Location"); !strings.HasPrefix(to, provider.URL+"/authorize?") || strings.Contains(to, "evil") {
		t.Errorf("sent to %s", to)
	}
	cookie := response.Header.Get("Set-Cookie")
	for _, want := range []string{"HttpOnly", "Secure", "SameSite=Lax", "Path=/api/v1/auth/oidc/callback"} {
		if !strings.Contains(cookie, want) {
			t.Errorf("no %s in the cookie: %s", want, cookie)
		}
	}
	ada.back("error=x&redirect_uri=https://evil.example.test")

	if to := ada.visit("https://evil.example.test/api/v1/auth/oidc/redirect").Header.Get("Location"); to != installation+"/api/v1/auth/oidc/redirect?here=1" {
		t.Errorf("another host was sent to %s", to)
	}
}

func TestWhoTheProviderVouchesForOwnsTheAccount(t *testing.T) {
	t.Parallel()
	provider := newIssuer(t)
	client := tests.New(t, provider.variables())
	works := func(token string) bool {
		return client.WithToken(token).GetJSON("/api/v1/auth/me").Status == http.StatusOK
	}
	password := func(email string) int {
		return client.PostJSON("/api/v1/auth/login", map[string]any{"email": email, "password": tests.Password}).Status
	}

	// Somebody signed up with the address of Ada, and waits.
	waiting := tests.Join(t, client, "Ada@example.test", models.Owner, nil)
	if password("Ada@example.test") != http.StatusOK {
		t.Fatal("the password does not work to begin with")
	}
	token, failure := provider.signIn(t, client, "ada@example.test", nil)
	if token == "" {
		t.Fatal(failure)
	}
	if works(waiting.Token) || password("Ada@example.test") == http.StatusOK {
		t.Error("whoever made the account still gets in")
	}

	// From then on the account is hers, with the password she may choose.
	ctx := client.Context()
	ada, err := model.Find[models.User](ctx, waiting.User.ID)
	if err != nil {
		t.Fatal(err)
	}
	if ada.Password, err = hash.Make(ctx, tests.Password); err != nil {
		t.Fatal(err)
	}
	if err := model.Save(ctx, &ada); err != nil {
		t.Fatal(err)
	}
	if again, _ := provider.signIn(t, client, "ada@example.test", nil); again == "" || !works(token) || password("Ada@example.test") != http.StatusOK {
		t.Error("signing in again ended the other sessions or the password")
	}
	if ada.Name != "Ada@example.test" {
		t.Errorf("renamed to %s", ada.Name)
	}
}

func TestAccountsThatTheProviderDoesNotOpen(t *testing.T) {
	t.Parallel()
	provider := newIssuer(t)
	client := tests.New(t, provider.variables())
	ctx := client.Context()
	now := client.Now()

	gone := tests.Join(t, client, "gone@example.test", models.Viewer, nil)
	gone.User.DeactivatedAt = &now
	demo := tests.Join(t, client, "demo@example.test", models.Viewer, nil)
	later := now.Add(time.Hour)
	demo.User.DemoExpiresAt = &later
	for _, user := range []*models.User{&gone.User, &demo.User} {
		if err := model.Save(ctx, user); err != nil {
			t.Fatal(err)
		}
	}
	tests.Join(t, client, "twin@example.test", models.Viewer, nil)
	tests.Join(t, client, "Twin@example.test", models.Viewer, nil)

	for _, email := range []string{"gone@example.test", "demo@example.test", "twin@example.test"} {
		if token, failure := provider.signIn(t, client, email, nil); token != "" || failure != "sso.failed" {
			t.Errorf("%s: token %q, error %q", email, token, failure)
		}
	}

	// Whoever lost the access to an organization signs in, and does not see it.
	left := tests.Join(t, client, "left@example.test", models.Editor, nil)
	if _, err := tenant.Unscoped[models.Membership]("prepares the test").WhereEq("user_id", left.User.ID).
		Update(ctx, map[string]any{"deactivated_at": now}); err != nil {
		t.Fatal(err)
	}
	token, failure := provider.signIn(t, client, "left@example.test", nil)
	if token == "" {
		t.Fatal(failure)
	}
	if status := client.WithToken(token).GetJSON("/api/v1/members").Status; status < 400 {
		t.Errorf("the members of the organization answered %d", status)
	}
}

func TestAProviderThatCannotBeUsed(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(p *issuer, variables map[string]string){
		"calls itself something else": func(p *issuer, _ map[string]string) { p.discovery["issuer"] = "https://evil.example.test" },
		"has no address for tokens":   func(p *issuer, _ map[string]string) { delete(p.discovery, "token_endpoint") },
		"has a script as an address": func(p *issuer, _ map[string]string) {
			p.discovery["authorization_endpoint"] = "javascript:alert(1)"
		},
		"where the cloud keeps its passwords": func(_ *issuer, v map[string]string) { v["MD_OIDC_ISSUER"] = "http://169.254.169.254" },
		"does not answer":                     func(p *issuer, _ map[string]string) { p.Close() },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			provider := newIssuer(t)
			variables := provider.variables()
			variables["MD_OIDC_HTTP_TIMEOUT"] = "2"
			change(provider, variables)
			ada := visitor(t, tests.New(t, variables))
			response := ada.visit(installation + "/api/v1/auth/oidc/redirect")
			if to := response.Header.Get("Location"); to != "https://studio.example.test/sso/callback#error=sso.failed" {
				t.Errorf("sent to %q", to)
			}
		})
	}
}

func TestKeysOfTheProviderAreRenewed(t *testing.T) {
	t.Parallel()
	provider := newIssuer(t)
	client := tests.New(t, provider.variables())
	for range 3 {
		if token, failure := provider.signIn(t, client, "ada@example.test", nil); token == "" {
			t.Fatal(failure)
		}
	}
	if read := provider.keysRead.Load(); read != 1 {
		t.Errorf("the keys were read %d times", read)
	}

	old := provider.key
	provider.key = newKey(t)
	client.Travel(61 * time.Minute)
	if token, failure := provider.signIn(t, client, "ada@example.test", nil); token == "" {
		t.Errorf("the new key is not accepted: %s", failure)
	}
	provider.sign = func(claims map[string]any) string { return signed(t, old, "RS256", "one", claims) }
	if token, _ := provider.signIn(t, client, "ada@example.test", nil); token != "" {
		t.Error("the old key still signs")
	}
}

func TestWithoutAProvider(t *testing.T) {
	t.Parallel()
	client := tests.New(t, map[string]string{"MD_STUDIO_URL": "https://studio.example.test", "MD_OIDC_ISSUER": "https://idp.example.test"})
	client.GetJSON("/api/v1/auth/oidc/redirect").AssertStatus(http.StatusNotFound)
	if _, failure := visitor(t, client).back("code=a&state=b"); failure != "sso.disabled" {
		t.Errorf("error %q", failure)
	}
}
