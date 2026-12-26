package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// transformPlanTables hold the tables that a program asked for, and what a person decided.
func transformPlanTables(ctx context.Context) error {
	return create(ctx,
		table{"transform_plans", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("data_source_id").Constrained().CascadeOnDelete()
			table.Boolean("changes").Default(false)
			table.ForeignID("transform_id").Nullable().Constrained().NullOnDelete()
			table.JSON("wish")
			table.JSON("before").Nullable()
			table.JSON("columns")
			table.String("seal").Length(64)
			table.String("status").Length(16)
			table.ForeignID("proposed_by").Nullable().References("users").NullOnDelete()
			table.ForeignID("decided_by").Nullable().References("users").NullOnDelete()
			table.Timestamp("decided_at").Nullable()
			table.Timestamp("expires_at")
			table.Timestamps()

			table.Index("organization_id", "status")
		}},
	)
}
