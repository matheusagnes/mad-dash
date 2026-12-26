// Package trash brings back what was deleted, or erases it for good.
package trash

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/pagination"

	"app/api"
	"app/boards"
	"app/models"
	"app/permissions"
	"app/tenant"
	"app/timelines"
)

// Item is something in the trash.
type Item struct {
	Kind      string
	ID        int64
	ULID      string `db:"ulid"`
	Name      *string
	DeletedAt time.Time
	DeletedBy *int64

	// What decides who sees it, which for some is of what they belong to.
	CollectionID *int64
	DataSourceID *int64
	// WaitsFor is the kind of what it belongs to, when that is in the trash too.
	WaitsFor *string
}

func (i *Item) place() permissions.Place {
	return permissions.Place{Collection: i.CollectionID, Source: i.DataSourceID}
}

// kind is a table with a trash. The expressions are about its row, t, and what it joins.
type kind struct {
	name string
	// role is the one that deleting takes, and so does bringing back.
	role                                models.Role
	table                               string
	join                                func(*db.Query) *db.Query
	title, collection, source, waitsFor string
}

const (
	nobody  = "CAST(NULL AS BIGINT)"
	nothing = "CAST(NULL AS VARCHAR)"
)

var kinds = []kind{
	{"dashboard", models.Admin, "dashboards", nil, "t.name", "t.collection_id", nobody, nothing},
	{"widget", models.Editor, "widgets", func(q *db.Query) *db.Query {
		return q.LeftJoin("dashboards as p", "p.id", "=", "t.dashboard_id")
	}, "t.name", "t.collection_id", "t.data_source_id", "CASE WHEN p.deleted_at IS NOT NULL THEN 'dashboard' END"},
	{"dataset", models.Admin, "datasets", nil, "t.name", "t.collection_id", "t.data_source_id", nothing},
	{"datasource", models.Admin, "data_sources", nil, "t.name", nobody, "t.id", nothing},
	{"collection", models.Admin, "collections", nil, "t.name", "t.id", nobody, nothing},
	{"snippet", models.Editor, "sql_snippets", nil, "t.name", "t.collection_id", nobody, nothing},
	{"term", models.Editor, "glossary_terms", nil, "t.name", nobody, nobody, nothing},
	{"goal", models.Editor, "metric_goals", func(q *db.Query) *db.Query {
		return q.Join("datasets as p", "p.id", "=", "t.dataset_id")
	}, "t.name", "p.collection_id", "p.data_source_id", "CASE WHEN p.deleted_at IS NOT NULL THEN 'dataset' END"},
	{"letterhead", models.Editor, "letterheads", nil, "t.name", nobody, nobody, nothing},
	{"region", models.Editor, "region_maps", nil, "t.name", nobody, nobody, nothing},
	{"alert", models.Editor, "widget_alerts", func(q *db.Query) *db.Query {
		return q.Join("widgets as p", "p.id", "=", "t.widget_id")
	}, "p.name", "p.collection_id", "p.data_source_id", "CASE WHEN p.deleted_at IS NOT NULL THEN 'widget' END"},
	{"subscription", models.Editor, "dashboard_subscriptions", func(q *db.Query) *db.Query {
		return q.Join("dashboards as p", "p.id", "=", "t.dashboard_id")
	}, "p.name", "p.collection_id", nobody, "CASE WHEN p.deleted_at IS NOT NULL THEN 'dashboard' END"},
	{"channel", models.Admin, "notification_channels", nil, "t.name", nobody, nobody, nothing},
	{"timeline", models.Editor, "timelines", func(q *db.Query) *db.Query { return about(q, "t") },
		"t.name", aboutCollection, "m.data_source_id", "CASE " + aboutGone + " END"},
	{"event", models.Editor, "timeline_events", func(q *db.Query) *db.Query {
		return about(q.Join("timelines as p", "p.id", "=", "t.timeline_id"), "p")
	}, "t.title", aboutCollection, "m.data_source_id", "CASE WHEN p.deleted_at IS NOT NULL THEN 'timeline' " + aboutGone + " END"},
}

// A timeline is about a dashboard, or a model, or neither.
const (
	aboutCollection = "COALESCE(b.collection_id, m.collection_id)"
	aboutGone       = "WHEN b.deleted_at IS NOT NULL THEN 'dashboard' WHEN m.deleted_at IS NOT NULL THEN 'dataset'"
)

func about(q *db.Query, timeline string) *db.Query {
	return q.LeftJoin("dashboards as b", "b.id", "=", timeline+".dashboard_id").
		LeftJoin("datasets as m", "m.id", "=", timeline+".dataset_id")
}

// Kinds are the names of what has a trash.
var Kinds = func() []string {
	names := make([]string, len(kinds))
	for i := range kinds {
		names[i] = kinds[i].name
	}

	return names
}()

func named(name string) (*kind, error) {
	at := slices.Index(Kinds, name)
	if at < 0 {
		return nil, api.NotFound()
	}

	return &kinds[at], nil
}

// items reads the trash of the organization that the member may know of. Without
// permissions it is all of it.
func (k *kind) items(ctx context.Context, may *permissions.Permissions) *db.Query {
	query := db.Table(k.table + " as t")
	if k.join != nil {
		query = k.join(query)
	}
	query = query.SelectRaw("'"+k.name+"' as kind").Select("t.id", "t.ulid").SelectRaw(k.title+" as name").
		Select("t.deleted_at", "t.deleted_by").
		SelectRaw(k.collection+" as collection_id").SelectRaw(k.source+" as data_source_id").SelectRaw(k.waitsFor+" as waits_for").
		WhereEq("t.organization_id", tenant.Organization(ctx).ID).WhereNotNull("t.deleted_at")
	if may == nil {
		return query
	}
	for column, hidden := range map[string][]int64{
		k.collection: may.Hidden(models.CollectionSubject), k.source: may.Hidden(models.DataSourceSubject),
	} {
		if column != nobody && len(hidden) > 0 {
			query = query.WhereRaw("COALESCE("+column+", 0) NOT IN (?)", db.In(hidden))
		}
	}

	return query
}

// List is a page of the trash, the last thing deleted first. Only is one kind, or empty.
func List(ctx context.Context, may *permissions.Permissions, only, search string, page pagination.Page) (*pagination.Paginator[Item], error) {
	var all *db.Query
	for i := range kinds {
		if only != "" && only != kinds[i].name {
			continue
		}
		if part := kinds[i].items(ctx, may); all == nil {
			all = part
		} else {
			all = all.UnionAll(part)
		}
	}

	return db.TableSub(all, "trash").WhereContainsIf(search != "", "name", search).
		OrderByDesc("deleted_at").OrderBy("kind").OrderBy("ulid").Paginate[Item](ctx, page)
}

// Find is one item, of the ones the member may know of.
func Find(ctx context.Context, may *permissions.Permissions, name, ulid string) (*Item, error) {
	k, err := named(name)
	if err != nil {
		return nil, err
	}
	item, err := k.items(ctx, may).WhereEq("t.ulid", ulid).First[Item](ctx)

	return &item, err
}

// Restore brings the item back, and tells what came or did not come with it.
func Restore(ctx context.Context, may *permissions.Permissions, item *Item) ([]Note, error) {
	k, err := named(item.Kind)
	if err != nil {
		return nil, err
	}
	if !tenant.Role(ctx).Includes(k.role) {
		return nil, api.Fail(http.StatusForbidden, api.AuthForbidden, "Insufficient role.", map[string]string{"requiredRole": string(k.role)})
	}
	if err := may.MustEditContent(item.place()); err != nil {
		return nil, err
	}
	if item.WaitsFor != nil {
		return nil, api.Fail(http.StatusConflict, api.TrashRestoreBlocked,
			"Restore the parent object first — it is still in the trash.", map[string]string{"parent": *item.WaitsFor})
	}

	back := db.Values{"deleted_at": nil, "deleted_by": nil, "updated_at": date.Now(ctx)}
	var notes []Note
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if err := k.hold(ctx, item); err != nil {
			return err
		}
		// Before it is back, which is when the events of a timeline still look like it.
		found, err := describe(ctx, item.Kind, []Item{*item}, true)
		if err != nil {
			return err
		}
		notes = found[item.ID]
		if item.Kind == "timeline" {
			_, err := db.Table("timeline_events").WhereEq("organization_id", tenant.Organization(ctx).ID).
				WhereEq("timeline_id", item.ID).WhereEq("deleted_at", item.DeletedAt).Update(ctx, maps.Clone(back))
			if err != nil {
				return err
			}
		}
		if item.Kind == "dashboard" {
			if err := boards.Restored(ctx, item.ID, item.DeletedAt); err != nil {
				return err
			}
		}
		if _, err := k.row(ctx, item).Update(ctx, back); err != nil {
			return err
		}

		return k.changed(ctx)
	})

	return notes, err
}

func (k *kind) row(ctx context.Context, item *Item) *db.Query {
	return db.Table(k.table).WhereEq("organization_id", tenant.Organization(ctx).ID).WhereEq("id", item.ID).WhereNotNull("deleted_at")
}

// hold makes the others who restore or erase the item wait. The second one does not find it.
func (k *kind) hold(ctx context.Context, item *Item) error {
	held, err := k.row(ctx, item).LockForUpdate().Pluck[int64](ctx, "id")
	if err == nil && len(held) == 0 {
		return api.NotFound()
	}

	return err
}

func (k *kind) changed(ctx context.Context) error {
	if k.name == "timeline" || k.name == "event" {
		return timelines.Changed(ctx)
	}

	return nil
}
