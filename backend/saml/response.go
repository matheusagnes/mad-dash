package saml

import (
	"crypto/rsa"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/beevik/etree"

	"app/input"
)

// Trust is what an answer must be to be believed.
type Trust struct {
	EntityID     string // who this server is
	ACS          string // where it receives answers
	Logout       string // where it is told that somebody left
	Issuer       string
	Certificates []*x509.Certificate
	Key          *rsa.PrivateKey // to decrypt with, or nil
	NameIDFormat string
	// SignedResponse also asks for a signature around the assertion.
	SignedResponse bool
	Skew           time.Duration
}

// Assertion is what the provider says of a person.
type Assertion struct {
	Subject
	ID         string
	Until      time.Time // when it stops being accepted
	Signed     []string  // the elements that had a signature
	attributes []attributeValues
}

type attributeValues struct {
	name   string
	values []string
}

// Answers decides about the request that an answer says it is for, which is empty when
// the provider sent it by itself.
type Answers func(request string) error

// AnswersTo accepts the answer to one request.
func AnswersTo(request string) Answers {
	return func(got string) error {
		if request == "" || subtle.ConstantTimeCompare([]byte(got), []byte(request)) != 1 {
			return errors.New("the response is not for the request of this browser")
		}

		return nil
	}
}

// Unsolicited accepts what the provider sends by itself.
func Unsolicited(request string) error {
	if request != "" {
		return errors.New("the response is for a request that this browser did not make")
	}

	return nil
}

// Read checks an answer as it came in the form. Whether it was already used is for the
// caller to know.
func (t Trust) Read(encoded string, answers Answers, now time.Time) (*Assertion, error) {
	content, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(encoded), ""))
	if err != nil {
		return nil, errors.New("the response is not base64")
	}
	response, err := parse(content)
	if err != nil {
		return nil, err
	}
	if !is(response, protocolNS, "Response") {
		return nil, errors.New("the document is not a Response")
	}
	covered, err := signed(response, t.Certificates, now)
	if err != nil {
		return nil, err
	}
	if covered != nil {
		response = covered
	} else if t.SignedResponse {
		return nil, errors.New("the Response has to be signed")
	}

	if attribute(response, "Version") != "2.0" {
		return nil, errors.New("the Response is not SAML 2.0")
	}
	if destination := attribute(response, "Destination"); destination != "" && destination != t.ACS {
		return nil, errors.New("the Response is for another address")
	}
	if issuer := child(response, assertionNS, "Issuer"); issuer != nil && text(issuer) != t.Issuer {
		return nil, errors.New("the Response is of another identity provider")
	}
	if err := answers(attribute(response, "InResponseTo")); err != nil {
		return nil, err
	}
	status := attribute(child(child(response, protocolNS, "Status"), protocolNS, "StatusCode"), "Value")
	if status != success {
		return nil, refused("the identity provider answered %.100q", status)
	}

	assertion, err := t.assertion(response, covered != nil, now)
	if err != nil {
		return nil, err
	}
	said, err := t.read(assertion.el, answers, now)
	if err != nil {
		return nil, err
	}
	if covered != nil {
		said.Signed = append(said.Signed, "Response")
	}
	if assertion.signed {
		said.Signed = append(said.Signed, "Assertion")
	}

	return said, nil
}

type found struct {
	el     *etree.Element
	signed bool
}

// assertion returns the only one there is, as it was signed. trusted means that the
// signature of the response covers it.
func (t Trust) assertion(response *etree.Element, trusted bool, now time.Time) (found, error) {
	if count := len(inside(response, assertionNS, "Assertion", "EncryptedAssertion")); count != 1 {
		return found{}, refused("there has to be one assertion, and there are %d", count)
	}
	assertion := child(response, assertionNS, "Assertion")
	if encrypted := child(response, assertionNS, "EncryptedAssertion"); encrypted != nil {
		var err error
		if assertion, err = decrypt(encrypted, t.Key); err != nil {
			return found{}, err
		}
	}
	if assertion == nil {
		return found{}, errors.New("the assertion is not where it belongs")
	}
	covered, err := signed(assertion, t.Certificates, now)
	if err != nil {
		return found{}, err
	}
	if covered != nil {
		return found{covered, true}, nil
	}
	if !trusted {
		return found{}, errors.New("neither the Response nor the Assertion is signed")
	}

	return found{assertion, false}, nil
}

func (t Trust) read(assertion *etree.Element, answers Answers, now time.Time) (*Assertion, error) {
	if attribute(assertion, "Version") != "2.0" || attribute(assertion, "ID") == "" {
		return nil, errors.New("the Assertion is not SAML 2.0")
	}
	if text(child(assertion, assertionNS, "Issuer")) != t.Issuer {
		return nil, errors.New("the Assertion is of another identity provider")
	}
	conditions := child(assertion, assertionNS, "Conditions")
	if conditions == nil {
		return nil, errors.New("the Assertion has no Conditions")
	}
	if _, err := t.within(conditions, now); err != nil {
		return nil, err
	}
	restrictions := children(conditions, assertionNS, "AudienceRestriction")
	if len(restrictions) == 0 {
		return nil, errors.New("Assertion has no AudienceRestriction")
	}
	for _, restriction := range restrictions {
		// Each one restricts what the others allow.
		if !slices.ContainsFunc(children(restriction, assertionNS, "Audience"), func(audience *etree.Element) bool { return text(audience) == t.EntityID }) {
			return nil, errors.New("Assertion audience does not include this service provider")
		}
	}

	subject := child(assertion, assertionNS, "Subject")
	name := child(subject, assertionNS, "NameID")
	if name == nil {
		return nil, errors.New("the Subject has no NameID that can be read")
	}
	if format := attribute(name, "Format"); format != "" && t.NameIDFormat != "" && format != t.NameIDFormat {
		return nil, refused("the NameID has the format %.100q", format)
	}
	until, err := t.confirmed(subject, answers, now)
	if err != nil {
		return nil, err
	}

	said := &Assertion{ID: attribute(assertion, "ID"), Until: until, Subject: Subject{
		NameID: text(name), Format: attribute(name, "Format"),
		Qualifier: attribute(name, "NameQualifier"), ServiceQualifier: attribute(name, "SPNameQualifier"),
	}}
	for _, statement := range children(assertion, assertionNS, "AuthnStatement") {
		if session := attribute(statement, "SessionIndex"); session != "" {
			said.Session = session
		}
	}
	for _, statement := range children(assertion, assertionNS, "AttributeStatement") {
		for _, given := range children(statement, assertionNS, "Attribute") {
			values := attributeValues{name: attribute(given, "Name")}
			for _, value := range children(given, assertionNS, "AttributeValue") {
				if value := text(value); value != "" {
					values.values = append(values.values, value)
				}
			}
			said.attributes = append(said.attributes, values)
		}
	}

	return said, nil
}

// confirmed looks for the confirmation that lets whoever carries the assertion use it,
// here and now. It returns until when.
func (t Trust) confirmed(subject *etree.Element, answers Answers, now time.Time) (time.Time, error) {
	err := errors.New("the Subject has no confirmation for whoever carries it")
	for _, confirmation := range children(subject, assertionNS, "SubjectConfirmation") {
		if attribute(confirmation, "Method") != "urn:oasis:names:tc:SAML:2.0:cm:bearer" {
			continue
		}
		data := child(confirmation, assertionNS, "SubjectConfirmationData")
		if attribute(data, "Recipient") != t.ACS {
			err = errors.New("the Assertion is for another address")

			continue
		}
		if err = answers(attribute(data, "InResponseTo")); err != nil {
			continue
		}
		var until time.Time
		if until, err = t.within(data, now); err != nil {
			continue
		}
		if until.IsZero() {
			err = errors.New("the confirmation of the Subject has no end")

			continue
		}

		return until, nil
	}

	return time.Time{}, err
}

// within checks the dates of an element, and returns when it ends for this server.
func (t Trust) within(el *etree.Element, now time.Time) (time.Time, error) {
	var end time.Time
	if start := attribute(el, "NotBefore"); start != "" {
		from, err := time.Parse(time.RFC3339, start)
		if err != nil {
			return end, refused("%s has a date that cannot be read", el.Tag)
		}
		if now.Before(from.Add(-t.Skew)) {
			return end, refused("%s is not valid yet", el.Tag)
		}
	}
	if stop := attribute(el, "NotOnOrAfter"); stop != "" {
		to, err := time.Parse(time.RFC3339, stop)
		if err != nil {
			return end, refused("%s has a date that cannot be read", el.Tag)
		}
		if end = to.Add(t.Skew); !now.Before(end) {
			return end, refused("%s has expired", el.Tag)
		}
	}

	return end, nil
}

// Values reads an attribute by its name, or by the last part of it: some providers send
// the whole address of a claim and others only its end.
func (a *Assertion) Values(name string) []string {
	last := func(name string) string { return name[strings.LastIndex(name, "/")+1:] }
	for _, same := range []func(string) bool{
		func(got string) bool { return got == name },
		func(got string) bool { return last(got) != "" && last(got) == last(name) },
	} {
		var values []string
		for _, given := range a.attributes {
			if same(given.name) {
				values = append(values, given.values...)
			}
		}
		if len(values) > 0 {
			return values
		}
	}

	return nil
}

// Email reads the address from an attribute, or else from the name of the subject. It is
// empty when neither is one.
func (a *Assertion) Email(name string) string {
	for _, value := range append(a.Values(name), a.NameID) {
		if email := strings.ToLower(value); input.IsEmail(email) && len([]rune(email)) <= 255 {
			return email
		}
	}

	return ""
}

// Name reads how the person is called, in the ways providers send it.
func (a *Assertion) Name(name string) string {
	first := func(name string) string {
		if values := a.Values(name); len(values) > 0 {
			return values[0]
		}

		return ""
	}
	called := first(name)
	for _, parts := range [][2]string{{"givenName", "sn"}, {"firstName", "lastName"}} {
		if called == "" {
			called = strings.TrimSpace(first(parts[0]) + " " + first(parts[1]))
		}
	}
	runes := []rune(called)

	return string(runes[:min(len(runes), 255)])
}
