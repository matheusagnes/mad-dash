package saml_test

import (
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"app/saml"
	"app/tests/idp"
)

const leaving = "https://bi.example.test/logout"

func TestWhoLeftAtTheProvider(t *testing.T) {
	provider, trust, _ := setup(t)
	trust.Logout = leaving
	content := provider.Logout(leaving, "ada@acme.test", now, "one", "two")
	query := func(content string) string { return provider.Query(t, "SAMLRequest", content, "a state/1") }

	byQuery, err := trust.ReadLogoutQuery(query(content), now)
	if err != nil {
		t.Fatal(err)
	}
	byForm, err := trust.ReadLogoutForm(idp.Encode(provider.Sign(t, content)), "a state/1", now)
	if err != nil {
		t.Fatal(err)
	}
	for _, asked := range []*saml.Logout{byQuery, byForm} {
		if asked.NameID != "ada@acme.test" || !slices.Equal(asked.Sessions, []string{"one", "two"}) || asked.RelayState != "a state/1" || asked.ID == "" {
			t.Errorf("read %+v", asked)
		}
	}

	stranger := idp.New(t, provider.EntityID, now.AddDate(-1, 0, 0))
	good := query(content)
	signature := good[strings.Index(good, "&Signature="):]
	other := query(strings.Replace(content, "ada@", "eva@", 1))
	for name, bad := range map[string]string{
		"not signed":             strings.TrimSuffix(good, signature),
		"an empty signature":     strings.TrimSuffix(good, signature) + "&Signature=",
		"signed by a stranger":   stranger.Query(t, "SAMLRequest", content, ""),
		"another state":          strings.Replace(good, "a+state", "b+state", 1),
		"another person":         other[:strings.Index(other, "&Signature=")] + signature,
		"SHA-1":                  strings.Replace(good, "rsa-sha256", "rsa-sha1", 1),
		"twice":                  good + "&SAMLRequest=" + url.QueryEscape("AAAA"),
		"for another service":    query(strings.Replace(content, leaving, "https://other.example.test/logout", 1)),
		"of another provider":    query(strings.Replace(content, provider.EntityID, "https://evil.example.test", 1)),
		"an answer":              query(strings.ReplaceAll(content, "LogoutRequest", "LogoutResponse")),
		"a session without name": query(strings.Replace(content, "one", "", 1)),
		"a person with comment":  query(strings.Replace(content, "ada@acme.test", "ada@acme.test<!---->.evil", 1)),
		"with a DTD":             query("<!DOCTYPE a>" + content),
		"old":                    query(provider.Logout(leaving, "ada@acme.test", now.Add(-12*time.Minute))),
		"of tomorrow":            query(provider.Logout(leaving, "ada@acme.test", now.Add(24*time.Hour))),
		"over":                   query(strings.Replace(content, " Version=", ` NotOnOrAfter="2026-03-02T11:00:00Z" Version=`, 1)),
	} {
		if asked, err := trust.ReadLogoutQuery(bad, now); err == nil {
			t.Errorf("%s: read %+v", name, asked)
		}
	}
	for name, bad := range map[string]string{
		"not signed": content, "signed by a stranger": stranger.Sign(t, content),
		"changed after": strings.Replace(provider.Sign(t, content), "ada@", "eva@", 1),
	} {
		if asked, err := trust.ReadLogoutForm(idp.Encode(bad), "", now); err == nil {
			t.Errorf("a form %s: read %+v", name, asked)
		}
	}
}

func TestAskingTheProviderToEndASession(t *testing.T) {
	provider, _, _ := setup(t)
	subject := saml.Subject{NameID: `ada <"&`, Format: "persistent", ServiceQualifier: "us", Session: "s<1"}
	address, err := saml.NewLogout(service, "https://idp.example.test/leave?a=1", subject, now).Address(provider.Key)
	if err != nil {
		t.Fatal(err)
	}
	asked, query := idp.Read(t, address, "SAMLRequest")
	name := asked.FindElement("NameID")
	if name == nil || name.Text() != subject.NameID || name.SelectAttrValue("Format", "") != "persistent" || name.SelectAttrValue("SPNameQualifier", "") != "us" ||
		name.SelectAttr("NameQualifier") != nil || asked.FindElement("SessionIndex").Text() != subject.Session ||
		asked.SelectAttrValue("Destination", "") != "https://idp.example.test/leave?a=1" || query.Get("Signature") == "" {
		t.Errorf("asked with %s", idp.Write(t, asked))
	}

	// The answer goes back with the state of who asked, and without one when there was none.
	for _, state := range []string{"kept", ""} {
		address, err := (&saml.Logout{ID: "_theirs", RelayState: state}).Answer(service, "https://idp.example.test/leave", now).Address(provider.Key)
		if err != nil {
			t.Fatal(err)
		}
		said, query := idp.Read(t, address, "SAMLResponse")
		if said.Tag != "LogoutResponse" || said.SelectAttrValue("InResponseTo", "") != "_theirs" || query.Get("RelayState") != state || query.Has("RelayState") != (state != "") {
			t.Errorf("answered with %s in %s", idp.Write(t, said), address)
		}
	}
}
