package dashboards

import (
	"context"

	"go.laravel.com/web"

	"app/api"
	"app/boards"
	"app/engine/dashboard"
	"app/handlers/exports"
	"app/input"
	"app/permissions"
	"app/prints"
	"app/tenant"
)

// Figures are the numbers in the texts of a dashboard, as who asks may read them.
func Figures(r *web.Request) *web.Response {
	board, may, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	document, err := boards.Open(r, may, board, r.URL.Query().Get("mode") == "draft")
	if err != nil {
		return web.Fail(err)
	}

	return AnswerFigures(r, may, document, boards.Request{Access: boards.AccessOf(may, document), Origin: "render"})
}

// AnswerFigures reads the filters that were sent with the request. May is nil for a visitor, who
// sees whatever the author put in what was published.
func AnswerFigures(r *web.Request, may *permissions.Permissions, document *boards.Document, request boards.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("filters", "sometimes|nullable|string"),
		input.F("locale", "sometimes|nullable|string", input.In(exports.Locales...)),
	)
	if err != nil {
		return web.Fail(err)
	}
	if request.Sent.Filters, err = dashboard.ParseValues(data.String("filters")); err != nil {
		return web.Fail(err)
	}
	// As many rows as a page has on paper, or a text would say one thing there and another here.
	request.Board, request.Dashboard, request.Table = document.Board, document.Dashboard, prints.Reading()
	told, err := document.Tell(r, tenant.Reader(r, *exports.Reader(r, data)), func(ctx context.Context, ulid string) (*boards.Drawing, error) {
		card, err := document.Card(ctx, ulid)
		if card != nil && may != nil && !card.Seen(may) {
			return nil, boards.NotSeen()
		}
		if err != nil {
			return nil, err
		}

		return card.Draw(ctx, new(request))
	})
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(told)
}
