// Package downloads answers the studio before it makes a file of what is on the screen.
package downloads

import (
	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/boards"
	"app/engine/dashboard"
	"app/input"
	"app/models"
	"app/permissions"
	"app/tenant"
)

// Fields are what a file is of. The one of a dashboard has all of its cards.
func Fields() []input.Field {
	return []input.Field{
		input.F("format", "required|string", input.In("csv", "xlsx", "png", "pdf")),
		input.F("widget", "sometimes|nullable|string|max:26"),
	}
}

// Store tells whether the file may be made, and writes down that it was. The browser makes
// it, of rows that it already has.
func Store(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, append(Fields(),
		input.F("dashboard", "required_without:widget|nullable|string|max:26"),
		input.F("mode", "sometimes|nullable|string", input.In("draft")),
	)...)
	if err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	// What the person cannot see does not exist, whether or not they may download.
	var subject audit.Subject
	if ulid := data.String("widget"); ulid != "" {
		request := &boards.Request{Origin: "export", Access: dashboard.Access{Studio: true}}
		card, err := boards.Find(r, may, request, ulid, data.String("dashboard"), data.String("mode") == "draft")
		if err != nil {
			return web.Fail(err)
		}
		subject = audit.Subject{Kind: audit.Widget, Ref: ulid, Name: card.Name}
	} else {
		board, err := tenant.Query[models.Dashboard](r).WhereEq("ulid", data.String("dashboard")).First(r)
		if err != nil {
			return web.Fail(err)
		}
		if !may.SeeContent(permissions.Place{Collection: board.CollectionID}) {
			return web.Fail(api.NotFound())
		}
		subject = audit.OfDashboard(&board)
	}
	if err := permissions.MustDownload(r); err != nil {
		return web.Fail(err)
	}
	if err := audit.Record(r, models.DownloadedAction, subject, audit.Details{"format": data.String("format")}); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}
