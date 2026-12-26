package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// lakeTables hold what is copied from the databases of the customers, and each time it was.
func lakeTables(ctx context.Context) error {
	return create(ctx,
		table{"lake_sources", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("data_source_id").Unique().Constrained().CascadeOnDelete()
			table.Integer("rows_per_second").Default(0)
			table.JSON("hours").Nullable()
			table.BigInteger("max_bytes").Default(0)
			table.Timestamps()
		}},
		table{"lake_tables", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("data_source_id").Constrained().CascadeOnDelete()
			table.String("source_table")
			table.String("name").Length(63)
			table.String("label").Length(120)
			table.JSON("columns")
			table.JSON("key")
			table.String("mode").Length(16)
			table.String("changed_column").Nullable()
			table.JSON("checks")
			table.JSON("rhythm").Nullable()
			table.Timestamp("next_at").Nullable().Index()
			table.JSON("mark").Nullable()
			table.Timestamp("keys_checked_at").Nullable()
			table.BigInteger("rows").Nullable()
			table.BigInteger("bytes").Nullable()
			table.Timestamp("published_at").Nullable()
			table.JSON("fields").Nullable()
			table.JSON("changes").Nullable()
			table.JSON("told").Nullable()
			table.BigInteger("last_run_id").Nullable()
			table.Boolean("forget_past").Default(false)
			table.BigInteger("past_run_id").Nullable()
			table.JSON("kept").Nullable()
			table.Boolean("generated").Default(false)
			table.JSON("origins").Nullable()
			table.JSON("opened").Nullable()
			table.String("coded_with").Length(32).Nullable()
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.Timestamps()

			table.Unique("organization_id", "name")
			table.Index("data_source_id")
		}},
		table{"lake_runs", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("lake_table_id").Constrained().CascadeOnDelete()
			table.ForeignID("data_source_id").Constrained().CascadeOnDelete()
			table.String("kind").Length(16)
			table.ForeignID("requested_by").Nullable().References("users").NullOnDelete()
			table.String("status").Length(16)
			table.JSON("progress")
			table.BigInteger("rows_read").Default(0)
			table.JSON("receipt").Nullable()
			table.String("error").Length(64).Nullable()
			table.Boolean("anyway").Default(false)
			table.String("account").Nullable()
			table.JSON("period").Nullable()
			table.JSON("version").Nullable()
			table.JSON("fields").Nullable()
			table.BigInteger("arrival_id").Nullable()
			table.Timestamp("ready_at")
			table.Timestamp("started_at").Nullable()
			table.Timestamp("finished_at").Nullable()
			table.BigInteger("open_table_id").Nullable().Unique()
			table.BigInteger("reading_source_id").Nullable().Unique()
			table.BigInteger("slot").Nullable().Unique()
			table.Timestamps()

			table.Index("status", "ready_at")
			table.Index("lake_table_id", "id")
			table.Index("organization_id", "status")
		}},
		table{"lake_arrivals", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("lake_table_id").Constrained().CascadeOnDelete()
			table.String("account")
			table.Boolean("gone").Default(false)
			table.Timestamp("ready_at").Index()
			table.Timestamps()

			table.Unique("lake_table_id", "account")
		}},
		table{"lake_plans", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("data_source_id").Constrained().CascadeOnDelete()
			table.String("source_table")
			table.Boolean("changes").Default(false)
			table.ForeignID("lake_table_id").Nullable().Constrained().NullOnDelete()
			table.JSON("choice")
			table.JSON("before").Nullable()
			table.BigInteger("rows").Nullable()
			table.String("seal").Length(64)
			table.String("status").Length(16)
			table.ForeignID("proposed_by").Nullable().References("users").NullOnDelete()
			table.ForeignID("decided_by").Nullable().References("users").NullOnDelete()
			table.Timestamp("decided_at").Nullable()
			table.Timestamp("expires_at")
			table.Timestamps()

			table.Index("organization_id", "status")
		}},
		table{"lake_erasures", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("requested_by").Nullable().References("users").NullOnDelete()
			table.String("status").Length(16).Index()
			table.JSON("signs")
			table.JSON("prints")
			table.Text("sealed").Nullable()
			table.String("error").Length(64).Nullable()
			table.Timestamp("finished_at").Nullable()
			table.Timestamps()
		}},
	)
}
