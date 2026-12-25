package models

import (
	"cmp"
	"context"
	"crypto/x509"
	"encoding/base64"
	"slices"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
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
		if certificate, err := ParseCertificate(stored); err == nil {
			found = append(found, certificate)
		}
	}

	return found
}

// ParseCertificate reads PEM, or only what is inside of it, as metadata has it.
func ParseCertificate(text string) (*x509.Certificate, error) {
	for _, line := range []string{"-----BEGIN CERTIFICATE-----", "-----END CERTIFICATE-----"} {
		text = strings.ReplaceAll(text, line, "")
	}
	der, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(text), ""))
	if err != nil {
		return nil, err
	}

	return x509.ParseCertificate(der)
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
}

func (c *SsoConnection) Addresses(server string) Addresses {
	root := server + "/api/v1/auth/saml/" + c.ULID

	return Addresses{EntityID: root + "/metadata", ACS: root + "/acs", Metadata: root + "/metadata", Login: root + "/login"}
}
