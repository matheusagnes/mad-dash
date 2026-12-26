package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// sharingTables hold the ways to a dashboard from outside.
func sharingTables(ctx context.Context) error {
	return create(ctx,
		table{"dashboard_shares", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("dashboard_id").Constrained().CascadeOnDelete()
			table.String("mode").Length(16)
			table.Char("token_hash").Length(64).Nullable().Unique()
			table.JSON("allowed_origins").Nullable()
			table.JSON("allow_params").Nullable()
			table.Timestamp("expires_at").Nullable()
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.Timestamps()

			table.Index("dashboard_id", "mode")
		}},
		table{"embed_tokens", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("jti").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("dashboard_id").Nullable().Constrained().CascadeOnDelete()
			table.ForeignID("timeline_id").Nullable().Index().Constrained().CascadeOnDelete()
			table.ForeignID("dashboard_version_id").Nullable().Constrained().NullOnDelete()
			table.String("subject").Nullable()
			table.JSON("params_json").Nullable()
			table.JSON("allow_json").Nullable()
			table.ForeignID("issued_by").Nullable().References("users").NullOnDelete()
			table.Timestamp("expires_at").Index()
			table.Timestamp("revoked_at").Nullable()
			table.Text("customers_json").Default("[]")
			table.Text("writes_json").Default("[]")
			table.Timestamp("stopped_at").Nullable()
			table.Timestamp("last_used_at").Nullable()
			table.Timestamp("created_at").Nullable()
			table.Boolean("ai_enabled").Default(false)
			table.Boolean("downloads_enabled").Default(false)
			table.Boolean("goals_shown").Default(false)
			table.Boolean("numbers_shown").Default(false)
			table.JSON("can_json").Nullable()
			table.ULID("widget_ulid").Nullable()
			table.ForeignID("theme_id").Nullable().Constrained().NullOnDelete()
			table.ForeignID("customer_id").Nullable().Index().Constrained().CascadeOnDelete()
		}},
		table{"public_links", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("dashboard_id").Nullable().Constrained().CascadeOnDelete()
			table.ForeignID("timeline_id").Nullable().Index().Constrained().CascadeOnDelete()
			table.Char("token").Length(64).Unique()
			table.Boolean("enabled").Default(true)
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.Timestamp("revoked_at").Nullable()
			table.Text("customers_json").Default("[]")
			table.Timestamp("stopped_at").Nullable()
			table.Boolean("ai_enabled").Default(false)
			table.Boolean("downloads_enabled").Default(false)
			table.Boolean("goals_shown").Default(false)
			table.Boolean("numbers_shown").Default(false)
			table.ULID("widget_ulid").Nullable()
			table.String("password").Nullable()
			table.String("last_day").Length(10).Nullable()
			table.ForeignID("customer_id").Nullable().Index().Constrained().CascadeOnDelete()
			table.BigInteger("visits").Default(0)
			table.Timestamp("last_visited_at").Nullable()
			table.Timestamps()

			table.Index("dashboard_id", "revoked_at")
		}},
		table{"translations", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.String("locale").Length(20)
			table.Char("hash").Length(64)
			table.Text("source")
			table.Text("text")
			table.Timestamps()

			table.Unique("organization_id", "locale", "hash")
		}},
	)
}
