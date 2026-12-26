package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// spaceTables hold the copies of the content of an organization that people change apart.
func spaceTables(ctx context.Context) error {
	return create(ctx,
		table{"content_spaces", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Index().Constrained().CascadeOnDelete()
			table.ForeignID("copy_id").Unique().References("organizations").CascadeOnDelete()
			table.String("name")
			table.LongText("started")
			table.LongText("left_out")
			table.ForeignID("created_by").Nullable().Index().References("users").NullOnDelete()
			table.Timestamps()
		}},
	)
}
