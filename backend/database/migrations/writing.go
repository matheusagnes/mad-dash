package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// writingTables hold what may be written in the databases of the customers, and what was.
func writingTables(ctx context.Context) error {
	return create(ctx,
		table{"write_targets", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.BigInteger("organization_id")
			table.BigInteger("data_source_id")
			table.String("kind").Length(16)
			table.String("name").Length(160)
			table.String("description").Length(1000).Nullable()
			table.String("subject").Length(140)
			table.JSON("fields")
			table.Boolean("can_create").Default(false)
			table.Boolean("can_update").Default(false)
			table.Boolean("can_delete").Default(false)
			table.Boolean("embeds").Default(false)
			table.Integer("most_rows").Default(50)
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.Timestamps()

			table.Unique("data_source_id", "kind", "subject")
			table.Unique("organization_id", "id")
			table.Foreign("organization_id", "data_source_id").References("data_sources", "organization_id", "id").CascadeOnDelete()
		}},
		table{"write_changes", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.BigInteger("organization_id")
			table.BigInteger("write_target_id")
			table.BigInteger("data_source_id")
			table.ForeignID("user_id").Nullable().Index().Constrained().NullOnDelete()
			table.String("user_name").Nullable()
			table.ForeignID("embed_token_id").Nullable().Index().Constrained().NullOnDelete()
			table.String("kind").Length(8)
			table.String("status").Length(8)
			table.Integer("row_count").Default(0)
			table.Text("entries")
			table.String("request_key").Length(64)
			table.BigInteger("undoes_id").Nullable().Unique()
			table.Timestamp("created_at").Index()

			table.Unique("organization_id", "request_key")
			table.Index("write_target_id", "id")
			table.Foreign("organization_id", "write_target_id").References("write_targets", "organization_id", "id").CascadeOnDelete()
		}},
	)
}
