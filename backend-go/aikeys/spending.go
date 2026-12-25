package aikeys

import (
	"context"

	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/engine/llm"
	"app/tenant"
)

// Surface is what the key of an organization is spent on.
type Surface string

const (
	Visitors Surface = "embed_assistant"
	Digests  Surface = "digest"
)

// Month is the one that questions are counted in, in UTC.
func Month(ctx context.Context) string { return date.Now(ctx).UTC().Format("2006-01") }

func spent(ctx context.Context, surface Surface, month string) *db.Query {
	return db.Table("ai_usage_counters").
		WhereEq("organization_id", tenant.Organization(ctx).ID).WhereEq("period", month).WhereEq("surface", string(surface))
}

// Used is how many questions the organization made this month.
func Used(ctx context.Context, surface Surface) (int64, error) {
	rows, err := spent(ctx, surface, Month(ctx)).Select("questions").Get[struct{ Questions int64 }](ctx)
	if err != nil || len(rows) == 0 {
		return 0, err
	}

	return rows[0].Questions, nil
}

// Reservation is a question that was counted before it was asked, so that many at the same
// time do not go over the limit of the month.
type Reservation struct {
	surface Surface
	month   string
}

// Reserve is not ok when the month has no question left. A limit of zero is none.
func Reserve(ctx context.Context, surface Surface, limit int64) (reserved *Reservation, ok bool, err error) {
	now, month := date.Now(ctx), Month(ctx)
	_, err = db.Table("ai_usage_counters").InsertOrIgnore(ctx, db.Values{
		"organization_id": tenant.Organization(ctx).ID, "period": month, "surface": string(surface),
		"questions": 0, "input_tokens": 0, "output_tokens": 0, "created_at": now, "updated_at": now,
	})
	if err != nil {
		return nil, false, err
	}
	query := spent(ctx, surface, month)
	if limit > 0 {
		query = query.WhereLt("questions", limit)
	}
	changed, err := query.Update(ctx, db.Values{"questions": db.Raw("questions + 1"), "updated_at": now})
	if err != nil || changed == 0 {
		return nil, false, err
	}

	return &Reservation{surface, month}, true, nil
}

// Settle writes down what the answer cost. One that did not come is not counted, but what
// was spent on it is.
func (r *Reservation) Settle(ctx context.Context, usage llm.Usage, answered bool) error {
	values := db.Values{
		"input_tokens":  db.Raw("input_tokens + ?", max(0, usage.Input)),
		"output_tokens": db.Raw("output_tokens + ?", max(0, usage.Output)),
		"updated_at":    date.Now(ctx),
	}
	if !answered {
		values["questions"] = db.Raw("questions - 1")
	}
	_, err := spent(ctx, r.surface, r.month).Update(ctx, values)

	return err
}

// Quota is what the month has left, as the API tells it.
type Quota struct {
	Used  int64 `json:"used"`
	Limit int64 `json:"limit"`
	// Remaining is -1 when there is no limit.
	Remaining int64 `json:"remaining"`
}

func QuotaOf(used, limit int64) Quota {
	if limit <= 0 {
		return Quota{used, limit, -1}
	}

	return Quota{used, limit, max(0, limit-used)}
}
