package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// deliveryTables hold what is sent, and where to.
func deliveryTables(ctx context.Context) error {
	return create(ctx,
		table{"mail_settings", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Unique().Constrained().CascadeOnDelete()
			table.String("sender_name").Length(120).Nullable()
			table.String("reply_to").Nullable()
			table.String("style").Length(16)
			table.JSON("domains").Nullable()
			table.String("host").Nullable()
			table.Integer("port").Nullable()
			table.String("encryption").Length(16).Nullable()
			table.String("username").Nullable()
			table.Text("password").Nullable()
			table.String("sender_address").Nullable()
			table.Timestamps()
		}},
		table{"notification_channels", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.String("type").Length(16)
			table.String("name")
			table.Text("config").Nullable()
			table.Boolean("enabled").Default(true)
			table.Timestamp("last_delivery_at").Nullable()
			table.Text("last_error").Nullable()
			table.Timestamp("last_error_at").Nullable()
			table.Timestamp("heard_at").Nullable()
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.Timestamps()
			table.SoftDeletes()
			table.BigInteger("deleted_by").Nullable()

			table.Index("organization_id", "enabled")
			table.Index("organization_id", "type")
			table.Index("organization_id", "deleted_at")
		}},
		table{"whatsapp_people", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.Char("phone").Length(64).Nullable()
			table.Char("account").Length(64).Nullable()
			table.Boolean("stopped").Default(false)
			table.Timestamp("asked_at").Nullable()

			table.Unique("organization_id", "phone")
			table.Index("organization_id", "account")
		}},
		table{"whatsapp_messages", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("notification_channel_id").Index().Constrained().CascadeOnDelete()
			table.String("message").Nullable().Index()
			table.String("status").Length(16)
			table.Integer("code").Nullable()
			table.Timestamps()

			table.Index("organization_id", "created_at")
		}},
		table{"widget_alerts", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("widget_id").Constrained().CascadeOnDelete()
			table.ForeignID("dashboard_id").Nullable().Index().Constrained().CascadeOnDelete()
			table.String("metric_path")
			table.String("operator").Length(3)
			table.Decimal("threshold", 20, 6)
			table.String("aggregation").Length(20).Default("first")
			table.JSON("recipients")
			table.Text("schedule_json").Default(`{"kind":"minutes","hour":0,"weekday":null,"monthday":null,"timezone":"UTC","every":15}`)
			table.Timestamp("checked_at").Nullable()
			table.SmallInteger("cooldown_minutes").Default(60)
			table.Boolean("only_once").Default(false)
			table.Text("attachments").Default("[]")
			table.Text("summary").Nullable()
			table.Boolean("enabled").Default(true).Index()
			table.Timestamp("last_triggered_at").Nullable()
			table.Decimal("last_value", 20, 6).Nullable()
			table.ForeignID("customer_id").Nullable().Index().Constrained().CascadeOnDelete()
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.ForeignID("run_as_user_id").Nullable().References("users").NullOnDelete()
			table.Boolean("execution_bound").Default(false)
			table.Boolean("personal").Default(false)
			table.Text("customers_json").Default("[]")
			table.Char("last_value_scope_hash").Length(64).Nullable()
			table.String("last_state").Length(40).Nullable()
			table.JSON("last_evaluation").Nullable()
			table.Timestamps()
			table.SoftDeletes()
			table.BigInteger("deleted_by").Nullable()

			table.Index("organization_id", "widget_id")
			table.Index("organization_id", "deleted_at")
		}},
		table{"widget_alert_channels", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("widget_alert_id").Constrained().CascadeOnDelete()
			table.ForeignID("notification_channel_id").Index().Constrained().CascadeOnDelete()

			table.Unique("widget_alert_id", "notification_channel_id")
		}},
		table{"widget_alert_groups", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("widget_alert_id").Constrained().CascadeOnDelete()
			table.ForeignID("access_group_id").Index().Constrained().CascadeOnDelete()

			table.Unique("widget_alert_id", "access_group_id")
		}},
		table{"dashboard_subscriptions", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("dashboard_id").Constrained().CascadeOnDelete()
			table.JSON("recipients")
			table.String("schedule_kind").Length(8)
			table.SmallInteger("hour")
			table.SmallInteger("weekday").Nullable()
			table.SmallInteger("monthday").Nullable()
			table.String("timezone").Length(64).Default("UTC")
			table.Boolean("enabled").Default(true)
			table.Timestamp("last_sent_at").Nullable()
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.JSON("attachments").Nullable()
			table.JSON("filters").Nullable()
			table.Boolean("charts").Default(true)
			table.Boolean("only_with_rows").Default(false)
			table.String("subject").Length(200).Nullable()
			table.String("reply_to").Nullable()
			table.Text("summary").Nullable()
			table.String("mode").Length(16).Default("digest")
			table.JSON("insight_json").Nullable()
			table.ForeignID("customer_id").Nullable().Index().Constrained().CascadeOnDelete()
			table.ForeignID("run_as_user_id").Nullable().References("users").NullOnDelete()
			table.Boolean("execution_bound").Default(false)
			table.Boolean("personal").Default(false)
			table.Text("customers_json").Default("[]")
			table.JSON("last_delivery").Nullable()
			table.Timestamps()
			table.SoftDeletes()
			table.BigInteger("deleted_by").Nullable()

			table.Index("enabled", "schedule_kind")
			table.Index("organization_id", "dashboard_id")
			table.Index("organization_id", "deleted_at")
		}},
		table{"dashboard_subscription_channels", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("dashboard_subscription_id").Constrained().CascadeOnDelete()
			table.ForeignID("notification_channel_id").Index().Constrained().CascadeOnDelete()

			table.Unique("dashboard_subscription_id", "notification_channel_id")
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
		table{"dashboard_subscription_groups", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("dashboard_subscription_id").Constrained().CascadeOnDelete()
			table.ForeignID("access_group_id").Index().Constrained().CascadeOnDelete()

			table.Unique("dashboard_subscription_id", "access_group_id")
		}},
	)
}
