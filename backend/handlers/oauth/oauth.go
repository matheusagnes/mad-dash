// Package oauth has the addresses that a program and the studio use to connect one to the
// account of a person.
package oauth

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"go.laravel.com/web"

	"app/access"
	"app/api"
	"app/audit"
	"app/input"
	"app/models"
	"app/oauth"
	"app/services"
	"app/tenant"
	"app/tools"
)

// The addresses that programs call, which the metadata tells them.
const (
	ServerMetadata = "/.well-known/oauth-authorization-server"
	RegisterPath   = "/oauth/register"
	TokenPath      = "/oauth/token"
	RevokePath     = "/oauth/revoke"
	// consent is the page of the studio where the person agrees.
	consent = "/conectar"
)

func resource(ctx context.Context) string { return oauth.Issuer(ctx) + access.AgentsPath }

// Resource says who gives the tokens for MCP.
func Resource(r *web.Request) *web.Response {
	return web.JSON(struct {
		Resource string        `json:"resource"`
		Servers  []string      `json:"authorization_servers"`
		Scopes   []tools.Scope `json:"scopes_supported"`
		Methods  []string      `json:"bearer_methods_supported"`
		Name     string        `json:"resource_name"`
	}{resource(r), []string{oauth.Issuer(r)}, tools.Scopes, []string{"header"}, "mad-dash"})
}

// Server says how to get a token.
func Server(r *web.Request) *web.Response {
	issuer := oauth.Issuer(r)

	return web.JSON(struct {
		Issuer     string        `json:"issuer"`
		Authorize  string        `json:"authorization_endpoint"`
		Token      string        `json:"token_endpoint"`
		Register   string        `json:"registration_endpoint"`
		Revoke     string        `json:"revocation_endpoint"`
		Scopes     []tools.Scope `json:"scopes_supported"`
		Responses  []string      `json:"response_types_supported"`
		Grants     []string      `json:"grant_types_supported"`
		Methods    []string      `json:"token_endpoint_auth_methods_supported"`
		Revoking   []string      `json:"revocation_endpoint_auth_methods_supported"`
		Challenges []string      `json:"code_challenge_methods_supported"`
		Names      bool          `json:"authorization_response_iss_parameter_supported"`
	}{
		issuer, services.From(r).Settings.StudioURL + consent, issuer + TokenPath, issuer + RegisterPath, issuer + RevokePath, tools.Scopes,
		[]string{"code"}, []string{"authorization_code", "refresh_token"}, []string{"none"}, []string{"none"}, []string{"S256"}, true,
	})
}

const longestName = 80

// Register makes a program known.
func Register(r *web.Request) *web.Response {
	sent, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	name := strings.TrimSpace(sent.String("client_name"))
	if name == "" || !input.OneLine(name) {
		name = "MCP"
	}
	if letters := []rune(name); len(letters) > longestName {
		name = string(letters[:longestName])
	}
	client, err := oauth.Register(r, name, sent.Strings("redirect_uris"))
	if err != nil {
		return fail(err)
	}

	return private(struct {
		ID        string   `json:"client_id"`
		IssuedAt  int64    `json:"client_id_issued_at"`
		Name      string   `json:"client_name"`
		Addresses []string `json:"redirect_uris"`
		Grants    []string `json:"grant_types"`
		Responses []string `json:"response_types"`
		Method    string   `json:"token_endpoint_auth_method"`
	}{
		client.ULID, client.CreatedAt.Unix(), client.Name, client.RedirectURIs.V,
		[]string{"authorization_code", "refresh_token"}, []string{"code"}, "none",
	}).WithStatus(http.StatusCreated)
}

// Token changes a code, or the secret to renew, for a token.
func Token(r *web.Request) *web.Response {
	sent, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if given := sent.String("resource"); given != "" && !oauth.Same(given, resource(r)) {
		return fail(&oauth.Error{Code: "invalid_target", Description: "This server only gives tokens for its own MCP address."})
	}
	var tokens *oauth.Tokens
	switch client := sent.String("client_id"); sent.String("grant_type") {
	case "authorization_code":
		tokens, err = oauth.Exchange(r, client, sent.String("code"), sent.String("redirect_uri"), sent.String("code_verifier"))
	case "refresh_token":
		tokens, err = oauth.Renew(r, client, sent.String("refresh_token"))
	default:
		err = &oauth.Error{Code: "unsupported_grant_type", Description: "Send authorization_code or refresh_token."}
	}
	if err != nil {
		return fail(err)
	}

	return private(struct {
		Access  string `json:"access_token"`
		Type    string `json:"token_type"`
		Lasts   int64  `json:"expires_in"`
		Renewal string `json:"refresh_token"`
		Scope   string `json:"scope"`
	}{tokens.Access, "Bearer", int64(tokens.Lasts.Seconds()), tokens.Renewal, strings.Join(tokens.Scopes, " ")})
}

// Revoke ends a connection, when the program is taken out.
func Revoke(r *web.Request) *web.Response {
	sent, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := oauth.Revoke(r, sent.String("token")); err != nil {
		return fail(err)
	}

	return private(struct{}{})
}

func private(value any) *web.Response { return web.JSON(value).WithHeader("Cache-Control", "no-store") }

// fail answers with the errors of the protocol, which are not the ones of the API.
func fail(err error) *web.Response {
	refused, ok := errors.AsType[*oauth.Error](err)
	if !ok {
		return web.Fail(err)
	}
	status := http.StatusBadRequest
	if refused.Code == "invalid_client" {
		status = http.StatusUnauthorized
	}

	return private(map[string]string{"error": refused.Code, "error_description": refused.Description}).WithStatus(status)
}

// asked reads what the program wrote in the address of the page, which sends it along.
func asked(r *web.Request) (input.Data, oauth.Asked, *models.OAuthClient, error) {
	data, err := input.Read(r)
	if err != nil {
		return data, oauth.Asked{}, nil, err
	}
	wants := oauth.Asked{
		ClientID: data.String("client_id"), RedirectURI: data.String("redirect_uri"), ResponseType: data.String("response_type"),
		Challenge: data.String("code_challenge"), Method: data.String("code_challenge_method"), Resource: data.String("resource"),
	}
	client, err := wants.Client(r, resource(r))
	if refused, ok := errors.AsType[*oauth.Error](err); ok {
		err = api.Fail(http.StatusUnprocessableEntity, api.ConnectionInvalid, refused.Description, map[string]string{"reason": refused.Code})
	}

	return data, wants, client, err
}

// connects tells whether the person may connect programs here.
func connects(r *web.Request) bool {
	m := models.Membership{Role: tenant.Role(r), External: tenant.External(r), Organization: tenant.Organization(r)}

	return m.ConnectsPrograms() && !services.From(r).Settings.Demo
}

// ShowRequest is what the person reads before they agree.
func ShowRequest(r *web.Request) *web.Response {
	data, wants, client, err := asked(r)
	if err != nil {
		return web.Fail(err)
	}
	type scope struct {
		Name  tools.Scope `json:"name"`
		Asked bool        `json:"asked"`
		// Tools are the ones that the role of the person has.
		Tools []string `json:"tools"`
	}
	chosen := strings.Fields(data.String("scope"))
	if len(chosen) == 0 {
		chosen = strings.Fields(access.FirstScopes)
	}
	scopes := make([]scope, 0, len(tools.Scopes))
	for _, name := range tools.Scopes {
		has := scope{name, slices.Contains(chosen, string(name)), []string{}}
		for i := range tools.All {
			if tool := &tools.All[i]; tool.Scope() == name && tenant.Role(r).Includes(tool.Minimum) {
				has.Tools = append(has.Tools, tool.Name)
			}
		}
		if len(has.Tools) > 0 {
			scopes = append(scopes, has)
		}
	}
	back, err := url.Parse(wants.RedirectURI)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(struct {
		Program string `json:"program"` // as it calls itself
		// GoesTo is who gets the answer, which the program cannot make up.
		GoesTo   string  `json:"goesTo"`
		Connects bool    `json:"connects"`
		Scopes   []scope `json:"scopes"`
	}{client.Name, back.Scheme + "://" + back.Host, connects(r), scopes})
}

// Answer stores what the person decided, and says where the browser goes.
func Answer(r *web.Request) *web.Response {
	data, wants, client, err := asked(r)
	if err != nil {
		return web.Fail(err)
	}
	all := make([]string, len(tools.Scopes))
	for i, scope := range tools.Scopes {
		all[i] = string(scope)
	}
	checked, err := data.Validate(r,
		input.F("agree", "required|boolean"),
		input.F("scopes", "sometimes|array"),
		input.F("scopes.*", "string|distinct", input.In(all...)),
		input.F("state", "sometimes|nullable|string|max:4000"),
	)
	if err != nil {
		return web.Fail(err)
	}
	answer := url.Values{"error": {"access_denied"}}
	if checked.Bool("agree") {
		if !connects(r) {
			return web.Fail(api.Fail(http.StatusForbidden, api.AuthForbidden, "An administrator has to let people connect programs in this organization."))
		}
		scopes := checked.Strings("scopes")
		if len(scopes) == 0 {
			scopes = []string{string(tools.ToRead)}
		}
		var code string
		err := audit.Change(r, models.KeyCreated, audit.Subject{Kind: audit.Key, Name: client.Name}, audit.Details{"type": "program", "scopes": scopes},
			func(ctx context.Context) (err error) {
				code, err = wants.Agree(ctx, client, scopes)

				return err
			})
		if err != nil {
			return web.Fail(err)
		}
		answer = url.Values{"code": {code}}
	}

	return api.OK(map[string]string{"goTo": oauth.Back(r, wants.RedirectURI, checked.String("state"), answer)})
}
