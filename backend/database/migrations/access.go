package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// accessTables hold who may see what.
func accessTables(ctx context.Context) error {
	return create(ctx,
		table{"access_groups", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.String("name").Length(160)
			table.String("description").Length(1000).Nullable()
			table.Boolean("blocks_downloads").Default(false)
			table.JSON("abilities").Nullable()
			table.Integer("assistant_monthly").Nullable()
			table.JSON("agent_tools").Nullable()
			// The team of a customer, or its people.
			table.BigInteger("customer_id").Nullable()
			table.String("customer_part").Length(8).Nullable()
			table.Timestamps()

			table.Unique("organization_id", "name")
			table.Unique("customer_id", "customer_part")
			table.Foreign("organization_id", "customer_id").References("customers", "organization_id", "id").CascadeOnDelete()
			// For keys that also say the organization, so that no row joins two of them.
			table.Unique("organization_id", "id")
		}},
		table{"access_group_members", func(table *schema.Blueprint) {
			table.BigInteger("organization_id")
			table.BigInteger("access_group_id")
			table.BigInteger("user_id")
			table.Boolean("manages").Default(false)

			table.Primary("access_group_id", "user_id")
			table.Index("organization_id", "user_id")
			table.Foreign("organization_id", "access_group_id").References("access_groups", "organization_id", "id").CascadeOnDelete()
			table.Foreign("organization_id", "user_id").References("organization_user", "organization_id", "user_id").CascadeOnDelete()
		}},
		table{"access_grants", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.String("subject_type").Length(16)
			table.BigInteger("subject_id")
			table.ForeignID("user_id").Constrained().CascadeOnDelete()
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.String("permission").Length(16).Default("edit")
			table.String("queries").Length(16).Default("sql")
			table.Timestamps()

			table.Unique("subject_type", "subject_id", "user_id")
			table.Index("organization_id", "user_id", "subject_type")
		}},
		table{"group_access_grants", func(table *schema.Blueprint) {
			table.ID()
			table.BigInteger("organization_id")
			table.BigInteger("access_group_id")
			table.String("subject_type").Length(16)
			table.BigInteger("subject_id")
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.String("permission").Length(16).Default("edit")
			table.String("queries").Length(16).Default("sql")
			table.Timestamps()

			table.Unique("subject_type", "subject_id", "access_group_id")
			table.Index("organization_id", "subject_type", "subject_id")
			table.Foreign("organization_id", "access_group_id").References("access_groups", "organization_id", "id").CascadeOnDelete()
		}},
		table{"data_source_row_rules", func(table *schema.Blueprint) {
			table.ID()
			table.BigInteger("organization_id")
			table.BigInteger("data_source_id")
			table.String("schema_name").Length(64).Default("")
			table.String("table_name").Length(64)
			table.String("mode").Length(16)
			table.String("column_name").Length(64).Nullable()
			table.Text("column_type").Nullable()
			table.String("attribute_name").Length(64).Nullable()
			table.JSON("known_columns").Nullable()
			table.Timestamps()

			table.Unique("data_source_id", "schema_name", "table_name")
			table.Unique("organization_id", "id")
			table.Foreign("organization_id", "data_source_id").References("data_sources", "organization_id", "id").CascadeOnDelete()
		}},
		table{"data_source_row_grants", func(table *schema.Blueprint) {
			table.ID()
			table.BigInteger("organization_id")
			table.BigInteger("row_rule_id")
			table.BigInteger("user_id").Nullable()
			table.BigInteger("access_group_id").Nullable()
			table.JSON("allowed_values")
			table.Boolean("every_row").Default(false)
			table.Timestamps()

			table.Unique("row_rule_id", "user_id")
			table.Unique("row_rule_id", "access_group_id")
			table.Foreign("organization_id", "row_rule_id").References("data_source_row_rules", "organization_id", "id").CascadeOnDelete()
			table.Foreign("organization_id", "user_id").References("organization_user", "organization_id", "user_id").CascadeOnDelete()
			table.Foreign("organization_id", "access_group_id").References("access_groups", "organization_id", "id").CascadeOnDelete()
		}},
		table{"data_source_hidden_columns", func(table *schema.Blueprint) {
			table.ID()
			table.BigInteger("organization_id")
			table.BigInteger("row_rule_id")
			table.String("column_name").Length(64)
			table.Boolean("everyone")
			table.Timestamps()

			table.Unique("row_rule_id", "column_name")
			table.Unique("organization_id", "id")
			table.Foreign("organization_id", "row_rule_id").References("data_source_row_rules", "organization_id", "id").CascadeOnDelete()
		}},
		table{"data_source_hidden_column_groups", func(table *schema.Blueprint) {
			table.BigInteger("organization_id")
			table.BigInteger("hidden_column_id")
			table.BigInteger("access_group_id")

			table.Primary("hidden_column_id", "access_group_id")
			table.Index("organization_id", "access_group_id")
			table.Foreign("organization_id", "hidden_column_id").References("data_source_hidden_columns", "organization_id", "id").CascadeOnDelete()
			table.Foreign("organization_id", "access_group_id").References("access_groups", "organization_id", "id").CascadeOnDelete()
		}},
		table{"member_attributes", func(table *schema.Blueprint) {
			table.ID()
			table.BigInteger("organization_id")
			table.BigInteger("user_id")
			table.String("source").Length(16)
			table.JSON("attribute_values")
			table.Timestamps()

			table.Unique("organization_id", "user_id", "source")
			table.Foreign("organization_id", "user_id").References("organization_user", "organization_id", "user_id").CascadeOnDelete()
		}},
	)
}
