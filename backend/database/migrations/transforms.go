package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// transformTables hold the tables that are made of a query, and each time one was.
func transformTables(ctx context.Context) error {
	return create(ctx,
		table{"transforms", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("data_source_id").Constrained().CascadeOnDelete()
			table.String("name").Length(63)
			table.String("label").Length(120)
			table.Text("description").Nullable()
			table.Text("sql").Nullable()
			table.LongText("code").Nullable()
			table.ForeignID("dataset_id").Nullable().Constrained().NullOnDelete()
			table.JSON("question").Nullable()
			table.String("mode").Length(16)
			table.String("changed_column").Nullable()
			table.BigInteger("overlap").Default(0)
			table.JSON("key")
			table.JSON("reads")
			table.ForeignID("lake_table_id").Nullable().Unique().Constrained().NullOnDelete()
			table.JSON("mark").Nullable()
			table.String("made_of").Length(64).Default("")
			table.String("within").Length(64).Default("")
			table.JSON("tags")
			table.JSON("checks")
			table.ForeignID("converts_id").Nullable().References("datasets").NullOnDelete()
			table.String("converts_hash").Length(64).Nullable()
			table.BigInteger("rows").Nullable()
			table.Timestamp("published_at").Nullable()
			table.BigInteger("last_run_id").Nullable()
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.Timestamps()

			table.Unique("data_source_id", "name")
			table.Index("organization_id")
		}},
		table{"transform_runs", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("transform_id").Constrained().CascadeOnDelete()
			table.String("kind").Length(16)
			table.ForeignID("requested_by").Nullable().References("users").NullOnDelete()
			table.Char("round").Length(26).Nullable().Index()
			table.String("status").Length(16)
			table.JSON("found").Nullable()
			table.BigInteger("rows_read").Default(0)
			table.BigInteger("rows").Nullable()
			table.Boolean("anyway").Default(false)
			table.JSON("checked").Nullable()
			table.String("error").Length(64).Nullable()
			table.Text("said").Nullable()
			table.LongText("output").Nullable()
			table.Timestamp("started_at").Nullable()
			table.Timestamp("finished_at").Nullable()
			table.BigInteger("open_transform_id").Nullable().Unique()
			table.BigInteger("working_organization").Nullable().Unique()
			table.Timestamps()

			table.Index("transform_id", "id")
			table.Index("organization_id", "status")
		}},
		table{"transform_schedules", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.String("name").Length(120)
			table.JSON("tags")
			table.JSON("rhythm").Nullable()
			table.Timestamp("next_at").Nullable().Index()
			table.Char("round").Length(26).Nullable()
			table.Timestamp("round_at").Nullable()
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.Timestamps()

			table.Index("organization_id")
		}},
	)
}
