package access

import (
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/web"

	"app/api"
	"app/factors"
	"app/models"
	"app/services"
	"app/tenant"
)

var refusals = map[string]string{
	api.AuthNetworkRefused:       "This organization does not open from this network.",
	api.AuthOutsideHours:         "This organization is closed at this hour.",
	api.AuthSSORequired:          "This organization asks its people to sign in with single sign-on.",
	api.AuthSecondFactorRequired: "This organization asks for a second factor. Turn yours on.",
}

// enters applies the rules that an organization has for whoever is a member.
func enters(r *web.Request, user *models.User, m *models.Membership) error {
	code, err := Refusal(r, user, m)
	if code != "" {
		return api.Fail(http.StatusForbidden, code, refusals[code])
	}

	return err
}

// Refusal is which rule of the organization keeps a member out now, or "".
func Refusal(r *web.Request, user *models.User, m *models.Membership) (string, error) {
	organization, owner := m.Organization, m.Role == models.Owner
	if organization.SpaceOf != nil {
		first, err := tenant.Unscoped[models.Membership]("whoever enters a space enters the organization that it is of").
			WhereEq("organization_id", *organization.SpaceOf).WhereEq("user_id", user.ID).With("organization").First(r)
		if err != nil {
			return "", err
		}
		if code, err := Refusal(r, user, &first); code != "" || err != nil {
			return code, err
		}
	}
	if !organization.OpensFrom(r.IP()) {
		return api.AuthNetworkRefused, nil
	}
	// Owners are who corrects the next two when they are wrong. A key works for a system,
	// also at night.
	if !owner && !user.Service {
		open, err := organization.OpenAt(date.Now(r))
		if err != nil {
			return "", err
		}
		if !open {
			return api.AuthOutsideHours, nil
		}
	}
	// The people of a customer have no account at the provider of the organization.
	if !owner && !m.External && organization.RefusesPasswords && Personal(user.Method) {
		// Without another way in, nobody but the owners could enter.
		other, err := SignOn(r, organization)
		if err != nil {
			return "", err
		}
		if other {
			return api.AuthSSORequired, nil
		}
	}
	missing, err := factors.Missing(r, user, organization)
	if missing {
		return api.AuthSecondFactorRequired, nil
	}

	return "", err
}

// Personal is about the ways in that the company of the person does not control.
func Personal(method models.Method) bool {
	switch method {
	case models.ByPassword, models.ByGoogle, models.ByMicrosoft, models.ByGitHub, models.ByPasskey:
		return true
	}

	return false
}

// SignOn tells whether the people of an organization have a way in that is not a password of
// here: its own identity provider, or the one or the directory of the installation.
func SignOn(r *web.Request, organization *models.Organization) (bool, error) {
	in := services.From(r)
	if in.OIDC.Enabled() || in.LDAP.Enabled() && in.LDAP.Organization() == organization.Slug {
		return true, nil
	}
	connections, err := tenant.Unscoped[models.SsoConnection]("the organization is not entered yet").
		WhereEq("organization_id", organization.ID).WhereEq("enabled", true).Get(r)
	for i := range connections {
		if connections[i].Usable() {
			return true, nil
		}
	}

	return false, err
}
