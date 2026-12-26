package sso

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/attributes"
	"app/audit"
	"app/directory"
	"app/engine/ordered"
	"app/input"
	"app/models"
	"app/saml"
	"app/services"
	"app/tenant"
)

func ShowConnection(r *web.Request) *web.Response {
	connection, err := directory.Connection(r)
	if err != nil {
		return web.Fail(err)
	}
	server := services.From(r).Settings.URL
	var shown *models.SsoConnectionSummary
	if connection.ID != 0 {
		shown = new(connection.Summary(server))
	}

	// The addresses are pasted in the provider before there is anything to save here.
	return api.OK(struct {
		Connection *models.SsoConnectionSummary `json:"connection"`
		URLs       map[string]string            `json:"urls"`
		OIDC       map[string]bool              `json:"oidc"`
	}{shown, map[string]string{"scimBaseUrl": server + "/scim/v2", "appUrl": server}, map[string]bool{"enabled": services.From(r).OIDC.Enabled()}})
}

// Browsers are sent to these addresses, so they cannot be a script.
var address = input.Matching(func(text string) bool {
	to, err := url.Parse(text)

	return err == nil && (to.Scheme == "https" || to.Scheme == "http") && to.Host != ""
})

func UpdateConnection(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	roles := make([]string, len(models.Assignable))
	for i, role := range models.Assignable {
		roles[i] = string(role)
	}
	data, err = data.Validate(r,
		input.F("enabled", "sometimes|boolean"),
		input.F("idpEntityId", "sometimes|nullable|string|max:255"),
		input.F("idpSsoUrl", "sometimes|nullable|string|max:2000", address),
		input.F("idpSloUrl", "sometimes|nullable|string|max:2000", address),
		input.F("certificates", "sometimes|array|max:5"),
		input.F("certificates.*", "string|max:20000"),
		input.F("nameIdFormat", "sometimes|string|max:160"),
		input.F("requestBinding", "sometimes", input.In("redirect", "post")),
		input.F("wantAssertionsSigned", "sometimes|boolean"),
		input.F("wantResponseSigned", "sometimes|boolean"),
		input.F("signAuthnRequests", "sometimes|boolean"),
		input.F("allowIdpInitiated", "sometimes|boolean"),
		input.F("clockSkewS", "sometimes|integer|min:0|max:300"),
		input.F("jitProvisioning", "sometimes|boolean"),
		input.F("attributeMap", "sometimes|array"),
		input.F("attributeMap.email", "sometimes|nullable|string|max:255"),
		input.F("attributeMap.name", "sometimes|nullable|string|max:255"),
		input.F("attributeMap.groups", "sometimes|nullable|string|max:255"),
		input.F("attributeMap.others", "sometimes|nullable|array|max:"+strconv.Itoa(attributes.Most)),
		input.F("attributeMap.others.*", "required|string|max:255"),
		input.F("groupRoleMap", "sometimes|array|max:100"),
		input.F("defaultRole", "sometimes", input.In(roles...)),
	)
	if err != nil {
		return web.Fail(err)
	}
	// The names of the groups are not paths: many have a dot.
	sent, _ := data.Get("groupRoleMap")
	given := map[string]models.Role{}
	for group, value := range ordered.Entries(sent) {
		given[group] = models.Role(input.Text(value))
		if !slices.Contains(models.Assignable, given[group]) {
			return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The request payload is invalid.",
				map[string][]string{"groupRoleMap." + group: {"in:" + strings.Join(roles, ",")}}))
		}
	}
	others := map[string]string{}
	for name, theirs := range data.Map("attributeMap.others") {
		if !attributes.IsName(name) {
			return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The request payload is invalid.",
				map[string][]string{"attributeMap.others": {"regex"}}))
		}
		others[name] = input.Text(theirs)
	}
	var certificates []string
	for _, text := range data.Strings("certificates") {
		certificate, err := saml.ParseCertificate(text)
		if err != nil {
			return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "A certificate could not be read.",
				map[string][]string{"certificates": {"invalid"}}))
		}
		if body := base64.StdEncoding.EncodeToString(certificate.Raw); !slices.Contains(certificates, body) {
			certificates = append(certificates, body)
		}
	}

	return change(r, func(ctx context.Context, c *models.SsoConnection) error {
		for field, into := range map[string]*bool{
			"enabled": &c.Enabled, "wantAssertionsSigned": &c.WantAssertionsSigned, "wantResponseSigned": &c.WantResponseSigned,
			"signAuthnRequests": &c.SignAuthnRequests, "allowIdpInitiated": &c.AllowIDPInitiated, "jitProvisioning": &c.JITProvisioning,
		} {
			if data.Has(field) {
				*into = data.Bool(field)
			}
		}
		for field, into := range map[string]**string{"idpEntityId": &c.IDPEntityID, "idpSsoUrl": &c.IDPSSOURL, "idpSloUrl": &c.IDPSLOURL} {
			if data.Has(field) {
				*into = data.StringOrNil(field)
			}
		}
		for field, into := range map[string]*string{"nameIdFormat": &c.NameIDFormat, "requestBinding": &c.RequestBinding} {
			if data.Has(field) {
				*into = data.String(field)
			}
		}
		if data.Has("defaultRole") {
			c.DefaultRole = models.Role(data.String("defaultRole"))
		}
		if skew := data.IntOrNil("clockSkewS"); skew != nil {
			c.ClockSkewS = *skew
		}
		if data.Has("certificates") {
			c.IDPCertificates = &db.JSON[[]string]{V: certificates}
		}
		if data.Has("attributeMap") {
			names := models.AttributeMap{
				Email: data.String("attributeMap.email"), Name: data.String("attributeMap.name"), Groups: data.String("attributeMap.groups"),
				Others: c.Attributes().Others,
			}
			if data.Has("attributeMap.others") {
				names.Others = others
			}
			c.AttributeMap = &db.JSON[models.AttributeMap]{V: names}
		}
		if data.Has("groupRoleMap") {
			c.GroupRoleMap = &db.JSON[map[string]models.Role]{V: given}
		}

		return nil
	})
}

// change saves the connection of the organization, which is made the first time, and
// gives people the roles that their groups mean now.
func change(r *web.Request, edit func(ctx context.Context, c *models.SsoConnection) error) *web.Response {
	saved, err := directory.Change(r, func(ctx context.Context) (models.SsoConnection, error) {
		connection, err := directory.Connection(ctx)
		if err != nil {
			return connection, err
		}
		isNew := connection.ID == 0
		if isNew {
			connection = models.NewSsoConnection()
		}
		if err := edit(ctx, &connection); err != nil {
			return connection, err
		}
		if isNew {
			err = tenant.Create(ctx, &connection)
		} else {
			err = model.Save(ctx, &connection)
		}
		if err != nil {
			return connection, err
		}
		if err := directory.ApplyMap(ctx); err != nil {
			return connection, err
		}
		if err := audit.Record(ctx, models.SignOnChanged, audit.OfOrganization(ctx), audit.Details{"enabled": connection.Enabled}); err != nil {
			return connection, err
		}

		return directory.Connection(ctx)
	})
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(saved.Summary(services.From(r).Settings.URL))
}

// ReadMetadata fills the form with what the document of a provider says.
func ReadMetadata(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("metadata", "required|string|max:1048576"))
	if err != nil {
		return web.Fail(err)
	}
	provider, err := saml.ReadMetadata(data.String("metadata"))
	if err != nil {
		return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.SSOMetadataInvalid, err.Error()))
	}
	certificates := make([]string, len(provider.Certificates))
	for i, certificate := range provider.Certificates {
		certificates[i] = base64.StdEncoding.EncodeToString(certificate.Raw)
	}
	orNil := func(text string) *string {
		if text == "" {
			return nil
		}

		return &text
	}

	return api.OK(struct {
		IDPEntityID  *string  `json:"idpEntityId"`
		IDPSSOURL    *string  `json:"idpSsoUrl"`
		IDPSLOURL    *string  `json:"idpSloUrl"`
		Certificates []string `json:"certificates"`
		NameIDFormat *string  `json:"nameIdFormat"`
	}{orNil(provider.EntityID), orNil(provider.SSOURL), orNil(provider.SLOURL), certificates, orNil(provider.NameIDFormat)})
}

// RenewKeys makes a key that never leaves the server. The provider has to receive the new
// certificate.
func RenewKeys(r *web.Request) *web.Response {
	server, err := url.Parse(services.From(r).Settings.URL)
	if err != nil {
		return web.Fail(err)
	}
	certificate, key, err := saml.NewKeys(server.Hostname(), tenant.Organization(r).Name, date.Now(r))
	if err != nil {
		return web.Fail(err)
	}
	sealed, err := crypt.EncryptString(r, key)
	if err != nil {
		return web.Fail(err)
	}

	return change(r, func(_ context.Context, c *models.SsoConnection) error {
		c.SPCertificate, c.SPPrivateKey = &certificate, &sealed

		return nil
	})
}

type check struct {
	Key    string  `json:"key"`
	OK     bool    `json:"ok"`
	Detail *string `json:"detail"`
}

type probe struct {
	OK             bool         `json:"ok"`
	Message        *string      `json:"message"`
	Email          *string      `json:"email"`
	Groups         []string     `json:"groups"`
	Role           *models.Role `json:"role"`
	SignedElements []string     `json:"signedElements"`
}

// TestConnection looks for what is wrong in the settings and, when it gets an answer of
// the provider, tells why it would be refused. Only administrators are told.
func TestConnection(r *web.Request) *web.Response {
	connection, err := directory.Connection(r)
	if err != nil {
		return web.Fail(err)
	}
	if connection.ID == 0 {
		return web.Fail(api.Fail(http.StatusNotFound, api.SSODisabled, "No SAML connection is configured."))
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("samlResponse", "sometimes|nullable|string|max:1048576"))
	if err != nil {
		return web.Fail(err)
	}
	server := services.From(r).Settings.URL
	var tried *probe
	if response := data.String("samlResponse"); response != "" {
		trust, err := connection.Trust(r, server)
		if err != nil {
			return web.Fail(err)
		}
		tried = try(&connection, trust, response, date.Now(r))
	}

	return api.OK(struct {
		Checks []check `json:"checks"`
		Probe  *probe  `json:"probe"`
	}{diagnose(&connection, server, date.Now(r)), tried})
}

func try(connection *models.SsoConnection, trust saml.Trust, response string, now time.Time) *probe {
	// An answer that was copied is for a request that is long gone.
	said, err := trust.Read(response, func(string) error { return nil }, now)
	if err != nil {
		return &probe{Message: new(err.Error()), Groups: []string{}, SignedElements: []string{}}
	}
	attributes := connection.Attributes()
	person := directory.PersonOf(said, attributes)
	tried := &probe{OK: true, Groups: said.Values(attributes.Groups), SignedElements: said.Signed}
	if tried.Groups == nil {
		tried.Groups = []string{}
	}
	tried.Role = new(connection.Role(tried.Groups))
	if person.Email == "" {
		tried.OK, tried.Message = false, new("the assertion has no email address")
	} else {
		tried.Email = &person.Email
	}

	return tried
}

func diagnose(c *models.SsoConnection, server string, now time.Time) []check {
	secure := func(address string) bool { return strings.HasPrefix(address, "https://") }
	entity, ssoURL := "", ""
	if c.IDPEntityID != nil {
		entity = strings.TrimSpace(*c.IDPEntityID)
	}
	if c.IDPSSOURL != nil {
		ssoURL = strings.TrimSpace(*c.IDPSSOURL)
	}
	var insecure, validity *string
	if ssoURL != "" && !secure(ssoURL) {
		insecure = new("insecure")
	}
	certificates := c.Certificates()
	valid := 0
	for _, certificate := range certificates {
		if now.Before(certificate.NotAfter) {
			valid++
		}
	}
	if valid < len(certificates) {
		validity = new("someExpired")
	}
	if slices.ContainsFunc(certificates, func(certificate *x509.Certificate) bool {
		return now.Before(certificate.NotAfter) && certificate.NotAfter.Before(now.AddDate(0, 0, 30))
	}) {
		validity = new("expiringSoon")
	}

	return []check{
		{"entityId", entity != "", nil},
		{"ssoUrl", secure(ssoURL), insecure},
		{"certificate", len(certificates) > 0, nil},
		{"certificateValidity", valid > 0, validity},
		{"signaturePolicy", c.WantAssertionsSigned || c.WantResponseSigned, nil},
		{"appUrl", secure(server), new("appUrl")},
		{"spKeypair", !c.SignAuthnRequests || c.SPPrivateKey != nil, nil},
	}
}
