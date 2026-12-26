package contract

import (
	"slices"
	"strings"
	"testing"

	"app/engine/phpjson"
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

	"users":                       {"remember_token"},
	"organizations":               {"trial_ends_at"},
	"personal_access_tokens":      {"tokenable_type"}, // it was always a person
	"agent_conversations":         {"participant_type"},
	"agent_conversation_messages": {"participant_type", "participant_id", "agent"}, // the conversation knows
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
func (of tables) now(t *testing.T, table string, row any) *phpjson.Map {
	t.Helper()
	old := row.(*phpjson.Map)
	without, listed := gone[table]
	if listed && without == nil {
		return nil
	}
	for name := range old.All() {
		if name = renamedTo(table, name); !slices.Contains(of[table], name) && !slices.Contains(without, name) {
			t.Fatalf("%s has no column %s, and nothing says why", table, name)
		}
	}
	today := &phpjson.Map{}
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
