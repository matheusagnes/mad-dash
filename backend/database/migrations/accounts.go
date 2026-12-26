package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// accountTables hold the people, the organizations, and who is in which.
func accountTables(ctx context.Context) error {
	return create(ctx,
		table{"organizations", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.String("name")
			table.String("slug").Unique()
			table.String("plan_code").Length(32).Default("free")
			table.JSON("settings").Nullable()
			table.String("timezone").Length(64).Nullable()
			table.JSON("cache_policy").Nullable()
			table.Timestamp("cache_cleared_at").Nullable()
			table.BigInteger("timelines_epoch").Nullable()
			table.Boolean("row_security_enforced").Default(false)
			table.Boolean("requires_second_factor").Default(false)
			table.JSON("allowed_ips").Nullable()
			table.JSON("open_hours").Nullable()
			table.Boolean("refuses_passwords").Default(false)
			table.String("referral_code").Length(16).Nullable().Unique()
			table.Timestamps()
			table.SoftDeletes()
		}},
		table{"referrals", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Index().Constrained().CascadeOnDelete()
			table.ForeignID("brought_id").Unique().References("organizations").CascadeOnDelete()
			table.Timestamp("created_at")
		}},
		table{"users", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.String("name")
			table.String("email").Unique()
			table.Timestamp("email_verified_at").Nullable()
			table.String("password")
			table.Timestamp("password_changed_at").Nullable()
			table.ForeignID("current_organization_id").Nullable().References("organizations").NullOnDelete()
			table.String("locale").Length(8).Default("en")
			table.Boolean("service").Default(false)
			table.Timestamp("deactivated_at").Nullable().Index()
			table.Timestamp("demo_expires_at").Nullable()
			table.JSON("refused_providers").Nullable()
			table.Boolean("quiet_comments").Default(false)
			table.Timestamps()
		}},
		table{"personal_access_tokens", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("user_id").Index().Constrained().CascadeOnDelete()
			table.String("method").Length(16)
			table.String("token").Length(64).Unique()
			table.ForeignID("only_in").Nullable().References("organizations").CascadeOnDelete()
			table.JSON("ended_in").Nullable()
			table.JSON("provider").Nullable()
			table.Char("provider_digest").Length(64).Nullable().Index()
			table.String("ip_address").Length(45).Nullable()
			table.String("device").Length(80).Nullable()
			table.Timestamp("last_used_at").Nullable()
			table.Timestamp("expires_at").Nullable().Index()
			table.Timestamps()
		}},
		table{"password_links", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("user_id").Index().Constrained().CascadeOnDelete()
			table.Char("token_hash").Length(64).Unique()
			table.Boolean("emailed")
			table.Timestamp("expires_at").Index()
			table.Timestamps()
		}},
		table{"social_accounts", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("user_id").Index().Constrained().CascadeOnDelete()
			table.String("provider").Length(16)
			table.String("provider_id")
			table.String("email").Nullable()
			table.Timestamp("created_at")

			table.Unique("provider", "provider_id")
		}},
		table{"passkeys", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("user_id").Index().Constrained().CascadeOnDelete()
			table.String("name").Length(80)
			table.Char("credential_id").Length(64).Unique()
			table.Text("credential")
			table.Timestamp("last_used_at").Nullable()
			table.Timestamps()
		}},
		table{"push_devices", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("user_id").Index().Constrained().CascadeOnDelete()
			table.ForeignID("token_id").Nullable().Index().References("personal_access_tokens").CascadeOnDelete()
			table.ForeignID("only_in").Nullable().References("organizations").CascadeOnDelete()
			table.String("name").Length(120)
			table.Text("address")
			table.Char("address_hash").Length(64).Unique()
			table.Timestamp("last_sent_at").Nullable()
			table.String("last_error").Nullable()
			table.Timestamps()
		}},
		table{"second_factors", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("user_id").Unique().Constrained().CascadeOnDelete()
			table.Text("secret")
			table.Timestamp("confirmed_at").Nullable()
			table.BigInteger("last_step").Default(0)
			table.Timestamps()
		}},
		table{"recovery_codes", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("second_factor_id").Constrained().CascadeOnDelete()
			table.Char("hash").Length(64)
			table.Timestamp("created_at")

			table.Unique("second_factor_id", "hash")
		}},
		table{"sign_ins", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("user_id").Nullable().Constrained().CascadeOnDelete()
			table.ForeignID("only_in").Nullable().References("organizations").CascadeOnDelete()
			table.ForeignID("by_id").Nullable().References("users").NullOnDelete()
			table.String("method").Length(16)
			table.String("outcome").Length(24)
			table.String("ip_address").Length(45).Nullable()
			table.String("device").Length(80).Nullable()
			table.Timestamp("created_at").Index()

			table.Index("user_id", "created_at")
		}},
		// The clients of the organization, each with what is only theirs.
		table{"customers", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.String("name").Length(120)
			table.String("code").Length(120).Nullable()
			table.JSON("brand_json").Default("{}")
			table.JSON("paused_json").Default("[]")
			table.Timestamp("archived_at").Nullable()
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.Timestamps()

			table.Unique("organization_id", "name")
			table.Unique("organization_id", "code")
			// For keys that also say the organization, so that no row joins two of them.
			table.Unique("organization_id", "id")
		}},
		// The own systems of the organization, which say who somebody is.
		table{"host_logins", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Index().Constrained().CascadeOnDelete()
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.String("name").Length(120)
			table.Text("secret")
			table.Boolean("enabled")
			table.Boolean("adds_people")
			table.Boolean("opens_studio")
			table.JSON("can_json")
			table.Timestamp("last_used_at").Nullable()
			table.String("last_refusal").Length(24).Nullable()
			table.Timestamp("last_refused_at").Nullable()
			table.Timestamps()
		}},
		table{"personal_access_tokens", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("user_id").Index().Constrained().CascadeOnDelete()
			table.String("method").Length(16)
			table.String("token").Length(64).Unique()
			table.ForeignID("only_in").Nullable().References("organizations").CascadeOnDelete()
			table.JSON("ended_in").Nullable()
			table.ForeignID("host_login_id").Nullable().Index().Constrained().CascadeOnDelete()
			table.ForeignID("customer_id").Nullable().Index().Constrained().CascadeOnDelete()
			table.JSON("can_json").Nullable()
			table.JSON("provider").Nullable()
			table.Char("provider_digest").Length(64).Nullable().Index()
			table.String("ip_address").Length(45).Nullable()
			table.String("device").Length(80).Nullable()
			table.Timestamp("last_used_at").Nullable()
			table.Timestamp("expires_at").Nullable().Index()
			table.Timestamps()
		}},
		table{"organization_user", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("user_id").Constrained().CascadeOnDelete()
			table.String("role").Length(16)
			table.Boolean("external").Default(false)
			table.Timestamp("invited_at").Nullable()
			table.Timestamp("joined_at").Nullable()
			table.String("provision_source").Length(16).Default("local")
			table.String("external_id").Nullable()
			table.Timestamp("deactivated_at").Nullable()
			table.Boolean("awaits_directory").Default(false)
			table.Boolean("operational_monitoring").Default(false)
			table.Timestamp("monitoring_granted_at").Nullable()
			table.ForeignID("monitoring_granted_by").Nullable().References("users").NullOnDelete()
			table.Timestamps()

			table.Unique("organization_id", "user_id")
			table.Index("organization_id", "deactivated_at")
			table.Index("organization_id", "external_id")
		}},
		table{"api_keys", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("user_id").Unique().Constrained().CascadeOnDelete()
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.String("prefix").Length(16)
			table.Char("hash").Length(64).Unique()
			table.Char("previous_hash").Length(64).Nullable().Unique()
			table.Timestamp("previous_until").Nullable()
			table.JSON("scopes").Nullable()
			table.Timestamp("last_used_at").Nullable()
			table.Timestamp("expires_at").Nullable()
			table.Timestamp("revoked_at").Nullable()
			table.Timestamps()

			table.Index("organization_id", "revoked_at")
		}},
		table{"api_key_usage", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("api_key_id").Constrained().CascadeOnDelete()
			table.Date("day")
			table.String("scope").Length(32)
			table.String("command").Length(16).Default("")
			table.BigInteger("requests")
			table.BigInteger("refused")
			table.BigInteger("failed")

			table.Unique("api_key_id", "day", "scope", "command")
			table.Index("day")
		}},
		table{"content_repositories", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Unique().Constrained().CascadeOnDelete()
			table.Text("url")
			table.String("branch")
			table.String("folder").Default("")
			table.String("username").Default("")
			table.Text("token").Nullable()
			table.String("applied_commit").Length(40).Nullable()
			table.Timestamp("applied_at").Nullable()
			table.Timestamps()
		}},
		table{"webhooks", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Index().Constrained().CascadeOnDelete()
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.String("name").Length(120)
			table.Text("url")
			table.String("host")
			table.Text("secret")
			table.Text("old_secret").Nullable()
			table.Timestamp("old_secret_until").Nullable()
			table.JSON("events")
			table.Boolean("enabled")
			table.BigInteger("given_up").Default(0)
			table.Timestamp("last_delivered_at").Nullable()
			table.String("last_error").Nullable()
			table.String("stopped_for").Length(16).Nullable()
			table.Timestamps()
		}},
		table{"webhook_deliveries", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("webhook_id").Constrained().CascadeOnDelete()
			table.String("event").Length(48)
			table.Text("body")
			table.String("status").Length(16)
			table.BigInteger("attempts").Default(0)
			table.Integer("http_status").Nullable()
			table.String("error").Nullable()
			table.Timestamp("next_attempt_at").Nullable()
			table.Timestamp("delivered_at").Nullable()
			table.Timestamps()

			table.Index("webhook_id", "id")
			table.Index("status", "next_attempt_at")
			table.Index("created_at")
		}},
		table{"organization_invitations", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.String("email")
			table.String("role").Length(16)
			table.ForeignID("customer_id").Nullable().Constrained().CascadeOnDelete()
			table.Char("token").Length(64).Unique()
			table.ForeignID("invited_by").Nullable().References("users").NullOnDelete()
			table.Timestamp("expires_at")
			table.Timestamp("accepted_at").Nullable()
			table.Timestamps()

			table.Index("organization_id", "email")
			table.Index("email", "accepted_at")
		}},
		table{"onboarding_states", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("user_id").Constrained().CascadeOnDelete()
			table.JSON("steps").Nullable()
			table.Timestamp("started_at").Nullable()
			table.Timestamp("skipped_at").Nullable()
			table.Timestamp("completed_at").Nullable()
			table.Timestamp("sample_data_at").Nullable()
			table.String("intent").Length(20).Nullable()
			table.Timestamps()

			table.Unique("organization_id", "user_id")
		}},
		table{"demo_sessions", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Unique().Constrained().CascadeOnDelete()
			table.ForeignID("user_id").Unique().Constrained().CascadeOnDelete()
			table.String("database_path")
			table.ULID("dashboard_ulid")
			table.Timestamp("expires_at").Index()
			table.Timestamps()
		}},
	)
}
