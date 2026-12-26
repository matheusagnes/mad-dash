package outside

import (
	"net/http"

	"go.laravel.com/web"

	"app/api"
	"app/engine/sheet"
	"app/exports"
	files "app/handlers/exports"
	"app/input"
	"app/models"
	"app/outside"
)

// file is what a visitor hears of the PDF that they asked for.
type file struct {
	ULID   string  `json:"ulid"`
	Name   string  `json:"name"`
	Status string  `json:"status"`
	Rows   int     `json:"rows"` // the cards that are drawn
	Total  *int    `json:"total"`
	Error  *string `json:"error"`
}

func shownFile(export *models.Export) *web.Response {
	return api.OK(file{export.ULID, export.Title, export.Status, export.RowCount, export.Total, export.Error})
}

// StoreFile asks for the dashboard in PDF, with the filters as the visitor has them. Whoever
// asks for the same at the same time gets the same file.
func StoreFile(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("locale", "sometimes|nullable|string", input.In(files.Locales...)),
		input.F("params", "sometimes|nullable"),
		input.F("filters", "sometimes|nullable"),
		input.F("sorts", "sometimes|nullable"),
	)
	if err != nil {
		return web.Fail(err)
	}
	visit := outside.Of(r)
	export, err := exports.AskBoard(r, exports.Visitor(visit), visit.Dashboard.ULID, data, string(sheet.PDF), *files.Reader(r, data))
	if err != nil {
		return web.Fail(err)
	}

	return shownFile(export).WithStatus(http.StatusAccepted)
}

// ShowFile tells how far it is.
func ShowFile(r *web.Request) *web.Response {
	export, err := exports.Visitor(outside.Of(r)).Find(r, r.PathValue("ulid"))
	if err != nil {
		return web.Fail(err)
	}

	return shownFile(export)
}

// File sends it.
func File(r *web.Request) *web.Response {
	path, name, err := exports.Visitor(outside.Of(r)).File(r, r.PathValue("ulid"))
	if err != nil {
		return web.Fail(err)
	}

	return web.Download(path, name).WithHeader("Cache-Control", "private, no-store")
}
