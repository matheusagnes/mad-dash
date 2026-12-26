package saml

import (
	"bytes"
	"compress/flate"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/xml"
	"html/template"
	"net/url"
	"strings"
	"time"
)

// Message goes to the provider through the browser.
type Message struct {
	ID         string
	RelayState string // comes back next to the answer
	To         string // the address at the provider
	name       string // SAMLRequest or SAMLResponse
	document   string
}

// NewRequest asks the provider to sign somebody in.
func NewRequest(entityID, acs, nameIDFormat, to string, now time.Time) Message {
	id := "_" + rand.Text() // the name of an element cannot start with a digit

	return Message{id, rand.Text(), to, "SAMLRequest", `<samlp:AuthnRequest xmlns:samlp="` + protocolNS + `" xmlns:saml="` + assertionNS + `"` +
		` ID="` + id + `" Version="2.0" IssueInstant="` + now.UTC().Format(time.RFC3339) + `" Destination="` + escape(to) + `"` +
		` ProtocolBinding="` + postBinding + `" AssertionConsumerServiceURL="` + escape(acs) + `">` +
		`<saml:Issuer>` + escape(entityID) + `</saml:Issuer>` +
		`<samlp:NameIDPolicy Format="` + escape(nameIDFormat) + `" AllowCreate="true"/></samlp:AuthnRequest>`}
}

func escape(text string) string {
	var escaped bytes.Buffer
	if err := xml.EscapeText(&escaped, []byte(text)); err != nil {
		return "" // a buffer does not fail
	}

	return escaped.String()
}

// Address has the message in its query, signed when there is a key.
func (m Message) Address(key *rsa.PrivateKey) (string, error) {
	var short bytes.Buffer
	writer, err := flate.NewWriter(&short, flate.BestCompression)
	if err != nil {
		return "", err
	}
	if _, err := writer.Write([]byte(m.document)); err != nil {
		return "", err
	}
	if err := writer.Close(); err != nil {
		return "", err
	}

	// What is signed is the text of the query, in this order.
	query := m.name + "=" + url.QueryEscape(base64.StdEncoding.EncodeToString(short.Bytes()))
	if m.RelayState != "" {
		query += "&RelayState=" + url.QueryEscape(m.RelayState)
	}
	if key != nil {
		query += "&SigAlg=" + url.QueryEscape("http://www.w3.org/2001/04/xmldsig-more#rsa-sha256")
		sum := sha256.Sum256([]byte(query))
		signature, err := rsa.SignPKCS1v15(nil, key, crypto.SHA256, sum[:])
		if err != nil {
			return "", err
		}
		query += "&Signature=" + url.QueryEscape(base64.StdEncoding.EncodeToString(signature))
	}
	separator := "?"
	if strings.Contains(m.To, "?") {
		separator = "&"
	}

	return m.To + separator + query, nil
}

// submit is the only script of the page, and Policy lets no other run.
const submit = "document.forms[0].submit()"

// Policy is for the browser that gets the page.
var Policy = func() string {
	sum := sha256.Sum256([]byte(submit))

	return "default-src 'none'; script-src 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'; base-uri 'none'; frame-ancestors 'none'"
}()

var form = template.Must(template.New("form").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>Redirecting…</title></head>
<body>
<form method="post" action="{{.To}}">
<input type="hidden" name="SAMLRequest" value="{{.Document}}">
<input type="hidden" name="RelayState" value="{{.RelayState}}">
<noscript><button type="submit">Continue</button></noscript>
</form>
<script>` + submit + `</script>
</body></html>
`))

// Page is a form that sends itself, for providers that only take the request that way.
func (m Message) Page() (string, error) {
	var page strings.Builder
	err := form.Execute(&page, map[string]string{
		"To": m.To, "Document": base64.StdEncoding.EncodeToString([]byte(m.document)), "RelayState": m.RelayState,
	})

	return page.String(), err
}
