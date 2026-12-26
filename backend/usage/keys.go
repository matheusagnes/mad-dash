package usage

import (
	"cmp"
	"context"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/models"
	"app/services"
	"app/tenant"
)

// KeyDays is for how long what a key asked for is shown.
const KeyDays = 30

// CountKey adds a request of a key to its day, and what became of it. The scope is empty for
// what no key with limits may ask.
func CountKey(ctx context.Context, user *models.User, scope string, status int) {
	if !services.From(ctx).Settings.Usage.Enabled {
		return
	}
	// The organization of a key is the only one it works in, also when it was refused before
	// entering.
	row := db.Values{
		"organization_id": user.OnlyIn, "api_key_id": user.KeyID, "day": date.Now(ctx).UTC().Format(time.DateOnly),
		"scope": scope, "requests": 1, "refused": 0, "failed": 0,
	}
	switch {
	case status >= http.StatusInternalServerError:
		row["failed"] = 1
	case status >= http.StatusBadRequest:
		row["refused"] = 1
	}
	more := db.Values{}
	for _, column := range []string{"requests", "refused", "failed"} {
		more[column] = db.Raw("api_key_usage."+column+" + ?", db.Excluded(column))
	}
	_, err := db.Table("api_key_usage").UpsertSet(context.WithoutCancel(ctx), []db.Values{row}, []string{"api_key_id", "day", "scope"}, more)
	if err != nil {
		slog.WarnContext(ctx, "A request of a key was not counted.", "error", err)
	}
}

func ofKeys(ctx context.Context, days int) *db.Query {
	first := date.Now(ctx).UTC().AddDate(0, 0, 1-days).Format(time.DateOnly)

	return db.Table("api_key_usage").WhereEq("organization_id", tenant.Organization(ctx).ID).Where("day", ">=", first)
}

// RequestsOf is how many each key made in the last days.
func RequestsOf(ctx context.Context, keys []int64, days int) (map[int64]int, error) {
	counts, err := ofKeys(ctx, days).WhereIn("api_key_id", keys).GroupBy("api_key_id").
		SelectRaw("api_key_id AS id, SUM(requests) AS total").Get[struct {
		ID    int64
		Total int
	}](ctx)
	found := map[int64]int{}
	for _, c := range counts {
		found[c.ID] = c.Total
	}

	return found, err
}

// KeyUsage has every day, also the ones without a request.
type KeyUsage struct {
	Days   []KeyDay   `json:"days"`
	Scopes []KeyScope `json:"scopes"` // the most used first
}

type KeyDay struct {
	Day string `json:"day"`
	KeyCounts
}

type KeyScope struct {
	Scope string `json:"scope"`
	KeyCounts
}

type KeyCounts struct {
	Requests int `json:"requests"`
	Refused  int `json:"refused"` // for something wrong in the request, or not allowed
	Failed   int `json:"failed"`  // here
}

func (c *KeyCounts) add(more KeyCounts) {
	c.Requests += more.Requests
	c.Refused += more.Refused
	c.Failed += more.Failed
}

// OfKey is what a key asked for in the last days.
func OfKey(ctx context.Context, key int64, days int) (*KeyUsage, error) {
	rows, err := ofKeys(ctx, days).WhereEq("api_key_id", key).Get[struct {
		Day                       time.Time
		Scope                     string
		Requests, Refused, Failed int
	}](ctx)
	if err != nil {
		return nil, err
	}
	found := &KeyUsage{Days: make([]KeyDay, days), Scopes: []KeyScope{}}
	first := date.Now(ctx).UTC().AddDate(0, 0, 1-days)
	for i := range found.Days {
		found.Days[i].Day = first.AddDate(0, 0, i).Format(time.DateOnly)
	}
	for _, row := range rows {
		counts := KeyCounts{row.Requests, row.Refused, row.Failed}
		if i := slices.IndexFunc(found.Days, func(d KeyDay) bool { return d.Day == row.Day.Format(time.DateOnly) }); i >= 0 {
			found.Days[i].add(counts)
		}
		i := slices.IndexFunc(found.Scopes, func(s KeyScope) bool { return s.Scope == row.Scope })
		if i < 0 {
			i = len(found.Scopes)
			found.Scopes = append(found.Scopes, KeyScope{Scope: row.Scope})
		}
		found.Scopes[i].add(counts)
	}
	slices.SortFunc(found.Scopes, func(a, b KeyScope) int {
		return cmp.Or(cmp.Compare(b.Requests, a.Requests), cmp.Compare(a.Scope, b.Scope))
	})

	return found, nil
}
