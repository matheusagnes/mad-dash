// Package exports answers about the files with all the rows of a table.
package exports

import (
	"net/http"

	"go.laravel.com/web"

	"app/api"
	"app/engine/sheet"
	"app/exports"
	"app/input"
	"app/models"
	"app/permissions"
	"app/tenant"
)

// Index has the exports of the person, the last one first.
func Index(r *web.Request) *web.Response {
	found, err := exports.Of(r).OrderByDesc("id").Limit(50).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	shown := make([]models.ExportSummary, len(found))
	for i := range found {
		shown[i] = found[i].Summary()
	}

	return api.OK(shown)
}

// Store asks for the file of a widget, as it is where the person sees it.
func Store(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("format", "required|string", input.In(exports.Formats...)),
		input.F("raw", "sometimes|boolean"),
		input.F("locale", "sometimes|nullable|string", input.In("pt-BR", "en", "es")),
		input.F("dash", "sometimes|nullable|string|max:26"),
		input.F("mode", "sometimes|nullable|string", input.In("draft")),
		input.F("params", "sometimes|nullable"),
		input.F("filters", "sometimes|nullable"),
		input.F("reading", "sometimes|nullable"),
	)
	if err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	var locale *string
	// Nobody reads a PDF but a person.
	if raw, _ := data.Get("raw"); raw != true || data.String("format") == string(sheet.PDF) {
		if locale = data.StringOrNil("locale"); locale == nil {
			locale = tenant.Organization(r).Locale()
		}
		if locale == nil {
			locale = new("en")
		}
	}
	export, err := exports.Ask(r, may, r.PathValue("ulid"), data, data.String("format"), locale)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(export.Summary()).WithStatus(http.StatusAccepted)
}

// Show tells how far an export is.
func Show(r *web.Request) *web.Response {
	export, err := exports.Find(r, r.PathValue("ulid"))
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(export.Summary())
}

func File(r *web.Request) *web.Response {
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	path, name, err := exports.File(r, may, r.PathValue("ulid"))
	if err != nil {
		return web.Fail(err)
	}

	return web.Download(path, name).WithHeader("Cache-Control", "private, no-store")
}

// Destroy deletes the file, or stops one that is being made.
func Destroy(r *web.Request) *web.Response {
	export, err := exports.Find(r, r.PathValue("ulid"))
	if err != nil {
		return web.Fail(err)
	}
	if err := exports.Delete(r, export); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}
