// Package saml is the side of SAML 2.0 that trusts an identity provider. The signature is
// checked by goxmldsig, which returns what was signed, parsed again from the bytes that
// were checked. Only that is ever read: whatever else a document has, wrapped around or
// next to it, cannot be mistaken for it.
package saml

import (
	"errors"
	"fmt"
	"strings"

	"github.com/beevik/etree"
)

const (
	assertionNS = "urn:oasis:names:tc:SAML:2.0:assertion"
	protocolNS  = "urn:oasis:names:tc:SAML:2.0:protocol"
	metadataNS  = "urn:oasis:names:tc:SAML:2.0:metadata"
	signatureNS = "http://www.w3.org/2000/09/xmldsig#"

	redirectBinding = "urn:oasis:names:tc:SAML:2.0:bindings:HTTP-Redirect"
	postBinding     = "urn:oasis:names:tc:SAML:2.0:bindings:HTTP-POST"

	success = "urn:oasis:names:tc:SAML:2.0:status:Success"
)

// MaxBytes is the longest document that is read.
const MaxBytes = 1 << 20

// parse reads a document that anybody could have sent. Declaring entities takes a DTD,
// which no message of SAML has.
func parse(content []byte) (*etree.Element, error) {
	if len(content) == 0 || len(content) > MaxBytes {
		return nil, errors.New("document rejected: empty or over the size cap")
	}
	document := etree.NewDocument()
	document.ReadSettings = etree.ReadSettings{MaxDepth: 50}
	if err := document.ReadFromBytes(content); err != nil {
		return nil, errors.New("document rejected: not well-formed XML")
	}
	// The declaration in the first line is an instruction too.
	for i, token := range document.Child {
		if instruction, ok := token.(*etree.ProcInst); ok && i == 0 && instruction.Target == "xml" {
			document.RemoveChildAt(0)

			break
		}
	}
	if err := plain(&document.Element); err != nil {
		return nil, err
	}
	if len(document.ChildElements()) != 1 {
		return nil, errors.New("document rejected: not well-formed XML")
	}

	return document.Root(), nil
}

func plain(el *etree.Element) error {
	// Each declaration of a namespace is copied for everything below it.
	if len(el.Attr) > 50 {
		return errors.New("document rejected: too many attributes")
	}
	for _, token := range el.Child {
		switch token := token.(type) {
		case *etree.Directive:
			return errors.New("document rejected: DOCTYPE is not allowed")
		case *etree.ProcInst:
			return errors.New("document rejected: processing instructions are not allowed")
		case *etree.Element:
			if err := plain(token); err != nil {
				return err
			}
		}
	}

	return nil
}

func is(el *etree.Element, namespace, tag string) bool {
	return el != nil && el.Tag == tag && el.NamespaceURI() == namespace
}

func children(el *etree.Element, namespace, tag string) []*etree.Element {
	var found []*etree.Element
	if el == nil {
		return nil
	}
	for _, child := range el.ChildElements() {
		if is(child, namespace, tag) {
			found = append(found, child)
		}
	}

	return found
}

// child is nil when there is none, or more than one to choose from.
func child(el *etree.Element, namespace, tag string) *etree.Element {
	if found := children(el, namespace, tag); len(found) == 1 {
		return found[0]
	}

	return nil
}

// inside finds elements at any depth, el included.
func inside(el *etree.Element, namespace string, tags ...string) []*etree.Element {
	var found []*etree.Element
	if el == nil {
		return nil
	}
	for _, tag := range tags {
		if is(el, namespace, tag) {
			found = append(found, el)
		}
	}
	for _, child := range el.ChildElements() {
		found = append(found, inside(child, namespace, tags...)...)
	}

	return found
}

// text is all of what an element says. It is empty when there is anything but text: what
// comes before a comment is not what the provider signed for.
func text(el *etree.Element) string {
	if el == nil {
		return ""
	}
	var all strings.Builder
	for _, token := range el.Child {
		data, ok := token.(*etree.CharData)
		if !ok {
			return ""
		}
		all.WriteString(data.Data)
	}

	return strings.TrimSpace(all.String())
}

func attribute(el *etree.Element, name string) string {
	if el == nil {
		return ""
	}
	for _, attr := range el.Attr {
		if attr.Space == "" && attr.Key == name {
			return strings.TrimSpace(attr.Value)
		}
	}

	return ""
}

func refused(format string, values ...any) error { return fmt.Errorf(format, values...) }
