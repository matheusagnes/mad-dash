package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// connectorTables hold the accounts that people connect in other services, and what is read of
// them.
func connectorTables(ctx context.Context) error {
	return create(ctx,
		table{"connector_apps", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.String("app").Length(40)
			table.String("client_id")
			table.Text("secret")
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.Timestamps()

			table.Unique("organization_id", "app")
		}},
		table{"connector_links", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.Char("token_hash").Length(64).Unique()
			table.String("name").Length(120)
			table.String("external_id").Length(120)
			table.JSON("connectors")
			// Without references: a link stays until its connections are released, whoever is gone.
			table.BigInteger("customer_id").Nullable()
			table.Integer("every_hours").Default(24)
			table.Text("return_url").Nullable()
			table.BigInteger("created_by")
			table.Timestamp("expires_at").Index()
			table.Timestamps()

			table.Index("organization_id", "external_id")
		}},
		table{"connector_connections", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.String("connector").Length(40)
			table.String("name").Length(120)
			table.String("identity").Nullable()
			table.String("identity_ref").Nullable()
			table.JSON("fields")
			table.Text("secret")
			// Whether the app is the one of the organization, and not the one of the installation.
			table.Boolean("own_app").Default(false)
			table.String("client_id").Nullable()
			table.String("status").Length(16)
			table.String("error").Length(64).Nullable()
			table.String("error_reason").Length(64).Nullable()
			table.Timestamp("access_until").Nullable()
			table.Timestamp("renew_until").Nullable()
			table.Timestamp("renewed_at").Nullable()
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.ForeignID("connector_link_id").Nullable().Constrained().NullOnDelete()
			table.Timestamps()

			table.Index("organization_id", "name")
			table.Index("status", "renew_until")
		}},
		table{"connector_handshakes", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("user_id").Constrained().CascadeOnDelete()
			table.Char("state_hash").Length(64).Unique()
			table.String("connector").Length(40)
			table.ForeignID("connector_connection_id").Nullable().Constrained().CascadeOnDelete()
			table.ForeignID("connector_link_id").Nullable().Constrained().CascadeOnDelete()
			table.Text("secret")
			table.Timestamp("expires_at").Index()
			table.Timestamps()
		}},
		table{"connector_accounts", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("connector_connection_id").Constrained().CascadeOnDelete()
			table.ForeignID("data_source_id").Constrained().CascadeOnDelete()
			table.String("connector").Length(40)
			table.String("reference")
			table.String("name")
			table.String("currency").Length(3).Nullable()
			table.String("timezone").Length(64).Nullable()
			table.JSON("details")
			table.JSON("options")
			table.Integer("every_hours").Default(24)
			table.Boolean("enabled").Default(true)
			table.Timestamp("next_at").Nullable().Index()
			table.String("external_id").Length(120).Nullable()
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.Timestamps()

			table.Unique("data_source_id", "connector", "reference")
			table.Index("connector_connection_id")
			table.Index("organization_id", "name")
			table.Index("organization_id", "external_id")
		}},
		table{"connector_tables", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("connector_account_id").Constrained().CascadeOnDelete()
			table.String("stream").Length(63)
			table.String("table_name").Length(63)
			table.Boolean("enabled").Default(true)
			table.JSON("personal")
			// Until when the changes were read, or the days.
			table.Timestamp("mark").Nullable()
			table.Timestamp("since").Nullable()
			// When all of a table of changes was read, and not only what changed.
			table.Timestamp("whole_at").Nullable()
			table.JSON("missing")
			table.JSON("fresh")
			// What was read the last time, for the services that say when nothing changed.
			table.Text("version").Nullable()
			// When somebody was told that it is not being read. It is empty while it is.
			table.Timestamp("told_at").Nullable()
			table.BigInteger("rows").Nullable()
			table.Timestamp("synced_at").Nullable()
			table.BigInteger("last_run_id").Nullable()
			table.Timestamps()

			table.Unique("connector_account_id", "stream")
			table.Index("organization_id", "table_name")
		}},
		table{"connector_runs", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("connector_table_id").Constrained().CascadeOnDelete()
			table.String("kind").Length(16)
			table.String("status").Length(16)
			table.JSON("progress")
			table.BigInteger("rows_read").Default(0)
			table.String("error").Length(64).Nullable()
			table.String("error_reason").Length(64).Nullable()
			table.ForeignID("requested_by").Nullable().References("users").NullOnDelete()
			table.Timestamp("ready_at")
			table.Timestamp("started_at").Nullable()
			table.Timestamp("finished_at").Nullable()
			// Only so many run at once in the installation.
			table.Integer("slot").Nullable().Unique()
			// One run of a table at a time.
			table.BigInteger("open_table_id").Nullable().Unique()
			table.Timestamps()

			table.Index("status", "ready_at")
			table.Index("connector_table_id", "id")
		}},
		table{"widget_outlets", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("widget_id").Constrained().CascadeOnDelete()
			table.ForeignID("connector_connection_id").Index().Constrained().CascadeOnDelete()
			table.String("name").Length(120)
			table.JSON("place")
			table.JSON("types")
			table.String("schedule_kind").Length(8)
			table.SmallInteger("hour")
			table.SmallInteger("weekday").Nullable()
			table.SmallInteger("monthday").Nullable()
			table.String("timezone").Length(64).Default("UTC")
			table.Boolean("enabled").Default(true).Index()
			table.ForeignID("customer_id").Nullable().Index().Constrained().CascadeOnDelete()
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.ForeignID("run_as_user_id").Nullable().References("users").NullOnDelete()
			table.Boolean("execution_bound").Default(false)
			table.Text("customers_json").Default("[]")
			table.Timestamp("last_run_at").Nullable()
			table.Timestamp("last_sent_at").Nullable()
			table.BigInteger("sent_rows").Nullable()
			table.JSON("last_delivery").Nullable()
			table.Timestamps()

			table.Index("organization_id", "widget_id")
		}},
	)
}
