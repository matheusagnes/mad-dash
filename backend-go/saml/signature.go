package saml

import (
	"crypto/x509"
	"errors"
	"slices"
	"time"

	"github.com/beevik/etree"
	dsig "github.com/russellhaering/goxmldsig"
	"github.com/russellhaering/goxmldsig/etreeutils"
)

const (
	exclusive = "http://www.w3.org/2001/10/xml-exc-c14n#"
	enveloped = "http://www.w3.org/2000/09/xmldsig#enveloped-signature"
)

var (
	// SHA-1 can be forged. The library would accept it.
	signatureMethods = []string{
		dsig.RSASHA256SignatureMethod, dsig.RSASHA384SignatureMethod, dsig.RSASHA512SignatureMethod,
	}
	digestMethods = []string{
		"http://www.w3.org/2001/04/xmlenc#sha256", "http://www.w3.org/2001/04/xmldsig-more#sha384", "http://www.w3.org/2001/04/xmlenc#sha512",
	}
)

// signed returns what the signature of an element covers, or nil for an element without
// one. The certificate that comes with the message is not looked at: anybody can send one.
func signed(el *etree.Element, trusted []*x509.Certificate, now time.Time) (*etree.Element, error) {
	switch len(children(el, signatureNS, "Signature")) {
	case 0:
		return nil, nil
	case 1:
	default:
		return nil, refused("%s has more than one signature", el.Tag)
	}
	around, err := etreeutils.NSBuildParentContext(el)
	if err != nil {
		return nil, err
	}
	alone, err := etreeutils.NSDetatch(around, el)
	if err != nil {
		return nil, err
	}
	signature := child(alone, signatureNS, "Signature")
	if err := usual(signature, attribute(alone, "ID")); err != nil {
		return nil, refused("%s: %w", el.Tag, err)
	}
	for _, info := range children(signature, signatureNS, "KeyInfo") {
		signature.RemoveChild(info)
	}

	err = errors.New("no certificate is trusted")
	for _, certificate := range trusted {
		check := dsig.NewDefaultValidationContext(&dsig.MemoryX509CertificateStore{Roots: []*x509.Certificate{certificate}})
		check.Clock = dsig.NewFakeClockAt(now)
		var covered *etree.Element
		if covered, err = check.Validate(alone); err == nil {
			if !is(covered, el.NamespaceURI(), el.Tag) {
				return nil, refused("the signature of %s covers something else", el.Tag)
			}

			return covered, nil
		}
	}

	return nil, refused("the signature of %s is not of the identity provider: %w", el.Tag, err)
}

// usual accepts the one shape of signature that SAML asks for: of the whole element it is
// in, and with nothing that would change what is signed.
func usual(signature *etree.Element, id string) error {
	info := child(signature, signatureNS, "SignedInfo")
	if method := attribute(child(info, signatureNS, "SignatureMethod"), "Algorithm"); !slices.Contains(signatureMethods, method) {
		return refused("refused signature algorithm %.100q", method)
	}
	if attribute(child(info, signatureNS, "CanonicalizationMethod"), "Algorithm") != exclusive {
		return errors.New("refused canonicalization")
	}
	reference := child(info, signatureNS, "Reference")
	if id == "" || attribute(reference, "URI") != "#"+id {
		return errors.New("the signature is of another element")
	}
	if method := attribute(child(reference, signatureNS, "DigestMethod"), "Algorithm"); !slices.Contains(digestMethods, method) {
		return refused("refused digest algorithm %.100q", method)
	}
	transforms := children(child(reference, signatureNS, "Transforms"), signatureNS, "Transform")
	if len(transforms) != 2 || attribute(transforms[0], "Algorithm") != enveloped || attribute(transforms[1], "Algorithm") != exclusive {
		return errors.New("refused transforms")
	}

	return nil
}
