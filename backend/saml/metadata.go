package saml

import (
	"crypto/x509"
	"encoding/base64"
	"errors"
	"slices"
	"strings"

	"github.com/beevik/etree"
)

// Service is what a provider has to know of this server.
type Service struct {
	EntityID, ACS, Logout, NameIDFormat string
	Certificate                         *x509.Certificate // or nil
	SignsRequests, WantsSigned          bool
}

// Metadata writes the document that is uploaded to the provider.
func (s Service) Metadata() string {
	keys := ""
	if s.Certificate != nil {
		for _, use := range []string{"signing", "encryption"} {
			keys += `
        <md:KeyDescriptor use="` + use + `">
          <ds:KeyInfo xmlns:ds="` + signatureNS + `">
            <ds:X509Data><ds:X509Certificate>` + base64.StdEncoding.EncodeToString(s.Certificate.Raw) + `</ds:X509Certificate></ds:X509Data>
          </ds:KeyInfo>
        </md:KeyDescriptor>`
		}
	}
	yes := map[bool]string{true: "true", false: "false"}

	return `<?xml version="1.0" encoding="UTF-8"?>
<md:EntityDescriptor xmlns:md="` + metadataNS + `" entityID="` + escape(s.EntityID) + `">
  <md:SPSSODescriptor AuthnRequestsSigned="` + yes[s.SignsRequests] + `" WantAssertionsSigned="` + yes[s.WantsSigned] +
		`" protocolSupportEnumeration="` + protocolNS + `">` + keys + `
    <md:SingleLogoutService Binding="` + redirectBinding + `" Location="` + escape(s.Logout) + `"/>
    <md:SingleLogoutService Binding="` + postBinding + `" Location="` + escape(s.Logout) + `"/>
    <md:NameIDFormat>` + escape(s.NameIDFormat) + `</md:NameIDFormat>
    <md:AssertionConsumerService Binding="` + postBinding + `" Location="` + escape(s.ACS) + `" index="0" isDefault="true"/>
  </md:SPSSODescriptor>
</md:EntityDescriptor>
`
}

// Provider is what the document of an identity provider says.
type Provider struct {
	EntityID     string
	SSOURL       string
	SLOURL       string
	NameIDFormat string
	Certificates []*x509.Certificate
}

// ReadMetadata reads the document an administrator pasted.
func ReadMetadata(content string) (Provider, error) {
	root, err := parse([]byte(strings.TrimSpace(content)))
	if err != nil {
		return Provider{}, err
	}
	// Federations put many in one document.
	descriptors := inside(root, metadataNS, "IDPSSODescriptor")
	if len(descriptors) == 0 {
		return Provider{}, errors.New("the document describes no identity provider")
	}
	descriptor := descriptors[0]
	at := func(service, binding string) string {
		for _, el := range children(descriptor, metadataNS, service) {
			if attribute(el, "Binding") == binding {
				return attribute(el, "Location")
			}
		}

		return ""
	}
	found := Provider{
		EntityID: attribute(descriptor.Parent(), "entityID"),
		SSOURL:   at("SingleSignOnService", redirectBinding),
		SLOURL:   at("SingleLogoutService", redirectBinding),
	}
	if found.SSOURL == "" {
		found.SSOURL = at("SingleSignOnService", postBinding)
	}

	for _, key := range children(descriptor, metadataNS, "KeyDescriptor") {
		if use := attribute(key, "use"); use != "" && use != "signing" {
			continue
		}
		for _, el := range inside(key, signatureNS, "X509Certificate") {
			certificate, err := ParseCertificate(text(el))
			if err != nil {
				return Provider{}, errors.New("a certificate in the document could not be read")
			}
			if !slices.ContainsFunc(found.Certificates, certificate.Equal) {
				found.Certificates = append(found.Certificates, certificate)
			}
		}
	}

	formats := children(descriptor, metadataNS, "NameIDFormat")
	email := slices.IndexFunc(formats, func(el *etree.Element) bool { return strings.Contains(text(el), "emailAddress") })
	if len(formats) > 0 {
		found.NameIDFormat = text(formats[max(0, email)])
	}

	return found, nil
}
