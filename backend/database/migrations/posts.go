package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// postTables hold what is written for the social networks. The logins are apart from the ones of the
// connectors: those only read, and these may publish.
func postTables(ctx context.Context) error {
	return create(ctx,
		table{"post_logins", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.String("service").Length(40)
			table.String("identity").Nullable()
			table.String("identity_ref").Nullable()
			table.Text("secret")
			table.String("client_id")
			table.String("status").Length(16)
			table.String("error").Length(64).Nullable()
			table.String("error_reason").Length(64).Nullable()
			table.Timestamp("access_until").Nullable()
			table.Timestamp("renew_until").Nullable()
			table.Timestamp("renewed_at").Nullable()
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.Timestamps()

			table.Index("organization_id", "service")
			table.Index("status", "renew_until")
		}},
		table{"post_handshakes", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("user_id").Constrained().CascadeOnDelete()
			table.Char("state_hash").Length(64).Unique()
			table.String("service").Length(40)
			table.ForeignID("post_login_id").Nullable().Constrained().CascadeOnDelete()
			table.Text("secret")
			table.Timestamp("expires_at").Index()
			table.Timestamps()
		}},
		table{"post_profiles", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("post_login_id").Constrained().CascadeOnDelete()
			table.ForeignID("customer_id").Nullable().Constrained().CascadeOnDelete()
			table.String("network").Length(40)
			table.String("reference")
			table.String("name")
			table.JSON("details")
			table.Boolean("enabled").Default(false)
			table.Integer("per_day")
			table.ForeignID("enabled_by").Nullable().References("users").NullOnDelete()
			table.Timestamps()

			// Through two logins it is the same page, and it would count two limits.
			table.Unique("organization_id", "network", "reference")
			table.Index("organization_id", "customer_id")
		}},
		table{"post_files", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("customer_id").Nullable().Constrained().CascadeOnDelete()
			table.String("name")
			table.String("kind").Length(8)
			table.String("type").Length(40)
			table.BigInteger("bytes")
			table.Integer("width")
			table.Integer("height")
			table.Double("seconds")
			table.Char("digest").Length(64)
			table.String("origin").Length(24)
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.Timestamps()

			table.Index("organization_id", "customer_id")
		}},
		table{"post_snippets", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("customer_id").Nullable().Constrained().CascadeOnDelete()
			table.String("kind").Length(16)
			table.String("name").Length(60)
			table.Text("text")
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.Timestamps()

			table.Index("organization_id", "customer_id", "kind")
		}},
		table{"posts", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("customer_id").Nullable().Constrained().CascadeOnDelete()
			table.String("title").Length(200)
			table.Text("text")
			table.JSON("files")
			// What the people of the organization or the customer said of it, and of which content.
			table.String("review").Length(16).Default("")
			table.Char("review_digest").Length(64).Nullable()
			table.String("status").Length(16)
			table.Timestamp("publish_at").Nullable()
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.ForeignID("updated_by").Nullable().References("users").NullOnDelete()
			table.Timestamps()

			table.Index("organization_id", "publish_at")
			table.Index("organization_id", "customer_id")
		}},
		table{"post_targets", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("post_id").Constrained().CascadeOnDelete()
			table.ForeignID("post_profile_id").Nullable().Constrained().NullOnDelete()
			table.String("network").Length(40)
			table.String("profile_name")
			table.String("kind").Length(16)
			table.Text("text").Nullable()
			table.JSON("options")
			table.String("status").Length(16)
			// What a person confirmed: exactly this, there, at that time.
			table.Char("digest").Length(64).Nullable()
			table.ForeignID("confirmed_by").Nullable().References("users").NullOnDelete()
			table.Timestamp("confirmed_at").Nullable()
			// Somebody asked for a change after that, so it stays in until a person confirms it again.
			table.Boolean("held").Default(false)
			// Where the publishing is, and until when one server has it.
			table.String("stage").Length(16).Default("")
			table.Timestamp("next_at").Nullable()
			table.Timestamp("due_at").Nullable()
			table.Integer("attempts").Default(0)
			table.Integer("looks").Default(0)
			table.Text("reference").Nullable()
			table.Timestamp("sent_at").Nullable()
			table.Timestamp("published_at").Nullable()
			table.String("remote_id").Nullable()
			table.Text("url").Nullable()
			table.String("error").Length(40).Nullable()
			table.String("error_reason").Length(64).Nullable()
			// The words that went out, which the post may not have any more.
			table.Text("sent_text").Nullable()
			table.Timestamps()

			table.Unique("post_id", "post_profile_id")
			table.Index("next_at", "status")
			table.Index("post_profile_id", "sent_at")
		}},
		table{"post_links", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("customer_id").Nullable().Index().Constrained().CascadeOnDelete()
			table.String("name").Length(120)
			table.Char("token").Length(64).Unique()
			table.String("password").Nullable()
			table.String("last_day").Length(10).Nullable()
			table.Text("posts")
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.Timestamp("answered_at").Nullable().Index()
			table.Timestamp("stopped_at").Nullable()
			table.Timestamp("revoked_at").Nullable()
			table.Timestamps()

			table.Index("organization_id", "revoked_at")
		}},
		table{"post_notes", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("post_id").Constrained().CascadeOnDelete()
			table.ForeignID("user_id").Nullable().Constrained().NullOnDelete()
			table.String("author").Length(120)
			table.String("kind").Length(16)
			table.Text("text")
			table.Char("digest").Length(64)
			table.ForeignID("post_link_id").Nullable().Constrained().NullOnDelete()
			table.Boolean("shared").Default(false)
			table.Timestamps()

			table.Index("post_id", "id")
		}},
		// The accounts whose ads people change from here, through a login that may. The connectors read the same
		// ones through another.
		table{"ad_accounts", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("post_login_id").Constrained().CascadeOnDelete()
			table.ForeignID("customer_id").Nullable().Constrained().CascadeOnDelete()
			table.String("network").Length(40)
			table.String("reference")
			table.String("name")
			table.String("currency").Length(8)
			table.String("timezone").Length(64)
			table.Boolean("enabled").Default(false)
			// In hundredths of the currency. Nothing that spends begins without it.
			table.BigInteger("monthly_cap").Nullable()
			table.ForeignID("enabled_by").Nullable().References("users").NullOnDelete()
			table.Timestamps()

			table.Unique("organization_id", "network", "reference")
			table.Index("organization_id", "customer_id")
		}},
		table{"ad_changes", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("ad_account_id").Nullable().Constrained().NullOnDelete()
			table.ForeignID("customer_id").Nullable().Constrained().CascadeOnDelete()
			table.String("network").Length(40)
			table.String("account_name")
			table.String("currency").Length(8)
			table.String("kind").Length(16)
			table.String("level").Length(16)
			table.String("reference").Length(64)
			table.String("why").Length(500).Default("")
			table.JSON("found")
			table.JSON("creative").Nullable()
			table.JSON("boost").Nullable()
			table.String("campaign").Length(64).Nullable()
			table.Timestamp("made_at").Nullable()
			// What the network said that the account had spent in the month, and what this may add to it.
			table.BigInteger("spent").Nullable()
			table.BigInteger("may_spend").Default(0)
			table.Timestamp("read_at")
			table.String("status").Length(16)
			table.Char("digest").Length(64).Nullable()
			table.ForeignID("proposed_by").Nullable().References("users").NullOnDelete()
			table.ForeignID("confirmed_by").Nullable().References("users").NullOnDelete()
			table.Timestamp("confirmed_at").Nullable()
			table.Timestamp("next_at").Nullable()
			table.Integer("attempts").Default(0)
			table.Integer("looks").Default(0)
			table.Timestamp("sent_at").Nullable()
			table.Timestamp("done_at").Nullable()
			table.String("error").Length(40).Nullable()
			table.String("error_reason").Length(64).Nullable()
			table.Timestamps()

			table.Index("organization_id", "id")
			table.Index("next_at", "status")
			table.Index("ad_account_id", "sent_at")
		}},
	)
}
