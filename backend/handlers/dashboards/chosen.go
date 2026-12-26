package dashboards

import (
	"context"
	"encoding/json/v2"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/boards"
	"app/engine/dashboard"
	"app/engine/failure"
	"app/input"
	"app/models"
	"app/tenant"
)

const maxChosen = 16 << 10

// KeepChosen remembers the filters of a dashboard for the person who reads it, until they go
// back to the ones of the author.
func KeepChosen(r *web.Request) *web.Response {
	board, _, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	data, _, err := read(r, input.F("filters", "required|array|max:20"))
	if err != nil {
		return web.Fail(err)
	}
	written, _ := data.Get("filters")
	values, ok := dashboard.Values(written)
	stored, err := json.Marshal(values, json.Deterministic(true))
	if err != nil {
		return web.Fail(err)
	}
	if !ok || len(stored) > maxChosen {
		return web.Fail(failure.New(failure.InvalidParams, "The filters must be an object of values.", failure.Details("field", "filters")))
	}
	now := date.Now(r)
	_, err = db.Table("reader_filters").UpsertSet(r, []db.Values{{
		"organization_id": tenant.Organization(r).ID, "user_id": tenant.UserID(r), "dashboard_id": board.ID,
		"chosen": string(stored), "created_at": now, "updated_at": now,
	}}, []string{"dashboard_id", "user_id"}, db.Values{"chosen": string(stored), "updated_at": now})
	if err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func ForgetChosen(r *web.Request) *web.Response {
	board, _, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if _, err := chosen(r, board).Delete(r); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func chosen(ctx context.Context, board *models.Dashboard) *model.Builder[models.ReaderFilters] {
	return tenant.Query[models.ReaderFilters](ctx).WhereEq("user_id", tenant.UserID(ctx)).WhereEq("dashboard_id", board.ID)
}

// chosenBy gives what the person left in the filters that the dashboard still has.
func chosenBy(ctx context.Context, document *boards.Document) (map[string]any, error) {
	if len(document.Filters) == 0 {
		return nil, nil
	}
	kept, err := chosen(ctx, document.Dashboard).First(ctx)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	values, err := dashboard.ParseValues(kept.Chosen)
	if err != nil {
		return nil, err
	}

	return document.Known(values), nil
}
