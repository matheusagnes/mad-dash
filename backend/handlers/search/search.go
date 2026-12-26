// Package search finds content by its name, for who wants to go to it.
package search

import (
	"context"

	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/content"
	"app/input"
	"app/models"
	"app/permissions"
)

type hit struct {
	ULID        string  `json:"ulid"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	Extra       any     `json:"extra"`
}

type results struct {
	Dashboards  []hit `json:"dashboards"`
	Widgets     []hit `json:"widgets"`
	Datasets    []hit `json:"datasets"`
	DataSources []hit `json:"datasources"`
	Collections []hit `json:"collections"`
}

// Index looks in what the member may know of. Nothing in an answer tells that there is more.
func Index(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("q", "required|string|min:2|max:120"), input.F("verified", "sometimes|boolean"))
	if err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	found := results{[]hit{}, []hit{}, []hit{}, []hit{}, []hit{}}
	only := data.Bool("verified")
	for _, look := range []func(context.Context, *permissions.Permissions, string, bool) error{
		found.dashboards, found.widgets, found.datasets, found.dataSources, found.collections,
	} {
		if err := look(r, may, data.String("q"), only); err != nil {
			return web.Fail(err)
		}
	}

	return api.OK(found)
}

// matching is the content with the text in one of the columns, in alphabetical order. The
// verified comes before: of four dashboards called Sales, it is the one to open.
func matching[M any](ctx context.Context, may *permissions.Permissions, term string, verifiable, only bool, columns ...string) ([]M, error) {
	const each = 8

	query := content.Library(content.Query[M](ctx, may)).WhereGroup(func(q *model.Builder[M]) *model.Builder[M] {
		for _, column := range columns {
			q = q.OrWhereGroup(func(q *model.Builder[M]) *model.Builder[M] { return q.WhereContains(column, term) })
		}

		return q
	})
	switch {
	case only && verifiable:
		query = content.Verified(query)
	case only: // a widget has the badge of its model
		query = content.OfVerified(ctx, query)
	}
	if verifiable {
		query = query.OrderByRaw("CASE WHEN verified_at IS NOT NULL AND verification_revoked_at IS NULL THEN 0 ELSE 1 END")
	}

	return query.OrderBy("name").OrderBy("id").Limit(each).Get(ctx)
}

func (f *results) dashboards(ctx context.Context, may *permissions.Permissions, term string, only bool) error {
	rows, err := matching[models.Dashboard](ctx, may, term, true, only, "name", "description")
	for _, row := range rows {
		f.Dashboards = append(f.Dashboards, hit{row.ULID, row.Name, row.Description,
			map[string]any{"slug": row.Slug, "published": row.PublishedAt != nil, "verified": row.Stands()}})
	}

	return err
}

func (f *results) widgets(ctx context.Context, may *permissions.Permissions, term string, only bool) error {
	rows, err := matching[models.Widget](ctx, may, term, false, only, "name", "description")
	if err != nil {
		return err
	}
	ids := []int64{}
	for _, row := range rows {
		if row.DatasetID != nil {
			ids = append(ids, *row.DatasetID)
		}
	}
	// Somebody may see a widget and not the collection that its model is in.
	datasets, err := content.Query[models.Dataset](ctx, may).WhereIn("id", ids).Get(ctx)
	names := map[int64]*string{}
	for i := range datasets {
		names[datasets[i].ID] = &datasets[i].Name
	}
	for _, row := range rows {
		var dataset *string
		if row.DatasetID != nil {
			dataset = names[*row.DatasetID]
		}
		f.Widgets = append(f.Widgets, hit{row.ULID, row.Name, row.Description, map[string]any{"kind": row.Kind, "dataset": dataset}})
	}

	return err
}

func (f *results) datasets(ctx context.Context, may *permissions.Permissions, term string, only bool) error {
	rows, err := matching[models.Dataset](ctx, may, term, true, only, "name", "description")
	if err != nil {
		return err
	}
	ids := make([]int64, len(rows))
	for i := range rows {
		ids[i] = rows[i].DataSourceID
	}
	sources, err := content.Query[models.DataSource](ctx, may).WhereIn("id", ids).Get(ctx)
	names := map[int64]*string{}
	for i := range sources {
		names[sources[i].ID] = &sources[i].Name
	}
	for _, row := range rows {
		f.Datasets = append(f.Datasets, hit{row.ULID, row.Name, row.Description,
			map[string]any{"dataSource": names[row.DataSourceID], "verified": row.Stands()}})
	}

	return err
}

// dataSources looks only at names: the address of a database is not for searching.
func (f *results) dataSources(ctx context.Context, may *permissions.Permissions, term string, _ bool) error {
	rows, err := matching[models.DataSource](ctx, may, term, false, false, "name")
	for _, row := range rows {
		f.DataSources = append(f.DataSources, hit{row.ULID, row.Name, nil, map[string]any{"engine": row.Engine, "status": row.Status}})
	}

	return err
}

func (f *results) collections(ctx context.Context, may *permissions.Permissions, term string, _ bool) error {
	rows, err := matching[models.Collection](ctx, may, term, false, false, "name", "description")
	for _, row := range rows {
		f.Collections = append(f.Collections, hit{row.ULID, row.Name, row.Description, map[string]any{"color": row.Color}})
	}

	return err
}
