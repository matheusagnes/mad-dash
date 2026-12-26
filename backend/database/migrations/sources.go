package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// sourceTables hold the databases of the customers, and what is known of them.
func sourceTables(ctx context.Context) error {
	return create(ctx,
		table{"data_sources", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.String("name")
			table.String("engine").Length(16)
			table.String("mode").Length(16).Default("direct")
			table.String("host").Nullable()
			table.Integer("port").Nullable()
			table.String("database").Nullable()
			table.String("username").Nullable()
			table.Text("password").Nullable()
			// Another login, which is the only one that writes.
			table.String("write_username").Nullable()
			table.Text("write_password").Nullable()
			table.String("ssh_host").Nullable()
			table.Integer("ssh_port").Nullable()
			table.String("ssh_user").Nullable()
			table.Text("ssh_password").Nullable()
			table.Text("ssh_private_key").Nullable()
			table.Boolean("ssh_use_key").Default(false)
			table.Boolean("read_only").Default(true)
			table.JSON("options").Nullable()
			table.String("status").Length(16).Default("unknown")
			table.String("server_version").Nullable()
			table.Timestamp("last_checked_at").Nullable()
			table.JSON("sync_rhythm").Nullable()
			table.Timestamp("sync_at").Nullable().Index()
			table.JSON("table_filter").Nullable()
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.Boolean("restricted").Default(false)
			table.ForeignID("customer_id").Nullable().Index().Constrained()
			table.Boolean("per_customer").Default(false)
			table.JSON("cache_policy").Nullable()
			table.Timestamp("cache_cleared_at").Nullable()
			table.Text("credentials").Nullable()
			table.Boolean("row_security_enabled").Default(false)
			table.String("role_attribute").Length(64).Nullable()
			table.Char("row_security_connection_hash").Length(64).Nullable()
			table.Timestamps()
			table.SoftDeletes()
			table.BigInteger("deleted_by").Nullable()

			table.Index("organization_id", "name")
			table.Index("organization_id", "deleted_at")
			table.Unique("organization_id", "id")
		}},
		table{"customer_databases", func(table *schema.Blueprint) {
			table.ID()
			table.BigInteger("organization_id")
			table.ForeignID("customer_id").Constrained().CascadeOnDelete()
			// What is read for the customer, in place of the other.
			table.BigInteger("target_id")
			table.BigInteger("data_source_id")

			table.Unique("data_source_id", "customer_id")
			table.Index("organization_id", "target_id")
			table.Foreign("organization_id", "data_source_id").References("data_sources", "organization_id", "id").CascadeOnDelete()
			table.Foreign("organization_id", "target_id").References("data_sources", "organization_id", "id").CascadeOnDelete()
		}},
		table{"data_source_schemas", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("data_source_id").Unique().Constrained().CascadeOnDelete()
			table.Text("schema_json")
			table.Integer("tables_count").Default(0)
			table.Timestamp("introspected_at").Nullable()
			table.Timestamps()
		}},
		table{"browse_tables", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("data_source_id").Constrained().CascadeOnDelete()
			table.String("schema_name").Length(191).Nullable()
			table.String("table_name").Length(191)
			table.String("table_type").Length(16).Default("table")
			table.BigInteger("row_estimate").Nullable()
			table.Integer("columns_count").Default(0)
			table.JSON("columns_json").Nullable()
			table.Text("search_text")
			table.Timestamp("synced_at").Nullable()
			table.Timestamps()

			table.Unique("data_source_id", "table_name")
			table.Index("organization_id", "table_name")
		}},
		table{"table_metadata", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("data_source_id").Constrained().CascadeOnDelete()
			table.String("table_name").Length(191)
			table.String("display_name").Length(191).Nullable()
			table.String("description").Length(1000).Nullable()
			table.Boolean("is_hidden").Default(false)
			table.Boolean("is_internal").Default(false)
			table.Boolean("in_library").Default(false)
			table.String("kind").Length(16).Nullable()
			table.ForeignID("owner_id").Nullable().References("users").NullOnDelete()
			table.String("label_column").Length(191).Nullable()
			table.Timestamp("orphaned_at").Nullable()
			table.Timestamps()

			table.Unique("data_source_id", "table_name")
			table.Index("organization_id", "data_source_id")
		}},
		table{"column_metadata", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("data_source_id").Constrained().CascadeOnDelete()
			table.String("table_name").Length(191)
			table.String("column_name").Length(191)
			table.String("display_name").Length(191).Nullable()
			table.String("description").Length(1000).Nullable()
			table.Boolean("is_hidden").Default(false)
			table.Boolean("not_additive").Default(false)
			table.String("semantic_type").Length(32).Nullable()
			table.JSON("format_options").Nullable()
			table.String("read_type").Length(16).Nullable()
			table.String("reading").Length(16).Nullable()
			table.String("fk_table").Length(191).Nullable()
			table.String("fk_key_column").Length(191).Nullable()
			table.String("fk_label_column").Length(191).Nullable()
			table.Timestamp("orphaned_at").Nullable()
			table.Timestamps()

			table.Unique("data_source_id", "table_name", "column_name")
			table.Index("organization_id", "data_source_id")
		}},
		table{"sql_snippets", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.String("name").Length(80)
			table.Text("description").Nullable()
			table.Text("sql")
			table.Text("params_json")
			table.BigInteger("collection_id").Nullable()
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.Timestamps()
			table.SoftDeletes()
			table.BigInteger("deleted_by").Nullable()

			table.Unique("organization_id", "name")
			table.Index("organization_id", "updated_at")
			table.Index("organization_id", "deleted_at")
		}},
		table{"upload_imports", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("data_source_id").Nullable().Constrained().NullOnDelete()
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.String("table_name").Length(40)
			table.String("file_name")
			table.String("file_hash").Length(64)
			table.String("sheet_name").Nullable()
			table.String("mode").Length(16)
			table.Integer("row_count")
			table.JSON("columns")
			table.Char("storage_fingerprint").Length(64).Nullable()
			table.Timestamps()

			table.Index("organization_id", "table_name", "id")
			table.Index("organization_id", "storage_fingerprint", "table_name", "id")
		}},
	)
}
