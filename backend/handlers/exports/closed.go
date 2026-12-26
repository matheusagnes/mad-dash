package exports

import (
	"go.laravel.com/web"

	"app/api"
	"app/content"
	"app/exports"
	"app/input"
	"app/models"
	"app/permissions"
)

type closed struct {
	ULID      string          `json:"ulid"`
	Name      string          `json:"name"`
	Format    string          `json:"format"`
	Rows      int             `json:"rows"`
	Bytes     int64           `json:"bytes"`
	Truncated bool            `json:"truncated"`
	Filters   []string        `json:"filters"`  // the ones that leave only some of the rows in it
	ClosedBy  *content.Person `json:"closedBy"` // nil after they left
	ClosedAt  *string         `json:"closedAt"`
}

// Close keeps the file of an export as it is.
func Close(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("name", "required|string|max:200")); err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	report, err := exports.Close(r, may, r.PathValue("ulid"), data.String("name"))
	if err != nil {
		return web.Fail(err)
	}

	return api.Created(present(report))
}

// IndexClosed has the closed reports of a widget.
func IndexClosed(r *web.Request) *web.Response {
	may, widget, err := widgetOf(r)
	if err != nil {
		return web.Fail(err)
	}
	found, err := exports.Closed(r, may, widget)
	if err != nil {
		return web.Fail(err)
	}
	shown := make([]closed, len(found))
	for i := range found {
		shown[i] = present(&found[i])
	}

	return api.OK(struct {
		Reports  []closed `json:"reports"`
		MayClose bool     `json:"mayClose"`
	}{shown, exports.MayClose(r, may, widget)})
}

func FileClosed(r *web.Request) *web.Response {
	may, widget, err := widgetOf(r)
	if err != nil {
		return web.Fail(err)
	}
	report, err := exports.FindClosed(r, may, widget, r.PathValue("report"))
	if err != nil {
		return web.Fail(err)
	}
	path, name, err := exports.ClosedFile(r, widget, report)
	if err != nil {
		return web.Fail(err)
	}

	return web.Download(path, name).WithHeader("Cache-Control", "private, no-store")
}

func DestroyClosed(r *web.Request) *web.Response {
	may, widget, err := widgetOf(r)
	if err != nil {
		return web.Fail(err)
	}
	report, err := exports.FindClosed(r, may, widget, r.PathValue("report"))
	if err != nil {
		return web.Fail(err)
	}
	if err := exports.DeleteClosed(r, may, widget, report); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func widgetOf(r *web.Request) (*permissions.Permissions, *models.Widget, error) {
	may, err := permissions.Of(r)
	if err != nil {
		return nil, nil, err
	}
	widget, err := content.Find[models.Widget](r, may, r.PathValue("widget"))

	return may, widget, err
}

func present(report *models.ClosedReport) closed {
	shown := closed{report.ULID, report.Name, report.Format, report.RowCount, report.Bytes, report.Truncated, nil, nil, api.Time(&report.CreatedAt)}
	if report.Filters != nil {
		shown.Filters = report.Filters.V
	}
	if by := report.Closer; by != nil {
		shown.ClosedBy = &content.Person{ULID: by.ULID, Name: by.Name}
	}

	return shown
}
