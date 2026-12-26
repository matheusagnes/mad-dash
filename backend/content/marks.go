package content

import (
	"context"

	"go.laravel.com/db"

	"app/models"
	"app/tenant"
)

var tables = map[models.Kind]string{
	models.DashboardKind: "dashboards", models.WidgetKind: "widgets",
	models.DatasetKind: "datasets", models.CollectionKind: "collections", models.MetricKind: "metric_details",
}

// Sweep removes the stars, pins, badges and versions of what was erased. The database does not do
// it, because one column points to several tables.
func Sweep(ctx context.Context) error {
	for _, marks := range []string{"favorites", "pinned_items", "verification_events", "content_versions"} {
		for kind, table := range tables {
			_, err := db.Table(marks).WhereEq("organization_id", tenant.Organization(ctx).ID).
				WhereEq("subject_type", kind).WhereNotIn("subject_id", db.Table(table).Select("id")).Delete(ctx)
			if err != nil {
				return err
			}
		}
	}

	return nil
}
