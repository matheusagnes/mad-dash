// Package exports answers about the files with all the rows of a table.
package exports

import (
	"cmp"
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
	found, err := exports.Member(r).Files(r).OrderByDesc("id").Limit(50).Get(r)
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
		input.F("locale", "sometimes|nullable|string", input.In(Locales...)),
		input.F("dash", "sometimes|nullable|string|max:26"),
		input.F("mode", "sometimes|nullable|string", input.In("draft")),
		input.F("params", "sometimes|nullable"),
		input.F("filters", "sometimes|nullable"),
		input.F("reading", "sometimes|nullable"),
		input.F("document", "sometimes|nullable|string|max:26"),
	)
	if err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	var locale *string
	if raw, _ := data.Get("raw"); raw != true || exports.IsForPeople(data.String("format")) {
		locale = Reader(r, data)
	}
	export, err := exports.Ask(r, may, r.PathValue("ulid"), data, data.String("format"), locale)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(export.Summary()).WithStatus(http.StatusAccepted)
}

// StoreBoard asks for a whole dashboard in PDF, or as a workbook with a sheet for each card, with
// the filters and the order of the tables as the person has them.
func StoreBoard(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("format", "sometimes|nullable|string", input.In(exports.BoardFormats...)), // pdf when it is left out
		input.F("locale", "sometimes|nullable|string", input.In(Locales...)),
		input.F("mode", "sometimes|nullable|string", input.In("draft")),
		input.F("params", "sometimes|nullable"),
		input.F("filters", "sometimes|nullable"),
		input.F("sorts", "sometimes|nullable"),
	)
	if err != nil {
		return web.Fail(err)
	}
	export, err := exports.AskBoard(r, exports.Member(r), r.PathValue("ulid"), data, cmp.Or(data.String("format"), string(sheet.PDF)), *Reader(r, data))
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(export.Summary()).WithStatus(http.StatusAccepted)
}

// Locales are the languages that a file is written in.
var Locales = models.Locales

// Reader is the language of a file: the one that was asked for, or the one of the organization.
func Reader(r *web.Request, data input.Data) *string {
	if locale := data.StringOrNil("locale"); locale != nil {
		return locale
	}
	if locale := tenant.Organization(r).Locale(); locale != nil {
		return locale
	}

	return new("en")
}

// Show tells how far an export is.
func Show(r *web.Request) *web.Response {
	export, err := exports.Member(r).Find(r, r.PathValue("ulid"))
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(export.Summary())
}

func File(r *web.Request) *web.Response {
	path, name, err := exports.Member(r).File(r, r.PathValue("ulid"))
	if err != nil {
		return web.Fail(err)
	}

	return web.Download(path, name).WithHeader("Cache-Control", "private, no-store")
}

// Destroy deletes the file, or stops one that is being made.
func Destroy(r *web.Request) *web.Response {
	export, err := exports.Member(r).Find(r, r.PathValue("ulid"))
	if err != nil {
		return web.Fail(err)
	}
	if err := exports.Delete(r, export); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}
