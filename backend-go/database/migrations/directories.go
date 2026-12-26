package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// directoryTables hold the identity providers of the organizations.
func directoryTables(ctx context.Context) error {
	return create(ctx,
		table{"sso_connections", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Unique().Constrained().CascadeOnDelete()
			table.ULID("ulid").Unique()
			table.Boolean("enabled").Default(false)
			table.String("idp_entity_id").Nullable()
			table.Text("idp_sso_url").Nullable()
			table.Text("idp_slo_url").Nullable()
			table.JSON("idp_certificates").Nullable()
			table.String("nameid_format").Length(160).Default("urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress")
			table.Text("sp_certificate").Nullable()
			table.Text("sp_private_key").Nullable()
			table.String("request_binding").Length(16).Default("redirect")
			table.Boolean("want_assertions_signed").Default(true)
			table.Boolean("want_response_signed").Default(false)
			table.Boolean("sign_authn_requests").Default(false)
			table.Boolean("allow_idp_initiated").Default(false)
			table.SmallInteger("clock_skew_s").Default(60)
			table.Boolean("jit_provisioning").Default(true)
			table.JSON("attribute_map").Nullable()
			table.JSON("group_role_map").Nullable()
			table.String("default_role").Length(16).Default("viewer")
			table.Timestamp("last_login_at").Nullable()
			table.Timestamps()
		}},
		table{"scim_tokens", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.String("name")
			table.String("token_prefix").Length(24).Index()
			table.Char("token_hash").Length(64).Unique()
			table.Timestamp("last_used_at").Nullable()
			table.Timestamp("revoked_at").Nullable()
			table.Timestamp("expires_at").Nullable().Index()
			table.Timestamps()

			table.Index("organization_id", "revoked_at")
		}},
		table{"scim_groups", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ULID("ulid").Unique()
			table.String("display_name")
			table.String("external_id").Nullable()
			table.Timestamps()

			table.Unique("organization_id", "display_name")
			table.Index("organization_id", "external_id")
		}},
		table{"scim_group_user", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("scim_group_id").Constrained().CascadeOnDelete()
			table.ForeignID("user_id").Index().Constrained().CascadeOnDelete()
			table.Timestamps()

			table.Unique("scim_group_id", "user_id")
		}},
	)
}
