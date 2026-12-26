// Package idp is an identity provider that signs for real, for the tests of SAML.
package idp

import (
	"bytes"
	"compress/flate"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"io"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/beevik/etree"
	dsig "github.com/russellhaering/goxmldsig"

	"app/saml"
)

type Provider struct {
	EntityID    string
	Key         *rsa.PrivateKey
	Certificate *x509.Certificate
}

func New(t testing.TB, entityID string, now time.Time) Provider {
	t.Helper()
	certificate, key, err := saml.NewKeys("idp.example.test", "Provider", now)
	if err != nil {
		t.Fatal(err)
	}
	provider := Provider{EntityID: entityID}
	if provider.Certificate, err = saml.ParseCertificate(certificate); err != nil {
		t.Fatal(err)
	}
	if provider.Key, err = saml.ParseKey(key); err != nil {
		t.Fatal(err)
	}

	return provider
}

// Answer is what the provider says. Edit changes the assertion before it is signed.
type Answer struct {
	Service      string // the entity id of who receives it
	ACS          string
	InResponseTo string
	Email        string
	Name         string
	Groups       []string
	Now          time.Time
	Session      string
	Edit         func(assertion string) string
}

const (
	assertionNS = "urn:oasis:names:tc:SAML:2.0:assertion"
	protocolNS  = "urn:oasis:names:tc:SAML:2.0:protocol"
)

func (p Provider) Assertion(a Answer) string {
	at := func(moved time.Duration) string { return a.Now.Add(moved).UTC().Format(time.RFC3339) }
	answers := ""
	if a.InResponseTo != "" {
		answers = ` InResponseTo="` + a.InResponseTo + `"`
	}
	groups := ""
	for _, group := range a.Groups {
		groups += "<saml:AttributeValue>" + group + "</saml:AttributeValue>"
	}
	assertion := fmt.Sprintf(`<saml:Assertion xmlns:saml="%s" ID="_a%s" Version="2.0" IssueInstant="%s"><saml:Issuer>%s</saml:Issuer>`+
		`<saml:Subject><saml:NameID Format="urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress">%s</saml:NameID>`+
		`<saml:SubjectConfirmation Method="urn:oasis:names:tc:SAML:2.0:cm:bearer"><saml:SubjectConfirmationData Recipient="%s" NotOnOrAfter="%s"%s/></saml:SubjectConfirmation></saml:Subject>`+
		`<saml:Conditions NotBefore="%s" NotOnOrAfter="%s"><saml:AudienceRestriction><saml:Audience>%s</saml:Audience></saml:AudienceRestriction></saml:Conditions>`+
		`<saml:AuthnStatement AuthnInstant="%s" SessionIndex="%s"/>`+
		`<saml:AttributeStatement><saml:Attribute Name="name"><saml:AttributeValue>%s</saml:AttributeValue></saml:Attribute><saml:Attribute Name="groups">%s</saml:Attribute></saml:AttributeStatement></saml:Assertion>`,
		assertionNS, rand.Text(), at(0), p.EntityID, a.Email, a.ACS, at(5*time.Minute), answers, at(-time.Minute), at(5*time.Minute), a.Service, at(0), a.Session, a.Name, groups)
	if a.Edit != nil {
		assertion = a.Edit(assertion)
	}

	return assertion
}

// Response has content inside, which is an assertion, signed or not.
func (p Provider) Response(a Answer, content string) string {
	answers := ""
	if a.InResponseTo != "" {
		answers = ` InResponseTo="` + a.InResponseTo + `"`
	}

	return fmt.Sprintf(`<samlp:Response xmlns:samlp="%s" xmlns:saml="%s" ID="_r%s" Version="2.0" IssueInstant="%s" Destination="%s"%s><saml:Issuer>%s</saml:Issuer>`+
		`<samlp:Status><samlp:StatusCode Value="urn:oasis:names:tc:SAML:2.0:status:Success"/></samlp:Status>%s</samlp:Response>`,
		protocolNS, assertionNS, rand.Text(), a.Now.UTC().Format(time.RFC3339), a.ACS, answers, p.EntityID, content)
}

// Logout asks a service, at its address, to end the sessions of a person.
func (p Provider) Logout(to, nameID string, now time.Time, sessions ...string) string {
	named := ""
	for _, session := range sessions {
		named += "<samlp:SessionIndex>" + session + "</samlp:SessionIndex>"
	}

	return fmt.Sprintf(`<samlp:LogoutRequest xmlns:samlp="%s" xmlns:saml="%s" ID="_l%s" Version="2.0" IssueInstant="%s" Destination="%s"><saml:Issuer>%s</saml:Issuer>`+
		`<saml:NameID>%s</saml:NameID>%s</samlp:LogoutRequest>`,
		protocolNS, assertionNS, rand.Text(), now.UTC().Format(time.RFC3339), to, p.EntityID, nameID, named)
}

// Query is a message as it goes in an address, with the signature of its text.
func (p Provider) Query(t testing.TB, name, content, state string) string {
	t.Helper()
	var short bytes.Buffer
	writer, err := flate.NewWriter(&short, flate.DefaultCompression)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	query := name + "=" + url.QueryEscape(base64.StdEncoding.EncodeToString(short.Bytes())) + "&RelayState=" + url.QueryEscape(state) +
		"&SigAlg=" + url.QueryEscape("http://www.w3.org/2001/04/xmldsig-more#rsa-sha256")
	sum := sha256.Sum256([]byte(query))
	signature, err := rsa.SignPKCS1v15(nil, p.Key, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatal(err)
	}

	return query + "&Signature=" + url.QueryEscape(base64.StdEncoding.EncodeToString(signature))
}

// Read opens a message that came in an address.
func Read(t testing.TB, address, name string) (*etree.Element, url.Values) {
	t.Helper()
	to, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	short, err := base64.StdEncoding.DecodeString(to.Query().Get(name))
	if err != nil || len(short) == 0 {
		t.Fatalf("no %s in %s: %v", name, address, err)
	}
	document, err := io.ReadAll(flate.NewReader(bytes.NewReader(short)))
	if err != nil {
		t.Fatal(err)
	}

	return Parse(t, string(document)), to.Query()
}

// Sign puts a signature in an element. The method is SHA-256 unless it says another.
func (p Provider) Sign(t testing.TB, content string, method ...string) string {
	t.Helper()
	signing, err := dsig.NewSigningContext(p.Key, [][]byte{p.Certificate.Raw})
	if err != nil {
		t.Fatal(err)
	}
	signing.Canonicalizer = dsig.MakeC14N10ExclusiveCanonicalizerWithPrefixList("")
	for _, method := range method {
		if err := signing.SetSignatureMethod(method); err != nil {
			t.Fatal(err)
		}
	}
	signed, err := signing.SignEnveloped(Parse(t, content))
	if err != nil {
		t.Fatal(err)
	}

	return Write(t, signed)
}

// Send is a whole answer with a signed assertion, as it goes in the form.
func (p Provider) Send(t testing.TB, a Answer) string {
	t.Helper()

	return Encode(p.Response(a, p.Sign(t, p.Assertion(a))))
}

func Encode(content string) string { return base64.StdEncoding.EncodeToString([]byte(content)) }

func Parse(t testing.TB, content string) *etree.Element {
	t.Helper()
	document := etree.NewDocument()
	if err := document.ReadFromString(content); err != nil {
		t.Fatal(err)
	}

	return document.Root()
}

func Write(t testing.TB, el *etree.Element) string {
	t.Helper()
	document := etree.NewDocument()
	document.SetRoot(el.Copy())
	content, err := document.WriteToString()
	if err != nil {
		t.Fatal(err)
	}

	return strings.TrimSpace(content)
}
