// Package timelines manages the events that are drawn on the charts.
package timelines

import (
	"cmp"
	"context"
	"net/http"
	"regexp"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/content"
	"app/customers"
	"app/input"
	"app/models"
	"app/permissions"
	"app/tenant"
	"app/timelines"
)

type summary struct {
	ULID        string  `json:"ulid"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	Icon        string  `json:"icon"`
	Color       string  `json:"color"`
	Archived    bool    `json:"archived"`
	Scope       string  `json:"scope"` // org, dashboard or dataset
	Dashboard   *named  `json:"dashboard"`
	Dataset     *named  `json:"dataset"`
	EventsCount int     `json:"eventsCount"`
	CreatedAt   *string `json:"createdAt"`
	UpdatedAt   *string `json:"updatedAt"`
}

type named struct {
	ULID string `json:"ulid"`
	Name string `json:"name"`
}

func Index(r *web.Request) *web.Response {
	data, may, err := read(r,
		input.F("search", "sometimes|nullable|string|max:255"),
		input.F("archived", "sometimes|boolean"),
		input.F("scope", "sometimes|nullable", input.In("org", "dashboard", "dataset")),
		input.F("perPage", "sometimes|integer|between:1,100"),
	)
	if err != nil {
		return web.Fail(err)
	}
	query := timelines.Query(r, may).WhereContainsIf(data.String("search") != "", "name", data.String("search")).
		WhereEqIf(!data.Bool("archived"), "archived", false)
	switch data.String("scope") {
	case "org":
		query = query.WhereNull("dashboard_id").WhereNull("dataset_id")
	case "dashboard":
		query = query.WhereNotNull("dashboard_id")
	case "dataset":
		query = query.WhereNotNull("dataset_id")
	}
	page, err := query.With("dashboard").With("dataset").OrderBy("archived").OrderBy("name").OrderBy("id").
		Paginate(r, r.Page(size(data, 25)))
	if err != nil {
		return web.Fail(err)
	}
	shown, err := summaries(r, page.Items()...)
	if err != nil {
		return web.Fail(err)
	}

	return api.Page(page, shown)
}

func Show(r *web.Request) *web.Response {
	_, may, err := read(r)
	if err != nil {
		return web.Fail(err)
	}
	found, err := find(r, may, r.PathValue("ulid"))
	if err != nil {
		return web.Fail(err)
	}

	return show(r, found, api.OK)
}

func Store(r *web.Request) *web.Response {
	data, may, err := read(r, fields("required")...)
	if err != nil {
		return web.Fail(err)
	}
	t := models.Timeline{
		Name: data.String("name"), Description: data.StringOrNil("description"), Archived: data.Bool("archived"),
		Icon: models.TimelineIcon, Color: models.TimelineColor,
		CreatedBy: tenant.Author(r),
	}
	look(data, &t)
	if err := attach(r, may, data, &t); err != nil {
		return web.Fail(err)
	}

	return store(r, func(ctx context.Context) error { return timelines.Create(ctx, &t) }, func() *web.Response { return show(r, &t, api.Created) })
}

func Update(r *web.Request) *web.Response {
	data, may, err := read(r, fields("sometimes")...)
	if err != nil {
		return web.Fail(err)
	}
	t, err := findToEdit(r, may, r.PathValue("ulid"))
	if err != nil {
		return web.Fail(err)
	}
	if data.Has("name") {
		t.Name = data.String("name")
	}
	if data.Has("description") {
		t.Description = data.StringOrNil("description")
	}
	if data.Has("archived") {
		t.Archived = data.Bool("archived")
	}
	look(data, t)
	if err := attach(r, may, data, t); err != nil {
		return web.Fail(err)
	}

	return store(r, func(ctx context.Context) error { return model.Save(ctx, t) }, func() *web.Response { return show(r, t, api.OK) })
}

// Destroy takes the events to the trash too, at the same moment, which is how the trash
// knows the ones to bring back.
func Destroy(r *web.Request) *web.Response {
	_, may, err := read(r)
	if err != nil {
		return web.Fail(err)
	}
	t, err := findToEdit(r, may, r.PathValue("ulid"))
	if err != nil {
		return web.Fail(err)
	}

	return store(r, func(ctx context.Context) error {
		gone := db.Values{"deleted_at": date.Now(ctx), "deleted_by": tenant.Author(ctx)}
		if _, err := tenant.Query[models.TimelineEvent](ctx).WhereEq("timeline_id", t.ID).Update(ctx, gone); err != nil {
			return err
		}

		return model.Update(ctx, t, gone)
	}, web.NoContent)
}

// store makes a change that the charts have to know of.
func store(r *web.Request, change func(context.Context) error, answer func() *web.Response) *web.Response {
	err := db.Transaction(r, func(ctx context.Context) error {
		if err := change(ctx); err != nil {
			return err
		}

		return timelines.Changed(ctx)
	})
	if err != nil {
		return web.Fail(err)
	}

	return answer()
}

func read(r *web.Request, fields ...input.Field) (input.Data, *permissions.Permissions, error) {
	data, err := input.Read(r)
	if err != nil {
		return data, nil, err
	}
	if data, err = data.Validate(r, fields...); err != nil {
		return data, nil, err
	}
	may, err := permissions.Of(r)

	return data, may, err
}

func size(data input.Data, usual int) int {
	if n := data.IntOrNil("perPage"); n != nil {
		return int(*n)
	}

	return usual
}

func fields(name string) []input.Field {
	return []input.Field{
		input.F("name", name+"|string|max:120"),
		input.F("description", "sometimes|nullable|string|max:500"),
		input.F("icon", "sometimes|nullable|string", input.In(models.TimelineIcons...)),
		input.F("color", "sometimes|nullable|string|max:32"),
		input.F("archived", "sometimes|boolean"),
		input.F("dashboard", "sometimes|nullable|string|size:26"),
		input.F("dataset", "sometimes|nullable|string|size:26"),
	}
}

func find(ctx context.Context, may *permissions.Permissions, ulid string) (*models.Timeline, error) {
	found, err := timelines.Query(ctx, may).WhereEq("ulid", ulid).With("dashboard").With("dataset").First(ctx)

	return &found, err
}

func findToEdit(ctx context.Context, may *permissions.Permissions, ulid string) (*models.Timeline, error) {
	found, err := find(ctx, may, ulid)
	if err != nil {
		return nil, err
	}

	return found, timelines.MustEdit(may, found)
}

// attach says what the timeline is about: one thing, or the whole organization.
func attach(ctx context.Context, may *permissions.Permissions, data input.Data, t *models.Timeline) error {
	dashboard, dataset := data.String("dashboard"), data.String("dataset")
	if dashboard != "" && dataset != "" {
		return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The request payload is invalid.",
			map[string][]string{"dataset": {"prohibits:dashboard"}})
	}
	if data.Has("dashboard") || dataset != "" {
		t.Dashboard, t.DashboardID = nil, nil
	}
	if data.Has("dataset") || dashboard != "" {
		t.Dataset, t.DatasetID = nil, nil
	}
	if dashboard != "" {
		found, err := content.Find[models.Dashboard](ctx, may, dashboard)
		if err != nil {
			return err
		}
		t.Dashboard, t.DashboardID = found, &found.ID
	}
	if dataset != "" {
		found, err := content.Find[models.Dataset](ctx, may, dataset)
		if err != nil {
			return err
		}
		t.Dataset, t.DatasetID = found, &found.ID
	}

	return timelines.MustEdit(may, t)
}

// look gives the usual icon or color when what came is not one.
func look(data input.Data, t *models.Timeline) {
	if data.Has("icon") {
		t.Icon = cmp.Or(data.String("icon"), models.TimelineIcon)
	}
	if data.Has("color") {
		t.Color = cmp.Or(colorOf(data), models.TimelineColor)
	}
}

// color goes in a style of the page.
var color = regexp.MustCompile(`(?i)^(#[0-9a-f]{3,8}|var\(--[a-z0-9-]+\))$`)

func colorOf(data input.Data) string {
	if chosen := data.String("color"); color.MatchString(chosen) {
		return chosen
	}

	return ""
}

func show(ctx context.Context, t *models.Timeline, answer func(any) *web.Response) *web.Response {
	shown, err := summaries(ctx, *t)
	if err != nil {
		return web.Fail(err)
	}

	return answer(shown[0])
}

func summaries(ctx context.Context, found ...models.Timeline) ([]summary, error) {
	ids := make([]int64, len(found))
	for i := range found {
		ids[i] = found[i].ID
	}
	may, err := permissions.Of(ctx)
	if err != nil {
		return nil, err
	}
	told, err := timelines.Told(ctx, func() *model.Builder[models.TimelineEvent] {
		return customers.Known(ctx, tenant.Query[models.TimelineEvent](ctx)).WhereIn("timeline_id", ids)
	}, timelines.Member(may))
	if err != nil {
		return nil, err
	}
	in, err := told.Pluck[int64](ctx, "timeline_id")
	if err != nil {
		return nil, err
	}
	events := map[int64]int{}
	for _, id := range in {
		events[id]++
	}

	shown := make([]summary, len(found))
	for i, t := range found {
		shown[i] = summary{
			ULID: t.ULID, Name: t.Name, Description: t.Description, Icon: t.Icon, Color: t.Color, Archived: t.Archived,
			Scope: "org", EventsCount: events[t.ID], CreatedAt: api.Time(&t.CreatedAt), UpdatedAt: api.Time(&t.UpdatedAt),
		}
		if t.Dashboard != nil {
			shown[i].Scope, shown[i].Dashboard = "dashboard", &named{t.Dashboard.ULID, t.Dashboard.Name}
		}
		if t.Dataset != nil {
			shown[i].Scope, shown[i].Dataset = "dataset", &named{t.Dataset.ULID, t.Dataset.Name}
		}
	}

	return shown, nil
}
