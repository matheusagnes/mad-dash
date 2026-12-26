package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// testTables hold what is expected of the numbers of the models.
func testTables(ctx context.Context) error {
	return create(ctx, table{"data_tests", func(table *schema.Blueprint) {
		table.ID()
		table.ULID("ulid").Unique()
		table.ForeignID("organization_id").Constrained().CascadeOnDelete()
		table.ForeignID("dataset_id").Constrained().CascadeOnDelete()
		table.String("name").Length(120)
		table.String("metric").Length(191).Nullable()
		table.String("segment").Length(191).Nullable()
		table.Decimal("least", 20, 6).Nullable()
		table.Decimal("most", 20, 6).Nullable()
		table.JSON("rhythm").Nullable()
		table.Timestamp("next_at").Nullable().Index()
		table.String("status").Length(16).Nullable()
		table.Decimal("value", 20, 6).Nullable()
		table.String("error").Length(64).Nullable()
		table.Timestamp("checked_at").Nullable()
		table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
		table.Timestamps()

		table.Index("dataset_id")
		table.Index("organization_id")
	}})
}
