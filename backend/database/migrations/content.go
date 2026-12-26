package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// contentTables hold models, widgets and dashboards.
func contentTables(ctx context.Context) error {
	err := create(ctx,
		table{"collections", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.String("name").Length(120)
			table.String("slug")
			table.Text("description").Nullable()
			table.String("color").Length(16).Nullable()
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			// A folder in another one is seen and changed by who sees and changes that one too.
			table.ForeignID("parent_id").Nullable().Index().References("collections").NullOnDelete()
			// The folder of one person, which nobody else but the administrators sees.
			table.ForeignID("person_id").Nullable().References("users").NullOnDelete()
			table.Boolean("restricted").Default(false)
			table.Boolean("official").Default(false)
			table.ForeignID("customer_id").Nullable().Index().Constrained()
			table.Timestamps()
			table.SoftDeletes()
			table.BigInteger("deleted_by").Nullable()

			table.Unique("organization_id", "slug")
			table.Unique("organization_id", "person_id")
			table.Index("organization_id", "name")
			table.Index("organization_id", "deleted_at")
		}},
		table{"datasets", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Index().Constrained().CascadeOnDelete()
			table.ForeignID("data_source_id").Constrained().CascadeOnDelete()
			table.String("name")
			table.String("slug")
			table.Text("description").Nullable()
			table.JSON("definition")
			table.Char("definition_hash").Length(40).Index()
			table.Integer("version").Default(1)
			table.String("status").Length(16).Default("draft")
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.ForeignID("owner_id").Nullable().References("users").NullOnDelete()
			table.ForeignID("collection_id").Nullable().Constrained().NullOnDelete()
			table.JSON("materialization").Nullable()
			table.String("search_field").Length(64).Nullable()
			table.Timestamp("verified_at").Nullable()
			table.ForeignID("verified_by").Nullable().References("users").NullOnDelete()
			table.String("verification_note").Length(500).Nullable()
			table.Timestamp("verification_revoked_at").Nullable()
			table.String("verification_revoked_reason").Length(32).Nullable()
			table.Timestamps()
			table.SoftDeletes()
			table.BigInteger("deleted_by").Nullable()

			table.Unique("organization_id", "slug")
			table.Index("organization_id", "deleted_at")
			table.Index("organization_id", "verified_at")
		}},
		table{"dataset_rollups", func(table *schema.Blueprint) {
			table.ID()
			table.String("ulid").Length(26).Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("dataset_id").Constrained().CascadeOnDelete()
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.String("name")
			table.JSON("definition")
			table.JSON("schedule").Nullable()
			table.String("status").Length(16).Default("idle")
			table.Timestamp("last_run_at").Nullable().Index()
			table.BigInteger("last_row_count").Nullable()
			table.String("error").Length(500).Nullable()
			table.String("token").Length(32).Nullable()
			table.JSON("columns").Nullable()
			table.String("timezone").Length(64).Nullable()
			table.String("definition_hash").Length(64).Nullable()
			table.Timestamps()

			table.Index("organization_id", "dataset_id")
			table.Unique("dataset_id", "name")
		}},
		table{"themes", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.String("name").Length(60)
			table.JSON("body_json")
			table.Timestamps()

			table.Unique("organization_id", "name")
		}},
		table{"attachments", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.String("purpose").Length(16)
			table.String("type").Length(32)
			table.Integer("width")
			table.Integer("height")
			table.String("family").Length(60).Nullable()
			table.Char("digest").Length(64)
			table.Binary("content")
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.Timestamps()

			table.Index("organization_id", "purpose", "digest")
		}},
		table{"dashboards", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.String("name")
			table.String("slug")
			table.Text("description").Nullable()
			table.JSON("layout_json").Default("[]")
			table.String("form").Length(16).Default("")
			table.JSON("filters_json").Default("[]")
			table.ForeignID("published_version_id").Nullable()
			table.Timestamp("published_at").Nullable()
			table.Timestamp("draft_updated_at").Nullable()
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.Integer("refresh_interval_s").Nullable()
			table.Boolean("template").Default(false)
			table.ForeignID("theme_id").Nullable().Constrained().NullOnDelete()
			table.ForeignID("collection_id").Nullable().Constrained().NullOnDelete()
			table.JSON("cache_policy").Nullable()
			table.Timestamp("cache_cleared_at").Nullable()
			table.Timestamp("cache_warmed_at").Nullable()
			table.JSON("timelines_json").Nullable()
			table.Timestamp("verified_at").Nullable()
			table.ForeignID("verified_by").Nullable().References("users").NullOnDelete()
			table.String("verification_note").Length(500).Nullable()
			table.Timestamp("verification_revoked_at").Nullable()
			table.String("verification_revoked_reason").Length(32).Nullable()
			table.Timestamps()
			table.SoftDeletes()
			table.BigInteger("deleted_by").Nullable()

			table.Unique("organization_id", "slug")
			table.Index("organization_id", "name")
			table.Index("organization_id", "deleted_at")
			table.Index("organization_id", "verified_at")
		}},
		table{"widgets", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("dataset_id").Nullable().Constrained().NullOnDelete()
			table.ForeignID("data_source_id").Constrained().CascadeOnDelete()
			table.String("kind").Length(8)
			table.String("name")
			table.String("slug")
			table.Text("description").Nullable()
			table.JSON("spec")
			table.Char("spec_hash").Length(40)
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.ForeignID("owner_id").Nullable().References("users").NullOnDelete()
			table.ForeignID("collection_id").Nullable().Constrained().NullOnDelete()
			// Of a question that is only for one dashboard, and is not in the library.
			table.ForeignID("dashboard_id").Nullable().Constrained().CascadeOnDelete()
			table.Timestamps()
			table.SoftDeletes()
			table.BigInteger("deleted_by").Nullable()

			table.Index("organization_id", "kind")
			table.Index("organization_id", "deleted_at")
			table.Index("dashboard_id")
			table.Unique("organization_id", "slug")
		}},
		table{"dashboard_versions", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("dashboard_id").Constrained().CascadeOnDelete()
			table.Integer("version")
			table.JSON("snapshot")
			table.Char("content_hash").Length(40)
			table.String("source").Length(16).Default("publish")
			table.Text("notes").Nullable()
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.Timestamp("created_at").Nullable()

			table.Unique("dashboard_id", "version")
			table.Index("dashboard_id", "content_hash")
		}},
		// Of models and widgets. The one of now is the last.
		table{"content_versions", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.String("subject_type").Length(16)
			table.BigInteger("subject_id")
			table.Integer("version")
			table.String("name")
			table.Text("description").Nullable()
			table.JSON("body")
			table.Text("changes")
			table.Integer("restored_from").Nullable()
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.Timestamp("created_at").Nullable()

			table.Unique("subject_type", "subject_id", "version")
			table.Index("organization_id", "subject_type")
		}},
		table{"glossary_terms", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.String("name").Length(80)
			table.Text("definition")
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.Timestamps()
			table.SoftDeletes()
			table.BigInteger("deleted_by").Nullable()

			table.Unique("organization_id", "name")
			table.Index("organization_id", "deleted_at")
		}},
		table{"letterheads", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.String("name").Length(80)
			table.JSON("header").Nullable()
			table.JSON("footer").Nullable()
			table.ForeignID("logo_id").Nullable().References("attachments").NullOnDelete()
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.Timestamps()
			table.SoftDeletes()
			table.BigInteger("deleted_by").Nullable()

			table.Unique("organization_id", "name")
			table.Index("organization_id", "deleted_at")
		}},
		table{"timelines", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.String("name")
			table.String("slug")
			table.String("description").Length(500).Nullable()
			table.String("icon").Length(32).Default("flag")
			table.String("color").Length(32).Default("var(--c-1)")
			table.Boolean("archived").Default(false)
			table.Text("embed_origins_json").Nullable()
			table.ForeignID("dataset_id").Nullable().Index().Constrained().CascadeOnDelete()
			table.ForeignID("dashboard_id").Nullable().Index().Constrained().CascadeOnDelete()
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.Timestamps()
			table.SoftDeletes()
			table.BigInteger("deleted_by").Nullable()

			table.Index("organization_id", "archived", "deleted_at")
			table.Index("organization_id", "deleted_at")
			table.Unique("organization_id", "slug")
		}},
		table{"region_maps", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.String("name").Length(80)
			table.LongText("drawing")
			table.Integer("places")
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.Timestamps()
			table.SoftDeletes()
			table.BigInteger("deleted_by").Nullable()

			table.Unique("organization_id", "name")
			table.Index("organization_id", "deleted_at")
		}},
		table{"metric_goals", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("dataset_id").Index().Constrained().CascadeOnDelete()
			table.String("name").Length(120)
			table.String("metric")
			table.String("field")
			table.String("kind").Length(10)
			table.String("by").Nullable()
			table.ForeignID("timeline_id").Nullable().Index().Constrained().NullOnDelete()
			table.ForeignID("marks_as_user_id").Nullable().References("users").NullOnDelete()
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.Timestamps()
			table.SoftDeletes()
			table.BigInteger("deleted_by").Nullable()

			table.Index("organization_id", "deleted_at")
		}},
		table{"metric_details", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Index().Constrained().CascadeOnDelete()
			table.ForeignID("dataset_id").Constrained().CascadeOnDelete()
			table.String("metric").Length(64)
			table.ForeignID("owner_id").Nullable().References("users").NullOnDelete()
			table.String("date_field").Length(64).Nullable()
			table.JSON("dimensions")
			table.Boolean("in_library").Default(false)
			table.Timestamp("verified_at").Nullable()
			table.ForeignID("verified_by").Nullable().References("users").NullOnDelete()
			table.String("verification_note").Length(500).Nullable()
			table.Timestamp("verification_revoked_at").Nullable()
			table.String("verification_revoked_reason").Length(32).Nullable()
			table.Timestamps()

			table.Unique("dataset_id", "metric")
		}},
		table{"goal_targets", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("goal_id").References("metric_goals").CascadeOnDelete()
			table.String("part").Length(191).Default("")
			table.String("unit").Length(5)
			table.String("starts_on").Length(10)
			table.Decimal("value", 20, 6)

			table.Unique("goal_id", "part", "unit", "starts_on")
		}},
		table{"reader_filters", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("user_id").Constrained().CascadeOnDelete()
			table.ForeignID("dashboard_id").Constrained().CascadeOnDelete()
			table.JSON("chosen")
			table.Timestamps()

			table.Unique("dashboard_id", "user_id")
			table.Index("organization_id", "user_id")
		}},
		table{"favorites", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("user_id").Constrained().CascadeOnDelete()
			table.String("subject_type").Length(16)
			table.BigInteger("subject_id")
			table.Timestamp("created_at").Nullable()

			table.Unique("user_id", "subject_type", "subject_id")
			table.Index("organization_id", "user_id", "subject_type")
		}},
		table{"pinned_items", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("collection_id").Nullable().Constrained().CascadeOnDelete()
			table.String("subject_type").Length(16)
			table.BigInteger("subject_id")
			table.Integer("position").Default(0)
			table.ForeignID("pinned_by").Nullable().References("users").NullOnDelete()
			table.Timestamps()

			table.Unique("organization_id", "subject_type", "subject_id")
			table.Index("organization_id", "collection_id", "position")
		}},
		table{"verification_events", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.String("subject_type").Length(16)
			table.BigInteger("subject_id")
			table.String("action").Length(16)
			table.String("reason").Length(32).Nullable()
			table.String("note").Length(500).Nullable()
			table.ForeignID("actor_id").Nullable().References("users").NullOnDelete()
			table.Timestamp("occurred_at")

			table.Index("organization_id", "subject_type", "subject_id", "occurred_at")
		}},
		table{"timeline_events", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("timeline_id").Constrained().CascadeOnDelete()
			table.String("title")
			table.String("description").Length(1000).Nullable()
			table.String("icon").Length(32).Nullable()
			table.String("color").Length(32).Nullable()
			table.Timestamp("occurred_at")
			table.Boolean("all_day").Default(true)
			table.JSON("number").Nullable()
			table.ForeignID("widget_id").Nullable().Index().Constrained().NullOnDelete()
			table.ForeignID("goal_id").Nullable().References("metric_goals").CascadeOnDelete() // its title says how the goal ended
			table.String("period").Length(16).Nullable()
			table.ForeignID("customer_id").Nullable().Index().Constrained().CascadeOnDelete()
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.Timestamps()
			table.SoftDeletes()
			table.BigInteger("deleted_by").Nullable()

			table.Index("organization_id", "occurred_at")
			table.Index("timeline_id", "occurred_at")
			table.Unique("goal_id", "period")
			table.Index("organization_id", "deleted_at")
		}},
		table{"comments", func(table *schema.Blueprint) {
			table.ID()
			table.ULID("ulid").Unique()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("dashboard_id").Constrained().CascadeOnDelete()
			table.ForeignID("parent_id").Nullable().References("comments").CascadeOnDelete()
			table.String("about").Length(64).Default("")
			table.Text("text")
			table.JSON("mentions")
			table.ForeignID("author_id").Nullable().References("users").NullOnDelete()
			table.ForeignID("customer_id").Nullable().Constrained().NullOnDelete()
			table.Timestamp("edited_at").Nullable()
			table.Timestamp("resolved_at").Nullable()
			table.ForeignID("resolved_by").Nullable().References("users").NullOnDelete()
			table.Timestamps()

			table.Index("dashboard_id", "parent_id")
		}},
		table{"comment_follows", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("comment_id").Constrained().CascadeOnDelete()
			table.ForeignID("user_id").Constrained().CascadeOnDelete()
			table.Boolean("following").Nullable()
			table.Timestamp("told_at").Nullable()

			table.Unique("comment_id", "user_id")
		}},
		table{"comment_notices", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("follow_id").References("comment_follows").CascadeOnDelete()
			table.ForeignID("comment_id").Constrained().CascadeOnDelete()

			table.Unique("follow_id", "comment_id")
		}},
		table{"xray_runs", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("dashboard_id").Unique().Constrained().CascadeOnDelete()
			table.ForeignID("dataset_id").Nullable().Constrained().NullOnDelete()
			table.Boolean("dataset_generated").Default(false)
			table.JSON("widget_ulids")
			table.String("source_table").Length(191).Nullable()
			table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
			table.Timestamps()
		}},
		table{"solution_installations", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.String("key").Length(80)
			table.JSON("resources")
			table.Timestamps()

			table.Unique("organization_id", "key")
		}},
		table{"template_copies", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Constrained().CascadeOnDelete()
			table.ForeignID("template_id").References("dashboards").CascadeOnDelete()
			table.ForeignID("customer_id").Constrained().CascadeOnDelete()
			table.ForeignID("copy_id").References("dashboards").CascadeOnDelete()
			table.String("key").Length(80)
			table.JSON("sources")
			table.String("contents").Length(64)
			table.Timestamps()

			table.Unique("template_id", "customer_id")
		}},
		table{"customer_overviews", func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("organization_id").Unique().Constrained().CascadeOnDelete()
			table.JSON("indicators_json")
			table.Timestamps()
		}},
	)
	if err != nil {
		return err
	}

	// Each of the two tables names the other.
	return schema.Alter(ctx, "dashboards", func(table *schema.Blueprint) {
		table.Foreign("published_version_id").References("dashboard_versions").NullOnDelete()
	})
}
