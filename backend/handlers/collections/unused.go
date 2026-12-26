package collections

import (
	"context"
	"regexp"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/api"
	"app/content"
	"app/input"
	"app/models"
	"app/permissions"
	"app/services"
	"app/tenant"
)

type unused struct {
	// Counting is false where the installation does not write down what people open. Then
	// nobody can tell what is not used.
	Counting bool           `json:"counting"`
	Days     int            `json:"days"`
	Items    []content.Card `json:"items"`
	// More: there are others that did not fit in the list.
	More bool `json:"more"`
}

var named = regexp.MustCompile(`[0-9a-z]{26}`)

// Unused lists what nobody opened for a while and nothing else needs: dashboards without
// visits, cards that are on no dashboard and models without cards. What was changed in that time
// is not old enough to tell.
func Unused(r *web.Request) *web.Response {
	const shown = 200

	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("days", "sometimes|integer|between:30,365")); err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	counted := services.From(r).Settings.Usage
	found := unused{Counting: counted.Enabled, Days: 90, Items: []content.Card{}}
	if days := data.IntOrNil("days"); days != nil {
		found.Days = int(*days)
	}
	// What is forgotten cannot be told from what never was.
	if kept := int(counted.Age / (24 * time.Hour)); kept > 0 {
		found.Days = min(found.Days, kept)
	}
	if !counted.Enabled {
		return api.OK(found)
	}
	refs, err := forgotten(r, date.Now(r).AddDate(0, 0, -found.Days))
	if err != nil {
		return web.Fail(err)
	}
	if found.Items, err = content.Cards(r, may, shown+1, refs); err != nil {
		return web.Fail(err)
	}
	if found.More = len(found.Items) > shown; found.More {
		found.Items = found.Items[:shown]
	}

	return api.OK(found)
}

func forgotten(ctx context.Context, since time.Time) ([]content.Ref, error) {
	organization := tenant.Organization(ctx).ID
	here := func(table string) *db.Query {
		return db.Table(table).WhereEq("organization_id", organization).WhereNull("deleted_at")
	}
	seen := func(kind models.Kind) *db.Query {
		return db.Table("usage_events").WhereEq("organization_id", organization).WhereEq("subject_type", kind).
			Where("occurred_at", ">=", since).Select("subject_id")
	}
	mentioned, err := inDashboards(ctx)
	if err != nil {
		return nil, err
	}

	type row struct {
		ID   int64
		ULID string `db:"ulid"`
	}
	var refs []content.Ref
	add := func(kind models.Kind, query *db.Query, skip func(string) bool) error {
		rows, err := query.Where("updated_at", "<", since).WhereNotIn("id", seen(kind)).OrderBy("updated_at").OrderBy("id").
			Select("id", "ulid").Get[row](ctx)
		for _, row := range rows {
			if !skip(row.ULID) {
				refs = append(refs, content.Ref{Kind: kind, ID: row.ID})
			}
		}

		return err
	}
	sent := here("dashboard_subscriptions").WhereEq("enabled", true).Select("dashboard_id")
	home := tenant.Organization(ctx).HomePage()
	if err := add(models.DashboardKind, here("dashboards").WhereNotIn("id", sent), func(ulid string) bool { return ulid == home }); err != nil {
		return nil, err
	}
	inLayout := func(ulid string) bool { return mentioned[ulid] }
	watched := here("widget_alerts").WhereEq("enabled", true).Select("widget_id")
	if err := add(models.WidgetKind, here("widgets").WhereNotIn("id", watched), inLayout); err != nil {
		return nil, err
	}
	asked := here("widgets").WhereNotNull("dataset_id").Select("dataset_id")
	err = add(models.DatasetKind, here("datasets").WhereNotIn("id", asked), inLayout)

	return refs, err
}

// inDashboards has the ULIDs of all that a dashboard names, as it is and as it was published.
func inDashboards(ctx context.Context) (map[string]bool, error) {
	boards, err := tenant.Query[models.Dashboard](ctx).Get(ctx)
	if err != nil {
		return nil, err
	}
	mentioned := map[string]bool{}
	read := func(texts ...string) {
		for _, text := range texts {
			for _, ulid := range named.FindAllString(text, -1) {
				mentioned[ulid] = true
			}
		}
	}
	var published []int64
	for i := range boards {
		read(boards[i].Layout, boards[i].Filters)
		if version := boards[i].PublishedVersionID; version != nil {
			published = append(published, *version)
		}
	}
	for some := range slices.Chunk(published, 50) {
		snapshots, err := db.Table("dashboard_versions").WhereIn("id", some).Pluck[string](ctx, "snapshot")
		if err != nil {
			return nil, err
		}
		read(snapshots...)
	}

	return mentioned, nil
}
