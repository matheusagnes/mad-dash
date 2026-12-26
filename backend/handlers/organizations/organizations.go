package organizations

import (
	"regexp"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/access"
	"app/api"
	"app/content"
	"app/customers"
	"app/engine/locale"
	"app/engine/timezone"
	"app/input"
	"app/models"
	"app/permissions"
	"app/tenant"
)

// hexColor is the one form that every place that draws a chart reads.
var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func Show(r *web.Request) *web.Response {
	m, err := access.Memberships(r.User[models.User]()).WhereEq("organization_id", tenant.Organization(r).ID).First(r)
	if err != nil {
		return web.Fail(err)
	}

	return door(r, &m)
}

func door(r *web.Request, m *models.Membership) *web.Response {
	shown, _, err := customers.Door(r, m)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown)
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

	return door(r, chosen)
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
		input.F("palette", "sometimes|nullable|array|max:6"),
		input.F("formats", "sometimes|nullable|array"),
		input.F("formats.firstWeekday", "nullable|integer|min:0|max:6"),
		input.F("formats.dates", "nullable|string", input.In(locale.DateFormats...)),
		input.F("formats.numbers", "nullable|string", input.In(locale.NumberFormats...)),
		input.F("palette.*", "string", input.Matching(hexColor.MatchString)),
		input.F("homeDashboardUlid", "sometimes|nullable|string|max:26"),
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
	if data.Has("palette") {
		if err := organization.Paint(data.Strings("palette")); err != nil {
			return web.Fail(err)
		}
	}
	if data.Has("formats") {
		formats := locale.Formats{Dates: data.String("formats.dates"), Numbers: data.String("formats.numbers")}
		if day := data.IntOrNil("formats.firstWeekday"); day != nil {
			formats.FirstWeekday = new(int(*day))
		}
		if err := organization.Format(formats); err != nil {
			return web.Fail(err)
		}
	}
	if data.Has("homeDashboardUlid") {
		ulid := data.String("homeDashboardUlid")
		// The one that is there already stays, for who changes something else and does not see it.
		if ulid != "" && ulid != organization.HomePage() {
			may, err := permissions.Of(r)
			if err != nil {
				return web.Fail(err)
			}
			if _, err := content.Find[models.Dashboard](r, may, ulid); err != nil {
				return web.Fail(err)
			}
		}
		if err := organization.OpenWith(ulid); err != nil {
			return web.Fail(err)
		}
	}
	if err := model.Save(r, &organization); err != nil {
		return web.Fail(err)
	}

	return api.OK(organization.Summary())
}
