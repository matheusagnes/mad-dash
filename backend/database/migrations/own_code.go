package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// ownCodeTables hold which code the people of an organization let run in its cards.
func ownCodeTables(ctx context.Context) error {
	return create(ctx, table{"own_codes", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("organization_id").Constrained().CascadeOnDelete()
		table.String("hash").Length(64)
		table.ForeignID("user_id").Nullable().Index().Constrained().NullOnDelete()
		table.String("user_name")
		table.Timestamp("created_at")

		table.Unique("organization_id", "hash")
	}})
}
