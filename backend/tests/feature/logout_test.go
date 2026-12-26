package feature_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"app/tests"
	"app/tests/idp"
)

// enters signs somebody in with one of the sessions of the provider.
func (f federation) enters(email, session string) string {
	f.t.Helper()
	b := visitor(f.t, f.client)
	request, state := f.leave(b)
	answer := f.answer(request, email)
	answer.Session = session
	token, failure := f.deliver(b, f.provider.Send(f.t, answer), state)
	if token == "" {
		f.t.Fatal(failure)
	}

	return token
}

func (f federation) works(token string) bool {
	return f.client.WithToken(token).GetJSON("/api/v1/auth/me").Status == http.StatusOK
}

func TestLeavingTheProviderEndsTheSessionsHere(t *testing.T) {
	t.Parallel()
	client := tests.New(t, samlVariables)
	acme := federate(t, client, "acme", map[string]any{"idpSloUrl": "https://idp.acme.test/leave"})
	client.WithToken(acme.admin.Token).PostJSON("/api/v1/sso/connection/keypair", nil).AssertOK()
	globex := federate(t, client, "globex", map[string]any{"idpSloUrl": "https://idp.globex.test/leave"})
	const home = "https://studio.example.test/login"
	here := installation + acme.address("logout")
	first, second, eva := acme.enters("ada@acme.test", "one"), acme.enters("ada@acme.test", "two"), acme.enters("eva@acme.test", "one")
	goes := func(query string) string {
		t.Helper()

		return visitor(t, client).visit(here + "?" + query).AssertStatus(http.StatusFound).Header.Get("Location")
	}

	// Nobody but the provider of the connection ends anything.
	content := acme.provider.Logout(here, "ada@acme.test", client.Now())
	for name, query := range map[string]string{
		"another provider": globex.provider.Query(t, "SAMLRequest", content, ""),
		"nobody":           "SAMLRequest=" + url.QueryEscape(idp.Encode(content)),
		"nothing":          "",
	} {
		if to := goes(query); to != home {
			t.Errorf("%s went to %s", name, to)
		}
	}
	if !acme.works(first) || !acme.works(second) {
		t.Fatal("a request that is not of the provider ended a session")
	}

	// One session, and the answer goes back to where the provider said, whatever the request says.
	asked := acme.provider.Query(t, "SAMLRequest", acme.provider.Logout(here, "ada@acme.test", client.Now(), "one"), "https://evil.example.test")
	said, query := idp.Read(t, goes(asked), "SAMLResponse")
	if said.SelectAttrValue("Destination", "") != "https://idp.acme.test/leave" || query.Get("RelayState") != "https://evil.example.test" || query.Get("Signature") == "" {
		t.Errorf("answered %s", idp.Write(t, said))
	}
	if acme.works(first) || !acme.works(second) || !acme.works(eva) || !acme.works(acme.admin.Token) {
		t.Error("it did not end the one session that it named")
	}

	// The same request again does not end one that began later.
	third := acme.enters("ada@acme.test", "one")
	goes(asked)
	if !acme.works(third) {
		t.Error("a request worked twice")
	}

	// All of them, by a form from the site of the provider.
	form := url.Values{"SAMLRequest": {idp.Encode(acme.provider.Sign(t, acme.provider.Logout(here, "ada@acme.test", client.Now())))}}
	request, err := http.NewRequest("POST", here, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Origin", "https://idp.acme.test")
	visitor(t, client).WithoutRedirects().Do(request).AssertStatus(http.StatusFound)
	if acme.works(second) || acme.works(third) || !acme.works(eva) {
		t.Error("the sessions of Ada are not the ones that ended")
	}
}

func TestLeavingHereEndsTheSessionOfTheProvider(t *testing.T) {
	t.Parallel()
	client := tests.New(t, samlVariables)
	acme := federate(t, client, "acme", map[string]any{"idpSloUrl": "https://idp.acme.test/leave"})
	leave := func(token string) string {
		t.Helper()
		response := client.WithToken(token).PostJSON("/api/v1/auth/logout", nil)
		if acme.works(token) {
			t.Error("the session goes on")
		}
		if response.Status == http.StatusNoContent {
			return ""
		}

		return field(t, response.AssertOK(), "data", "providerUrl")
	}

	// Without a key to sign with, only the session here ends.
	if to := leave(acme.enters("ada@acme.test", "one")); to != "" {
		t.Errorf("went to %s", to)
	}
	admin := client.WithToken(acme.admin.Token)
	admin.PostJSON("/api/v1/sso/connection/keypair", nil).AssertOK()
	to := leave(acme.enters("ada@acme.test", "one"))
	asked, query := idp.Read(t, to, "SAMLRequest")
	if !strings.HasPrefix(to, "https://idp.acme.test/leave?") || asked.FindElement("NameID").Text() != "ada@acme.test" || asked.FindElement("SessionIndex").Text() != "one" || query.Get("Signature") == "" {
		t.Errorf("asked %s at %s", idp.Write(t, asked), to)
	}
	// What the provider answers only brings the person back.
	back := visitor(t, client).visit(installation + acme.address("logout") + "?" + acme.provider.Query(t, "SAMLResponse", "<a/>", "")).AssertStatus(http.StatusFound)
	if to := back.Header.Get("Location"); to != "https://studio.example.test/login" {
		t.Errorf("came back to %s", to)
	}

	// With a password, or with the connection off, there is nobody else to tell.
	waits := acme.enters("ada@acme.test", "two")
	client.Travel(time.Minute)
	admin.PutJSON("/api/v1/sso/connection", map[string]any{"enabled": false}).AssertOK()
	if to := leave(waits); to != "" {
		t.Errorf("went to %s of a connection that is off", to)
	}
	if to := leave(acme.admin.Token); to != "" {
		t.Errorf("who has a password went to %s", to)
	}
}
