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

// Request asks the provider to sign somebody in.
type Request struct {
	ID         string
	RelayState string // comes back next to the answer
	To         string // the address at the provider
	document   string
}

func NewRequest(entityID, acs, nameIDFormat, to string, now time.Time) Request {
	id := "_" + rand.Text() // the name of an element cannot start with a digit

	return Request{id, rand.Text(), to, `<samlp:AuthnRequest xmlns:samlp="` + protocolNS + `" xmlns:saml="` + assertionNS + `"` +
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

// Address has the request in its query, signed when there is a key.
func (r Request) Address(key *rsa.PrivateKey) (string, error) {
	var short bytes.Buffer
	writer, err := flate.NewWriter(&short, flate.BestCompression)
	if err != nil {
		return "", err
	}
	if _, err := writer.Write([]byte(r.document)); err != nil {
		return "", err
	}
	if err := writer.Close(); err != nil {
		return "", err
	}

	// What is signed is the text of the query, in this order.
	query := "SAMLRequest=" + url.QueryEscape(base64.StdEncoding.EncodeToString(short.Bytes())) + "&RelayState=" + url.QueryEscape(r.RelayState)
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
	if strings.Contains(r.To, "?") {
		separator = "&"
	}

	return r.To + separator + query, nil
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
func (r Request) Page() (string, error) {
	var page strings.Builder
	err := form.Execute(&page, map[string]string{
		"To": r.To, "Document": base64.StdEncoding.EncodeToString([]byte(r.document)), "RelayState": r.RelayState,
	})

	return page.String(), err
}
