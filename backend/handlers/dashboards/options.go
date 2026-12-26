package dashboards

import (
	"go.laravel.com/web"

	"app/api"
	"app/boards"
	"app/engine/dashboard"
	"app/engine/failure"
	"app/engine/ordered"
	"app/input"
	"app/permissions"
)

const maxChecked = 200

// Options lists what a filter of the dashboard may be set to.
func Options(r *web.Request) *web.Response {
	board, may, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	document, err := boards.Open(r, may, board, r.URL.Query().Get("mode") == "draft")
	if err != nil {
		return web.Fail(err)
	}

	return AnswerOptions(r, may, document, &boards.Asking{Access: boards.AccessOf(may, document), Origin: "render"})
}

// AnswerOptions reads what was sent with the request. May is nil for a visitor.
func AnswerOptions(r *web.Request, may *permissions.Permissions, document *boards.Document, asking *boards.Asking) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("filters", "sometimes|nullable|string"),
		input.F("search", "sometimes|nullable|string|max:255"),
		input.F("only", "sometimes|nullable|string"),
	)
	if err != nil {
		return web.Fail(err)
	}
	asking.Filter, asking.Search = r.PathValue("key"), data.String("search")
	if asking.Sent, err = dashboard.ParseValues(data.String("filters")); err != nil {
		return web.Fail(err)
	}
	if only := data.String("only"); only != "" {
		written, err := ordered.Decode([]byte(only))
		values, isList := written.([]any)
		if err != nil || !isList || len(values) > maxChecked {
			return web.Fail(failure.New(failure.InvalidParams, "The values to check must be a JSON list.", failure.Details("reason", "invalid_json")))
		}
		asking.Only = values
	}
	options, err := document.Options(r, may, asking)
	if err != nil {
		return web.Fail(err)
	}

	return api.WithMeta(options, map[string]bool{"truncated": options.Truncated})
}
