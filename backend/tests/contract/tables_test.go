package contract

import (
	"slices"
	"strings"
	"testing"

	"app/engine/ordered"
)

// tables has the columns of each table, in their order.
type tables map[string][]string

func tablesOf(all []column) tables {
	of := tables{}
	for _, column := range all {
		of[column.Table] = append(of[column.Table], column.Name)
	}

	return of
}

// gone is what only PHP had: the drivers of its framework, and columns that nobody read.
var gone = map[string][]string{
	"cache": nil, "cache_locks": nil, "jobs": nil, "failed_jobs": nil, "job_batches": nil, "sessions": nil, "password_reset_tokens": nil,

	"users":         {"remember_token"},
	"organizations": {"trial_ends_at"},
	// It was always a person, and what a session may do is one column that says where.
	"personal_access_tokens":      {"tokenable_type", "name", "abilities"},
	"agent_conversations":         {"participant_type"},
	"agent_conversation_messages": {"participant_type", "participant_id", "agent"}, // the conversation knows
}

// news is what PHP did not have. Its tests are in tests/feature.
var news = map[string][]string{
	"sign_ins": nil, "password_links": nil, "api_keys": nil, "second_factors": nil, "recovery_codes": nil, "social_accounts": nil, "passkeys": nil, "push_devices": nil,
	"member_attributes": nil, "data_source_hidden_columns": nil, "data_source_hidden_column_groups": nil, "audit_events": nil,
	"content_versions": nil, "glossary_terms": nil, "themes": nil, "attachments": nil, "letterheads": nil, "region_maps": nil, "closed_reports": nil, "document_templates": nil, "metric_goals": nil, "goal_targets": nil, "metric_details": nil, "ai_member_usage": nil, "oauth_clients": nil, "oauth_grants": nil, "studies": nil, "comments": nil, "comment_follows": nil, "comment_notices": nil, "post_logins": nil, "post_handshakes": nil, "post_profiles": nil, "post_files": nil, "post_snippets": nil, "posts": nil, "post_targets": nil, "post_notes": nil, "ad_accounts": nil, "ad_changes": nil, "post_links": nil,

	"dashboard_subscriptions":     {"filters", "charts", "only_with_rows", "subject", "reply_to"},
	"data_source_row_rules":       {"column_type", "attribute_name", "known_columns"},
	"data_source_row_grants":      {"every_row"},
	"mcp_access_tokens":           {"scopes"},
	"access_groups":               {"blocks_downloads", "assistant_monthly", "agent_tools"},
	"agent_conversations":         {"channel", "told"},
	"agent_conversation_messages": {"rating", "remark", "told"},
	"user_llm_keys":               {"small_model", "place", "chosen_at"},
	"organization_llm_keys":       {"small_model", "place", "chosen_at"},
	"embed_tokens":                {"downloads_enabled", "widget_ulid", "theme_id", "goals_shown", "numbers_shown"},
	"dashboards":                  {"theme_id", "form"},
	"public_links":                {"downloads_enabled", "widget_ulid", "password", "last_day", "visits", "last_visited_at", "goals_shown"},
	"widget_alerts":               {"last_state"},
	"users":                       {"service", "password_changed_at"},
	"organizations":               {"requires_second_factor", "allowed_ips", "open_hours", "refuses_passwords"},
	"datasets":                    {"owner_id", "search_field"},
	"table_metadata":              {"is_internal", "in_library", "kind", "owner_id"},
	"widgets":                     {"owner_id", "dashboard_id"},
	"sql_snippets":                {"params_json"},
	"personal_access_tokens":      {"method", "only_in", "ended_in", "ip_address", "device"},
}

func isNew(c column) bool {
	columns, listed := news[c.Table]

	return listed && (columns == nil || slices.Contains(columns, c.Name))
}

var renamed = map[string]map[string]string{
	"personal_access_tokens": {"tokenable_id": "user_id"},
	"agent_conversations":    {"participant_id": "user_id"},
}

var counters = strings.NewReplacer(
	`"prompt_tokens"`, `"input"`, `"completion_tokens"`, `"output"`, `"cache_write_input_tokens":0,`, "",
	`"cache_read_input_tokens"`, `"cached"`, `"reasoning_tokens"`, `"reasoning"`,
)

// now gives a row that PHP stored the columns of today, or nil when its table is gone.
func (of tables) now(t *testing.T, table string, row any) *ordered.Map {
	t.Helper()
	old := row.(*ordered.Map)
	without, listed := gone[table]
	if listed && without == nil {
		return nil
	}
	for name := range old.All() {
		if name = renamedTo(table, name); !slices.Contains(of[table], name) && !slices.Contains(without, name) {
			t.Fatalf("%s has no column %s, and nothing says why", table, name)
		}
	}
	today := &ordered.Map{}
	for _, name := range of[table] {
		for before, value := range old.All() {
			if renamedTo(table, before) != name {
				continue
			}
			if text, ok := value.(string); ok && table == "agent_conversation_messages" && name == "usage" {
				value = counters.Replace(text)
			}
			today.Set(name, value)
		}
	}

	return today
}

func renamedTo(table, column string) string {
	if name, ok := renamed[table][column]; ok {
		return name
	}

	return column
}
