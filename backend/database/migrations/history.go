package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// historyTables hold what happened: queries, visits and how much the cache helped.
func historyTables(ctx context.Context) error {
	return create(ctx,
		table{"query_runs", func(table *schema.Blueprint) {
			table.ID()
			// No keys: what ran is still known when what it was about is gone.
			table.BigInteger("organization_id").Index()
			table.BigInteger("data_source_id").Index()
			table.BigInteger("widget_id").Nullable()
			table.BigInteger("dashboard_id").Nullable()
			table.BigInteger("dataset_id").Nullable()
			table.String("source").Length(16)
			table.BigInteger("user_id").Nullable()
			table.String("embed_jti").Nullable()
			table.Text("sql")
			table.Integer("bindings_count").Default(0)
			table.String("status").Length(8)
			table.Integer("row_count").Nullable()
			table.Integer("exec_ms").Nullable()
			table.Boolean("cache_hit").Default(false)
			table.Text("error").Nullable()
			table.Timestamp("created_at").Nullable().Index()
			table.String("source_fingerprint").Length(64).Nullable()
			table.String("error_code").Length(40).Nullable()
			table.String("error_hint").Length(40).Nullable()

			table.Index("organization_id", "created_at")
			table.Index("organization_id", "exec_ms")
			table.Index("organization_id", "data_source_id", "created_at")
			table.Index("organization_id", "user_id", "created_at")
		}},
		// The file of each one is on the disk, by its ulid.
		table{"exports", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			// Of one person, or of everybody who has a link or the token of an embed.
			table.ForeignID("user_id").Nullable().Constrained().CascadeOnDelete()
			table.ForeignID("public_link_id").Nullable().Index().Constrained().CascadeOnDelete()
			table.ForeignID("embed_token_id").Nullable().Index().Constrained().CascadeOnDelete()
			// Of a table, or of a whole dashboard.
			table.String("widget_ulid").Length(26).Nullable()
			table.String("dashboard_ulid").Length(26).Nullable()
			table.ForeignID("customer_id").Nullable().Index().Constrained().CascadeOnDelete()
			table.String("name").Length(200)
			table.String("format").Length(8)
			table.String("locale").Length(8).Nullable() // the numbers are written for a reader
			table.JSON("asked")
			table.String("asked_hash").Length(64) // of all of it: asking twice for a file gives one
			table.String("status").Length(12)
			table.Integer("row_count").Default(0)
			table.Integer("total").Nullable()
			table.BigInteger("bytes").Default(0)
			table.Boolean("truncated").Default(false)
			table.String("error").Length(60).Nullable()
			table.Char("scope").Length(64).Nullable()
			table.JSON("filters").Nullable() // in words
			table.Timestamp("expires_at").Index()
			table.Timestamps()

			table.Index("organization_id", "user_id")
		}},
		table{"closed_reports", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique() // the one of the export, which is the name of the file
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("widget_id").Constrained().CascadeOnDelete()
			table.ForeignID("data_source_id").Nullable().Index().Constrained().NullOnDelete()
			table.ForeignID("answered_by").Nullable().Index().References("data_sources").NullOnDelete()
			table.String("name").Length(200)
			table.String("format").Length(8)
			table.Integer("row_count")
			table.BigInteger("bytes")
			table.Boolean("truncated")
			table.Char("scope").Length(64)
			table.JSON("filters").Nullable()
			table.ForeignID("closed_by").Nullable().References("users").NullOnDelete()
			table.Timestamps()

			table.Index("widget_id", "id")
			table.Index("organization_id", "id")
		}},
		table{"document_templates", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("widget_id").Constrained().CascadeOnDelete()
			table.String("name").Length(120)
			table.Binary("word").Nullable() // a file of a word processor, or else labels
			table.JSON("labels").Nullable()
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.Timestamps()

			table.Unique("widget_id", "name")
			table.Index("organization_id", "id")
		}},
		table{"background_runs", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.String("task").Length(24)
			table.String("subject_type").Length(16).Nullable()
			table.BigInteger("subject_id").Nullable()
			table.String("status").Length(12)
			table.String("reason").Length(64).Nullable()
			table.BigInteger("took_ms")
			table.Timestamp("created_at").Index()

			table.Index("organization_id", "id")
			table.Index("organization_id", "task", "id")
		}},
		table{"scheduled_runs", func(table *schema.Blueprint) {
			table.ID()
			table.String("command")
			table.BigInteger("exit_code")
			table.BigInteger("took_ms")
			table.Timestamp("created_at").Index()

			table.Index("command", "id")
		}},
		table{"usage_events", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("user_id").Nullable().Constrained().NullOnDelete()
			table.String("channel").Length(16)
			table.String("kind").Length(32)
			table.String("subject_type").Length(16)
			table.BigInteger("subject_id")
			table.Timestamp("occurred_at").Index()
			table.JSON("meta").Nullable()

			table.Index("organization_id", "occurred_at")
			table.Index("organization_id", "kind", "subject_type", "subject_id")
		}},
		table{"audit_events", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("user_id").Nullable().Constrained().NullOnDelete()
			table.String("user_name").Nullable()
			table.String("channel").Length(16)
			table.String("action").Length(40)
			table.String("subject_kind").Length(24).Nullable()
			table.String("subject_ref").Length(64).Nullable()
			table.String("subject_name").Nullable()
			table.JSON("details").Nullable()
			table.String("ip_address").Length(45).Nullable()
			table.Timestamp("created_at").Index()

			table.Index("organization_id", "created_at")
			table.Index("organization_id", "user_id", "created_at")
			table.Index("organization_id", "action", "created_at")
			table.Index("organization_id", "subject_ref", "created_at")
		}},
		table{"dashboard_cache_stats", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.BigInteger("dashboard_id")
			table.Date("day").Index()
			table.BigInteger("hits").Default(0)
			table.BigInteger("misses").Default(0)
			table.BigInteger("render_ms").Default(0)
			table.Timestamps()

			table.Unique("organization_id", "dashboard_id", "day")
		}},
	)
}
