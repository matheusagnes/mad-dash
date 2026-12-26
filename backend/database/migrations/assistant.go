package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// assistantTables hold the keys of the language models, the conversations, and the
// programs that come in through MCP.
func assistantTables(ctx context.Context) error {
	return create(ctx,
		table{"user_llm_keys", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("user_id").Index().Constrained().CascadeOnDelete()
			table.String("provider").Length(32)
			table.Text("encrypted_key").Nullable()
			table.String("key_suffix").Length(8).Default("")
			table.String("default_model").Length(200).Nullable()
			table.String("small_model").Length(200).Nullable()
			table.String("place").Length(300).Default("")
			table.Timestamp("chosen_at").Nullable()
			table.Timestamps()

			table.Unique("user_id", "provider")
		}},
		table{"organization_llm_keys", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.String("provider").Length(32)
			table.Text("encrypted_key").Nullable()
			table.String("key_suffix").Length(8).Default("")
			table.String("default_model").Length(200).Nullable()
			table.String("small_model").Length(200).Nullable()
			table.String("place").Length(300).Default("")
			table.Timestamp("chosen_at").Nullable()
			table.ForeignID("updated_by").Nullable().References("users").NullOnDelete()
			table.Timestamps()

			table.Unique("organization_id", "provider")
		}},
		table{"ai_usage_counters", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.String("period").Length(7)
			table.String("surface").Length(32)
			table.Integer("questions").Default(0)
			table.BigInteger("input_tokens").Default(0)
			table.BigInteger("output_tokens").Default(0)
			table.Timestamps()

			table.Unique("organization_id", "period", "surface")
		}},
		table{"ai_member_usage", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("user_id").Constrained().CascadeOnDelete()
			table.String("period").Length(7)
			table.Integer("questions").Default(0)
			table.Integer("shared_questions").Default(0)
			table.BigInteger("input_tokens").Default(0)
			table.BigInteger("output_tokens").Default(0)
			table.Timestamps()

			table.Unique("organization_id", "period", "user_id")
		}},
		table{"agent_conversations", func(table *schema.Blueprint) {
			table.String("id").Length(36).Primary()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("user_id").Constrained().CascadeOnDelete()
			table.String("title")
			table.String("channel").Length(20).Default("")
			table.Boolean("told").Default(false)
			table.Timestamps()

			table.Index("user_id", "updated_at")
		}},
		table{"agent_conversation_messages", func(table *schema.Blueprint) {
			table.String("id").Length(36).Primary()
			table.String("conversation_id").Length(36).Index().References("agent_conversations").CascadeOnDelete()
			table.String("role").Length(25)
			table.Text("content")
			table.Text("attachments")
			table.Text("tool_calls")
			table.Text("tool_results")
			table.Text("usage")
			table.Text("meta")
			table.Text("approval_state").Nullable()
			table.String("rating").Length(8).Nullable()
			table.String("remark").Length(1000).Nullable()
			table.Boolean("told").Default(false)
			table.Timestamps()
		}},
		table{"studies", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("user_id").Constrained().CascadeOnDelete()
			table.String("kind").Length(20)
			table.Text("question")
			table.String("title").Length(200)
			table.String("locale").Length(8)
			table.String("dashboard_ulid").Length(26).Nullable()
			table.JSON("filters")
			table.String("status").Length(12)
			table.String("cut").Length(20).Nullable()
			table.String("error").Length(60).Nullable()
			table.JSON("plan")
			table.JSON("pages") // with the charts as they were
			table.JSON("summary")
			table.Integer("queries").Default(0)
			table.Integer("calls").Default(0)
			table.BigInteger("tokens").Default(0)
			table.Timestamp("stopped_at").Nullable()
			table.Timestamps()

			table.Index("organization_id", "user_id")
		}},
		table{"mcp_access_tokens", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.String("name")
			table.String("token_prefix").Length(16).Index()
			table.Char("token_hash").Length(64).Unique()
			table.JSON("allowed_tools").Nullable()
			table.JSON("scopes").Nullable()
			table.Timestamp("last_used_at").Nullable()
			table.Timestamp("revoked_at").Nullable()
			table.Timestamp("expires_at").Nullable().Index()
			table.Timestamps()

			table.Index("organization_id", "revoked_at")
		}},
		table{"slack_apps", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Unique().Constrained().CascadeOnDelete()
			table.String("team_id").Length(32)
			table.String("team_name").Length(200)
			table.String("bot_id").Length(32)
			table.Text("secrets")
			table.Boolean("in_channels").Default(false)
			table.Timestamps()
		}},
		table{"slack_people", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("slack_app_id").Constrained().CascadeOnDelete()
			table.ForeignID("user_id").Constrained().CascadeOnDelete()
			table.String("member").Length(32)
			table.Timestamp("created_at")

			table.Unique("slack_app_id", "member")
			table.Unique("organization_id", "user_id")
		}},
		table{"slack_threads", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("slack_person_id").References("slack_people").CascadeOnDelete()
			table.String("channel").Length(32)
			table.String("thread").Length(32)
			table.String("conversation_id").Length(36).Index().References("agent_conversations").CascadeOnDelete()
			table.Timestamp("created_at")

			table.Unique("slack_person_id", "channel", "thread")
		}},
		table{"oauth_clients", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.String("name").Length(120)
			table.JSON("redirect_uris")
			table.Timestamps()
		}},
		table{"oauth_grants", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("user_id").Constrained().CascadeOnDelete()
			table.ForeignID("client_id").References("oauth_clients").CascadeOnDelete()
			table.ForeignID("token_id").Nullable().Index().References("mcp_access_tokens").CascadeOnDelete()
			table.JSON("scopes")
			table.Text("redirect_uri")
			table.String("challenge").Length(64)
			table.Char("code_hash").Length(64).Unique()
			table.Timestamp("code_expires_at")
			table.Char("renewal_hash").Length(64).Nullable().Unique()
			table.Char("spent_hash").Length(64).Nullable().Index()
			table.Timestamp("renewal_expires_at").Nullable()
			table.Timestamps()
		}},
		table{"mcp_access_logs", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("token_id").References("mcp_access_tokens").CascadeOnDelete()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.String("tool").Length(64).Index()
			table.Boolean("ok").Default(true)
			table.Integer("duration_ms").Nullable()
			table.String("error_code").Length(64).Nullable()
			table.Text("args_summary").Nullable()
			table.Timestamp("created_at").Nullable().Index()

			table.Index("token_id", "created_at")
		}},
	)
}
