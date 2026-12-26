package saml

import (
	"bytes"
	"compress/flate"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"errors"
	"io"
	"net/url"
	"strings"
	"time"

	"github.com/beevik/etree"
)

// Subject is a person in one session of the provider, in the words that it used.
type Subject struct {
	NameID string `json:"nameId"`
	Format string `json:"format,omitzero"`
	// Qualifier and ServiceQualifier are of who made up the name, and for whom.
	Qualifier        string `json:"qualifier,omitzero"`
	ServiceQualifier string `json:"serviceQualifier,omitzero"`
	// Session is empty when the provider does not tell its sessions apart.
	Session string `json:"session,omitzero"`
}

// logoutLasts is for a request to end a session, which nobody makes and keeps.
const logoutLasts = 10 * time.Minute

// NewLogout asks the provider to end a session, there and in every other service.
func NewLogout(entityID, to string, subject Subject, now time.Time) Message {
	id := "_" + rand.Text()
	about := ""
	for _, given := range [][2]string{{"Format", subject.Format}, {"NameQualifier", subject.Qualifier}, {"SPNameQualifier", subject.ServiceQualifier}} {
		if given[1] != "" {
			about += " " + given[0] + `="` + escape(given[1]) + `"`
		}
	}
	session := ""
	if subject.Session != "" {
		session = `<samlp:SessionIndex>` + escape(subject.Session) + `</samlp:SessionIndex>`
	}

	return Message{id, rand.Text(), to, "SAMLRequest", `<samlp:LogoutRequest xmlns:samlp="` + protocolNS + `" xmlns:saml="` + assertionNS + `"` +
		` ID="` + id + `" Version="2.0" IssueInstant="` + now.UTC().Format(time.RFC3339) + `" Destination="` + escape(to) + `"` +
		` NotOnOrAfter="` + now.Add(logoutLasts).UTC().Format(time.RFC3339) + `">` +
		`<saml:Issuer>` + escape(entityID) + `</saml:Issuer>` +
		`<saml:NameID` + about + `>` + escape(subject.NameID) + `</saml:NameID>` + session + `</samlp:LogoutRequest>`}
}

// Answer tells the provider that the sessions it asked about ended here.
func (l *Logout) Answer(entityID, to string, now time.Time) Message {
	id := "_" + rand.Text()

	return Message{id, l.RelayState, to, "SAMLResponse", `<samlp:LogoutResponse xmlns:samlp="` + protocolNS + `" xmlns:saml="` + assertionNS + `"` +
		` ID="` + id + `" Version="2.0" IssueInstant="` + now.UTC().Format(time.RFC3339) + `" Destination="` + escape(to) + `"` +
		` InResponseTo="` + escape(l.ID) + `">` +
		`<saml:Issuer>` + escape(entityID) + `</saml:Issuer>` +
		`<samlp:Status><samlp:StatusCode Value="` + success + `"/></samlp:Status></samlp:LogoutResponse>`}
}

// Logout is what the provider asks when somebody leaves there.
type Logout struct {
	ID         string
	RelayState string // to give back
	NameID     string
	Sessions   []string  // none for all of the person
	Until      time.Time // when it stops being accepted
}

// ReadLogoutQuery reads a request that came in the address, where the signature is of the
// text of the query and not of the document.
func (t Trust) ReadLogoutQuery(query string, now time.Time) (*Logout, error) {
	sent := map[string]string{}
	for part := range strings.SplitSeq(query, "&") {
		name, value, _ := strings.Cut(part, "=")
		switch name {
		case "SAMLRequest", "RelayState", "SigAlg", "Signature":
			if _, twice := sent[name]; twice {
				return nil, refused("the address has %s twice", name)
			}
			sent[name] = value
		}
	}
	covered := "SAMLRequest=" + sent["SAMLRequest"]
	if state, ok := sent["RelayState"]; ok {
		covered += "&RelayState=" + state
	}
	covered += "&SigAlg=" + sent["SigAlg"]
	if err := t.signedText(covered, sent["SigAlg"], sent["Signature"], now); err != nil {
		return nil, err
	}

	short, err := unquoted(sent["SAMLRequest"])
	if err != nil {
		return nil, errors.New("the request is not base64")
	}
	content, err := io.ReadAll(io.LimitReader(flate.NewReader(bytes.NewReader(short)), MaxBytes+1))
	if err != nil {
		return nil, errors.New("the request is not compressed as it should")
	}
	request, err := parse(content)
	if err != nil {
		return nil, err
	}
	state, err := url.QueryUnescape(sent["RelayState"])
	if err != nil {
		return nil, errors.New("the state cannot be read")
	}

	return t.logout(request, state, now)
}

// ReadLogoutForm reads a request that came in a form, with the signature in the document.
func (t Trust) ReadLogoutForm(encoded, state string, now time.Time) (*Logout, error) {
	content, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(encoded), ""))
	if err != nil {
		return nil, errors.New("the request is not base64")
	}
	request, err := parse(content)
	if err != nil {
		return nil, err
	}
	covered, err := signed(request, t.Certificates, now)
	if err != nil {
		return nil, err
	}
	if covered == nil {
		return nil, errors.New("the request is not signed")
	}

	return t.logout(covered, state, now)
}

func (t Trust) logout(request *etree.Element, state string, now time.Time) (*Logout, error) {
	if !is(request, protocolNS, "LogoutRequest") {
		return nil, errors.New("the document is not a LogoutRequest")
	}
	if attribute(request, "Version") != "2.0" || attribute(request, "ID") == "" {
		return nil, errors.New("the LogoutRequest is not SAML 2.0")
	}
	if text(child(request, assertionNS, "Issuer")) != t.Issuer {
		return nil, errors.New("the LogoutRequest is of another identity provider")
	}
	if destination := attribute(request, "Destination"); destination != "" && destination != t.Logout {
		return nil, errors.New("the LogoutRequest is for another address")
	}
	if _, err := t.within(request, now); err != nil {
		return nil, err
	}
	written, err := time.Parse(time.RFC3339, attribute(request, "IssueInstant"))
	if err != nil {
		return nil, errors.New("the LogoutRequest has a date that cannot be read")
	}
	until := written.Add(logoutLasts + t.Skew)
	if now.Before(written.Add(-t.Skew)) || !now.Before(until) {
		return nil, errors.New("the LogoutRequest is not of now")
	}
	name := text(child(request, assertionNS, "NameID"))
	if name == "" {
		return nil, errors.New("the LogoutRequest has no NameID that can be read")
	}
	if len(state) > maxState {
		return nil, errors.New("the state is too long")
	}
	asked := &Logout{ID: attribute(request, "ID"), RelayState: state, NameID: name, Until: until}
	for _, session := range children(request, protocolNS, "SessionIndex") {
		index := text(session)
		if index == "" {
			// Without it the request would be for every session.
			return nil, errors.New("the LogoutRequest has a session that cannot be read")
		}
		asked.Sessions = append(asked.Sessions, index)
	}

	return asked, nil
}

// maxState is more than the 80 bytes that SAML allows.
const maxState = 1000

var textHashes = map[string]crypto.Hash{
	"http://www.w3.org/2001/04/xmldsig-more#rsa-sha256": crypto.SHA256,
	"http://www.w3.org/2001/04/xmldsig-more#rsa-sha384": crypto.SHA384,
	"http://www.w3.org/2001/04/xmldsig-more#rsa-sha512": crypto.SHA512,
}

func (t Trust) signedText(covered, algorithm, signature string, now time.Time) error {
	if signature == "" {
		return errors.New("the request is not signed")
	}
	named, err := url.QueryUnescape(algorithm)
	if err != nil {
		return err
	}
	hash, ok := textHashes[named]
	if !ok {
		return refused("refused signature algorithm %.100q", named)
	}
	written, err := unquoted(signature)
	if err != nil {
		return errors.New("the signature is not base64")
	}
	digest := hash.New()
	digest.Write([]byte(covered))
	sum := digest.Sum(nil)
	for _, certificate := range t.Certificates {
		if now.Before(certificate.NotBefore) || now.After(certificate.NotAfter) {
			continue
		}
		if key, ok := certificate.PublicKey.(*rsa.PublicKey); ok && rsa.VerifyPKCS1v15(key, hash, sum, written) == nil {
			return nil
		}
	}

	return errors.New("the signature of the request is not of the identity provider")
}

// unquoted reads base64 out of an address.
func unquoted(text string) ([]byte, error) {
	plain, err := url.QueryUnescape(text)
	if err != nil {
		return nil, err
	}

	return base64.StdEncoding.DecodeString(strings.Join(strings.Fields(plain), ""))
}
