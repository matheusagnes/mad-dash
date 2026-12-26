package models

import (
	"cmp"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/saml"
)

// SsoConnection is how an organization trusts its identity provider, through SAML.
// SPPrivateKey holds what is stored, which is encrypted.
type SsoConnection struct {
	model.Model

	ID                   int64                     `json:"-"`
	OrganizationID       int64                     `json:"-"`
	ULID                 string                    `json:"-" db:"ulid"`
	Enabled              bool                      `json:"-"`
	IDPEntityID          *string                   `json:"-" db:"idp_entity_id"`
	IDPSSOURL            *string                   `json:"-" db:"idp_sso_url"`
	IDPSLOURL            *string                   `json:"-" db:"idp_slo_url"`
	IDPCertificates      *db.JSON[[]string]        `json:"-" db:"idp_certificates"`
	NameIDFormat         string                    `json:"-" db:"nameid_format,default"`
	SPCertificate        *string                   `json:"-" db:"sp_certificate"`
	SPPrivateKey         *string                   `json:"-" db:"sp_private_key"`
	RequestBinding       string                    `json:"-" db:",default"`
	WantAssertionsSigned bool                      `json:"-"`
	WantResponseSigned   bool                      `json:"-"`
	SignAuthnRequests    bool                      `json:"-"`
	AllowIDPInitiated    bool                      `json:"-" db:"allow_idp_initiated"`
	ClockSkewS           int64                     `json:"-"`
	JITProvisioning      bool                      `json:"-" db:"jit_provisioning"`
	AttributeMap         *db.JSON[AttributeMap]    `json:"-"`
	GroupRoleMap         *db.JSON[map[string]Role] `json:"-"`
	DefaultRole          Role                      `json:"-" db:",default"`
	LastLoginAt          *time.Time                `json:"-"`
	CreatedAt            time.Time                 `json:"-"`
	UpdatedAt            time.Time                 `json:"-"`

	Organization *Organization `json:"-" model:"belongs_to"`
}

// AttributeMap has the names a provider gives to what is known about a person.
type AttributeMap struct {
	Email  string `json:"email,omitzero"`
	Name   string `json:"name,omitzero"`
	Groups string `json:"groups,omitzero"`
	// Others are the ones that the rules about rows use, by the name that they have here.
	Others map[string]string `json:"others,omitzero"`
}

// Assignable are the roles a provider can give.
var Assignable = []Role{Admin, Editor, Viewer}

// MaxClockSkew is in seconds. More than that would accept old answers.
const MaxClockSkew = 300

// NewSsoConnection is one with the settings that are safe for most providers.
func NewSsoConnection() SsoConnection {
	return SsoConnection{WantAssertionsSigned: true, ClockSkewS: 60, JITProvisioning: true}
}

func (c *SsoConnection) SetOrganization(id int64) { c.OrganizationID = id }

func (c *SsoConnection) Creating(ctx context.Context) error {
	c.ULID = newULID(ctx)

	return nil
}

// Usable means that an answer of the provider could be checked.
func (c *SsoConnection) Usable() bool {
	return c.Enabled && value(c.IDPEntityID) != "" && value(c.IDPSSOURL) != "" && len(c.Certificates()) > 0
}

// Farewell is where to send the browser of somebody who left here, so that the provider ends
// their session too. It is empty when the provider has no such address, or when this server has
// no key to sign with, which providers ask for.
func (c *SsoConnection) Farewell(ctx context.Context, server string, subject saml.Subject, now time.Time) (string, error) {
	if !c.Usable() || value(c.IDPSLOURL) == "" || c.SPPrivateKey == nil {
		return "", nil
	}
	trust, err := c.Trust(ctx, server)
	if err != nil {
		return "", err
	}

	return saml.NewLogout(trust.EntityID, value(c.IDPSLOURL), subject, now).Address(trust.Key)
}

func value(text *string) string {
	if text == nil {
		return ""
	}

	return strings.TrimSpace(*text)
}

// Certificates are the ones the provider may sign with.
func (c *SsoConnection) Certificates() []*x509.Certificate {
	if c.IDPCertificates == nil {
		return nil
	}
	var found []*x509.Certificate
	for _, stored := range c.IDPCertificates.V {
		if certificate, err := saml.ParseCertificate(stored); err == nil {
			found = append(found, certificate)
		}
	}

	return found
}

// Trust says what an answer of the provider has to be.
func (c *SsoConnection) Trust(ctx context.Context, server string) (saml.Trust, error) {
	ours := c.Addresses(server)
	trust := saml.Trust{
		EntityID: ours.EntityID, ACS: ours.ACS, Logout: ours.Logout, Issuer: value(c.IDPEntityID), Certificates: c.Certificates(),
		NameIDFormat: strings.TrimSpace(c.NameIDFormat), SignedResponse: c.WantResponseSigned, Skew: c.ClockSkew(),
	}
	if c.SPPrivateKey == nil {
		return trust, nil
	}
	secret, err := crypt.DecryptString(ctx, *c.SPPrivateKey)
	if err != nil {
		return trust, err
	}
	trust.Key, err = saml.ParseKey(secret)

	return trust, err
}

// Attributes fills what was not mapped with the names Microsoft made common.
func (c *SsoConnection) Attributes() AttributeMap {
	var stored AttributeMap
	if c.AttributeMap != nil {
		stored = c.AttributeMap.V
	}

	return AttributeMap{
		Email:  cmp.Or(strings.TrimSpace(stored.Email), "http://schemas.xmlsoap.org/ws/2005/05/identity/claims/emailaddress"),
		Name:   cmp.Or(strings.TrimSpace(stored.Name), "http://schemas.xmlsoap.org/ws/2005/05/identity/claims/name"),
		Groups: cmp.Or(strings.TrimSpace(stored.Groups), "http://schemas.microsoft.com/ws/2008/06/identity/claims/groups"),
		Others: stored.Others,
	}
}

func (c *SsoConnection) ClockSkew() time.Duration {
	return time.Duration(max(0, min(MaxClockSkew, c.ClockSkewS))) * time.Second
}

// Role is what the groups of a person give. The highest one wins, so that it does not
// depend on any order, and no group gives the ownership.
func (c *SsoConnection) Role(groups []string) Role {
	key := func(group string) string { return strings.ToLower(strings.TrimSpace(group)) }
	roles := map[string]Role{}
	if c.GroupRoleMap != nil {
		for group, role := range c.GroupRoleMap.V {
			if slices.Contains(Assignable, role) && !roles[key(group)].Includes(role) {
				roles[key(group)] = role
			}
		}
	}
	var best Role
	for _, group := range groups {
		if role := roles[key(group)]; role != "" && !best.Includes(role) {
			best = role
		}
	}
	if best == "" && slices.Contains(Assignable, c.DefaultRole) {
		best = c.DefaultRole
	}

	return cmp.Or(best, Viewer)
}

// Addresses are where this server answers for one connection. The id is in them because
// an answer that the provider sends by itself says nothing else about the organization.
type Addresses struct {
	EntityID string `json:"entityId"`
	ACS      string `json:"acsUrl"`
	Metadata string `json:"metadataUrl"`
	Login    string `json:"loginUrl"`
	Logout   string `json:"logoutUrl"`
}

func (c *SsoConnection) Addresses(server string) Addresses {
	root := server + "/api/v1/auth/saml/" + c.ULID

	return Addresses{EntityID: root + "/metadata", ACS: root + "/acs", Metadata: root + "/metadata", Login: root + "/login", Logout: root + "/logout"}
}

// CertificateSummary tells which key is trusted.
type CertificateSummary struct {
	Fingerprint string  `json:"fingerprint"`
	NotAfter    *string `json:"notAfter"`
	Subject     string  `json:"subject"`
}

func summarize(certificate *x509.Certificate) CertificateSummary {
	var fingerprint strings.Builder
	for _, b := range sha256.Sum256(certificate.Raw) {
		fmt.Fprintf(&fingerprint, "%02X:", b)
	}

	return CertificateSummary{fingerprint.String(), api.Time(&certificate.NotAfter), subject(certificate)}
}

// subject writes who a certificate is of as openssl does, which is what people compare.
func subject(certificate *x509.Certificate) string {
	var names pkix.RDNSequence
	if _, err := asn1.Unmarshal(certificate.RawSubject, &names); err != nil {
		return ""
	}
	short := map[string]string{
		"2.5.4.3": "CN", "2.5.4.6": "C", "2.5.4.7": "L", "2.5.4.8": "ST", "2.5.4.10": "O", "2.5.4.11": "OU",
		"1.2.840.113549.1.9.1": "emailAddress",
	}
	var all strings.Builder
	for _, set := range names {
		for _, name := range set {
			fmt.Fprintf(&all, "/%s=%v", cmp.Or(short[name.Type.String()], name.Type.String()), name.Value)
		}
	}

	return all.String()
}

// SsoConnectionSummary is what the settings show. The private key is not in it.
type SsoConnectionSummary struct {
	ULID                 string               `json:"ulid"`
	Enabled              bool                 `json:"enabled"`
	Usable               bool                 `json:"usable"`
	IDPEntityID          *string              `json:"idpEntityId"`
	IDPSSOURL            *string              `json:"idpSsoUrl"`
	IDPSLOURL            *string              `json:"idpSloUrl"`
	Certificates         []CertificateSummary `json:"certificates"`
	NameIDFormat         string               `json:"nameIdFormat"`
	RequestBinding       string               `json:"requestBinding"`
	WantAssertionsSigned bool                 `json:"wantAssertionsSigned"`
	WantResponseSigned   bool                 `json:"wantResponseSigned"`
	SignAuthnRequests    bool                 `json:"signAuthnRequests"`
	HasSPKeypair         bool                 `json:"hasSpKeypair"`
	AllowIDPInitiated    bool                 `json:"allowIdpInitiated"`
	ClockSkewS           int64                `json:"clockSkewS"`
	JITProvisioning      bool                 `json:"jitProvisioning"`
	AttributeMap         AttributeMap         `json:"attributeMap"`
	GroupRoleMap         map[string]Role      `json:"groupRoleMap"`
	DefaultRole          Role                 `json:"defaultRole"`
	LastLoginAt          *string              `json:"lastLoginAt"`
	SP                   ServiceSummary       `json:"sp"`
	SCIM                 struct {
		BaseURL string `json:"baseUrl"`
	} `json:"scim"`
}

// ServiceSummary is what goes in the provider.
type ServiceSummary struct {
	Addresses
	Certificate *string `json:"certificate"`
}

func (c *SsoConnection) Summary(server string) SsoConnectionSummary {
	shown := SsoConnectionSummary{
		ULID: c.ULID, Enabled: c.Enabled, Usable: c.Usable(),
		IDPEntityID: c.IDPEntityID, IDPSSOURL: c.IDPSSOURL, IDPSLOURL: c.IDPSLOURL,
		Certificates: []CertificateSummary{}, NameIDFormat: c.NameIDFormat, RequestBinding: c.RequestBinding,
		WantAssertionsSigned: c.WantAssertionsSigned, WantResponseSigned: c.WantResponseSigned,
		SignAuthnRequests: c.SignAuthnRequests, HasSPKeypair: value(c.SPCertificate) != "", AllowIDPInitiated: c.AllowIDPInitiated,
		ClockSkewS: int64(c.ClockSkew().Seconds()), JITProvisioning: c.JITProvisioning,
		AttributeMap: c.Attributes(), GroupRoleMap: map[string]Role{}, DefaultRole: c.Role(nil),
		LastLoginAt: api.Time(c.LastLoginAt), SP: ServiceSummary{c.Addresses(server), c.SPCertificate},
	}
	for _, certificate := range c.Certificates() {
		shown.Certificates = append(shown.Certificates, summarize(certificate))
	}
	if c.GroupRoleMap != nil {
		maps.Copy(shown.GroupRoleMap, c.GroupRoleMap.V)
	}
	shown.SCIM.BaseURL = server + "/scim/v2"

	return shown
}
