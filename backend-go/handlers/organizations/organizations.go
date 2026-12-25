package organizations

import (
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/access"
	"app/api"
	"app/engine/timezone"
	"app/input"
	"app/models"
	"app/tenant"
)

func Show(r *web.Request) *web.Response {
	return api.OK(tenant.Organization(r).Summary())
}

func Timezones(r *web.Request) *web.Response {
	return api.OK(timezone.Identifiers())
}

// Switch changes the organization the user enters by default.
func Switch(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("organization", "required|string"))
	if err != nil {
		return web.Fail(err)
	}

	user := r.User[models.User]()
	memberships, err := access.Memberships(user).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	chosen := access.Current(user, memberships, data.String("organization"))
	if chosen == nil {
		return web.Fail(api.NotFound())
	}
	if err := model.Update(r, user, db.Values{"current_organization_id": chosen.OrganizationID}); err != nil {
		return web.Fail(err)
	}

	return api.OK(chosen.Organization.Summary())
}

// Update does not touch the answers that were kept: the time zone is part of what they are
// kept by.
func Update(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("name", "sometimes|string|max:255"),
		input.F("timezone", "sometimes|nullable|string", input.In(timezone.Identifiers()...)),
		input.F("locale", "sometimes|nullable|string", input.In(models.Locales...)),
	)
	if err != nil {
		return web.Fail(err)
	}
	organization := *tenant.Organization(r)
	if data.Has("name") {
		organization.Name = data.String("name")
	}
	if data.Has("timezone") {
		organization.Timezone = data.StringOrNil("timezone")
	}
	if data.Has("locale") {
		if err := organization.Speak(data.StringOrNil("locale")); err != nil {
			return web.Fail(err)
		}
	}
	if err := model.Save(r, &organization); err != nil {
		return web.Fail(err)
	}

	return api.OK(organization.Summary())
}
