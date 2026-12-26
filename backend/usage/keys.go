package usage

import (
	"cmp"
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/models"
	"app/services"
	"app/tenant"
)

// KeyDays is for how long what a key asked for is shown.
const KeyDays = 30

// CommandHeader is where the command line client says which of its commands is asking.
const CommandHeader = "X-MD-Command"

// Commands are the ones of the command line client. Anything else that comes in the header is not
// counted, or anybody could fill the table with names.
var Commands = []string{"api", "dashboards", "export", "import", "login", "plan", "propose", "pull", "report"}

// CountKey adds a request of a key to its day, and what became of it. The scope is empty for
// what no key with limits may ask.
func CountKey(ctx context.Context, user *models.User, scope, command string, status int) {
	in := services.From(ctx)
	if !in.Settings.Usage.Enabled {
		return
	}
	// The organization of a key is the only one it works in, also when it was refused before
	// entering.
	at := services.KeyDay{Organization: user.OnlyIn, Key: user.KeyID, Day: date.Now(ctx).UTC().Format(time.DateOnly), Scope: scope}
	if slices.Contains(Commands, command) {
		at.Command = command
	}
	one := services.KeyCounts{Requests: 1}
	switch {
	case status >= http.StatusInternalServerError:
		one.Failed = 1
	case status >= http.StatusBadRequest:
		one.Refused = 1
	}
	in.KeyRequests.Add(at, one)
}

// WriteKeys adds to the database what each key asked for since the last time. A server that
// dies takes a few seconds of these numbers with it.
func WriteKeys(ctx context.Context) error {
	in := services.From(ctx)
	taken := in.KeyRequests.Take()
	if len(taken) == 0 {
		return nil
	}
	keys := make([]int64, 0, len(taken))
	for at := range taken {
		keys = append(keys, at.Key)
	}
	// One that is gone since would take all the others with it.
	left, err := tenant.Unscoped[models.APIKey]("the counts say the organization of each key").WhereIn("id", keys).Pluck[int64](ctx, "id")
	if err == nil {
		err = addKeys(ctx, taken, left)
	}
	if err != nil {
		for at, counts := range taken {
			in.KeyRequests.Add(at, counts) // the next time
		}
	}

	return err
}

func addKeys(ctx context.Context, taken map[services.KeyDay]services.KeyCounts, left []int64) error {
	rows := make([]db.Values, 0, len(taken))
	for at, counts := range taken {
		if slices.Contains(left, at.Key) {
			rows = append(rows, db.Values{
				"organization_id": at.Organization, "api_key_id": at.Key, "day": at.Day, "scope": at.Scope, "command": at.Command,
				"requests": counts.Requests, "refused": counts.Refused, "failed": counts.Failed,
			})
		}
	}
	if len(rows) == 0 {
		return nil
	}
	// Always in the same order: two servers that write the same lines do not wait for each other.
	slices.SortFunc(rows, func(a, b db.Values) int {
		return cmp.Or(cmp.Compare(a["api_key_id"].(int64), b["api_key_id"].(int64)),
			cmp.Compare(a["day"].(string), b["day"].(string)), cmp.Compare(a["scope"].(string), b["scope"].(string)),
			cmp.Compare(a["command"].(string), b["command"].(string)))
	})
	more := db.Values{}
	for _, column := range []string{"requests", "refused", "failed"} {
		more[column] = db.Raw("api_key_usage."+column+" + ?", db.Excluded(column))
	}
	_, err := db.Table("api_key_usage").UpsertSet(ctx, rows, []string{"api_key_id", "day", "scope", "command"}, more)

	return err
}

// ofKeys also has what this server did not write yet.
func ofKeys(ctx context.Context, days int) *db.Query {
	if err := WriteKeys(ctx); err != nil {
		slog.WarnContext(ctx, "The last requests of the keys were not counted yet.", "error", err)
	}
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
	// Commands are the ones of the command line client, the most used first.
	Commands []KeyCommand `json:"commands"`
}

type KeyDay struct {
	Day string `json:"day"`
	KeyCounts
}

type KeyScope struct {
	Scope string `json:"scope"`
	KeyCounts
}

type KeyCommand struct {
	Command string `json:"command"`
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
		Day, Scope, Command       string
		Requests, Refused, Failed int
	}](ctx)
	if err != nil {
		return nil, err
	}
	found := &KeyUsage{Days: make([]KeyDay, days), Scopes: []KeyScope{}, Commands: []KeyCommand{}}
	first := date.Now(ctx).UTC().AddDate(0, 0, 1-days)
	for i := range found.Days {
		found.Days[i].Day = first.AddDate(0, 0, i).Format(time.DateOnly)
	}
	for _, row := range rows {
		counts := KeyCounts{row.Requests, row.Refused, row.Failed}
		if i := slices.IndexFunc(found.Days, func(d KeyDay) bool { return strings.HasPrefix(row.Day, d.Day) }); i >= 0 {
			found.Days[i].add(counts)
		}
		i := slices.IndexFunc(found.Scopes, func(s KeyScope) bool { return s.Scope == row.Scope })
		if i < 0 {
			i = len(found.Scopes)
			found.Scopes = append(found.Scopes, KeyScope{Scope: row.Scope})
		}
		found.Scopes[i].add(counts)
		if row.Command == "" {
			continue
		}
		i = slices.IndexFunc(found.Commands, func(c KeyCommand) bool { return c.Command == row.Command })
		if i < 0 {
			i = len(found.Commands)
			found.Commands = append(found.Commands, KeyCommand{Command: row.Command})
		}
		found.Commands[i].add(counts)
	}
	slices.SortFunc(found.Commands, func(a, b KeyCommand) int {
		return cmp.Or(cmp.Compare(b.Requests, a.Requests), cmp.Compare(a.Command, b.Command))
	})
	slices.SortFunc(found.Scopes, func(a, b KeyScope) int {
		return cmp.Or(cmp.Compare(b.Requests, a.Requests), cmp.Compare(a.Scope, b.Scope))
	})

	return found, nil
}
