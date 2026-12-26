// Package history forgets the records that grow with each use, not with the content.
package history

import (
	"context"
	"time"

	"go.laravel.com/db"
)

// Record is a table that only grows, of every organization.
type Record struct {
	table, moment string
	daily         bool // moment is a day
}

var (
	Queries   = Record{"query_runs", "created_at", false}
	Usage     = Record{"usage_events", "occurred_at", false}
	Audit     = Record{"audit_events", "created_at", false}
	Written   = Record{"write_changes", "created_at", false}   // in the databases of the customers
	Calls     = Record{"mcp_access_logs", "created_at", false} // of the agents
	SignIns   = Record{"sign_ins", "created_at", false}
	CacheDays = Record{"dashboard_cache_stats", "day", true}
	KeyDays   = Record{"api_key_usage", "day", true}
	Webhooks  = Record{"webhook_deliveries", "created_at", false}
	WhatsApp  = Record{"whatsapp_messages", "created_at", false}
	Tasks     = Record{"background_runs", "created_at", false}
	Commands  = Record{"scheduled_runs", "created_at", false}
)

const batch = 1000

// Prune deletes what is older. Few rows go at a time: somebody is writing in the table.
func (r Record) Prune(ctx context.Context, before time.Time, dry bool) (int, error) {
	limit := any(before)
	if r.daily {
		limit = before.UTC().Format(time.DateOnly)
	}
	old := func() *db.Query { return db.Table(r.table).Where(r.moment, "<", limit) }
	if dry {
		return old().Count(ctx)
	}
	total := 0
	for {
		ids, err := old().OrderBy("id").Limit(batch).Pluck[int64](ctx, "id")
		if err != nil || len(ids) == 0 {
			return total, err
		}
		gone, err := db.Table(r.table).WhereIn("id", ids).Delete(ctx)
		total += int(gone)
		if err != nil {
			return total, err
		}
	}
}
