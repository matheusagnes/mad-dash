package aikeys

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"

	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/api"
	"app/engine/failure"
	"app/engine/llm"
	"app/models"
	"app/services"
	"app/tenant"
)

// Surface is where a question comes from.
type Surface string

const (
	Studio  Surface = "studio_assistant"
	Embeds  Surface = "embed_assistant"
	Links   Surface = "link_assistant"
	Digests Surface = "digest"
	// OwnAccounts is the studio too, for who pays with an account of theirs. It is counted, and
	// has no limit: those protect the account of the organization.
	OwnAccounts Surface = "studio_own_account"
)

var Surfaces = []Surface{Studio, OwnAccounts, Embeds, Links, Digests}

// Month is the one that questions are counted in, in UTC.
func Month(ctx context.Context) string { return date.Now(ctx).UTC().Format("2006-01") }

// Spent is what was used in a month.
type Spent struct {
	Questions int64 `json:"questions"`
	Input     int64 `json:"inputTokens" db:"input_tokens"`
	Output    int64 `json:"outputTokens" db:"output_tokens"`
}

// Used is what the organization spent in a month, by where it came from.
func Used(ctx context.Context, month string) (map[Surface]Spent, error) {
	rows, err := db.Table("ai_usage_counters").WhereEq("organization_id", tenant.Organization(ctx).ID).WhereEq("period", month).
		Select("surface", "questions", "input_tokens", "output_tokens").Get[struct {
		Surface string
		Spent
	}](ctx)
	used := map[Surface]Spent{}
	for _, row := range rows {
		used[Surface(row.Surface)] = row.Spent
	}

	return used, err
}

// Limit is one that holds for a question, and how much of it was used.
type Limit struct {
	Whose Whose `json:"whose"`
	Quota
}

type Whose string

const (
	OfPerson       Whose = "person"
	OfOrigin       Whose = "origin"       // everybody who asks from the same place
	OfInstallation Whose = "installation" // MD_AI_EMBED_MONTHLY
)

// Exhausted is the error of a question that a limit does not let through.
type Exhausted struct {
	Limit
	Period string
}

func (e *Exhausted) Error() string {
	return fmt.Sprintf("the %d questions of %s are used (%s)", e.Quota.Limit, e.Period, e.Whose)
}

// limits are the ones that hold now for whoever asks from a surface.
func limits(ctx context.Context, surface Surface, month string) ([]Limit, error) {
	used, err := Used(ctx, month)
	if err != nil {
		return nil, err
	}
	chosen := tenant.Organization(ctx).Assistant().Limits
	var hold []Limit
	origin := map[Surface]*int64{Studio: chosen.Studio, Embeds: chosen.Embed, Links: chosen.Link, Digests: chosen.Digest}[surface]
	if origin != nil {
		hold = append(hold, Limit{OfOrigin, quota(used[surface].Questions, *origin)})
	}
	if most := services.From(ctx).Settings.AI.Visitors.Monthly; most > 0 && (surface == Embeds || surface == Links) {
		hold = append(hold, Limit{OfInstallation, quota(used[Embeds].Questions+used[Links].Questions, most)})
	}
	if surface != Studio {
		return hold, nil
	}
	person, err := personLimit(ctx, chosen.Person)
	if err != nil || person == nil {
		return hold, err
	}
	mine, err := tenant.Query[models.AssistantUsage](ctx).WhereEq("user_id", tenant.UserID(ctx)).WhereEq("period", month).Get(ctx)
	if err != nil {
		return nil, err
	}
	var asked int64
	for i := range mine {
		asked += mine[i].SharedQuestions
	}

	return append(hold, Limit{OfPerson, quota(asked, *person)}), nil
}

// personLimit is the largest of the groups of the member that have one, or else the one of
// everybody.
func personLimit(ctx context.Context, usual *int64) (*int64, error) {
	groups, err := tenant.Query[models.AccessGroup](ctx).WhereNotNull("assistant_monthly").
		WhereIn("id", db.Table("access_group_members").WhereEq("organization_id", tenant.Organization(ctx).ID).
			WhereEq("user_id", tenant.UserID(ctx)).Select("access_group_id")).Get(ctx)
	if err != nil || len(groups) == 0 {
		return usual, err
	}
	largest := slices.MaxFunc(groups, func(a, b models.AccessGroup) int { return cmp.Compare(*a.AssistantMonthly, *b.AssistantMonthly) })

	return largest.AssistantMonthly, nil
}

// Tightest is the limit that whoever asks reaches first, or nil when there is none.
func Tightest(ctx context.Context, surface Surface) (*Limit, error) {
	hold, err := limits(ctx, surface, Month(ctx))
	if err != nil || len(hold) == 0 {
		return nil, err
	}

	return new(slices.MinFunc(hold, func(a, b Limit) int { return cmp.Compare(a.Remaining, b.Remaining) })), nil
}

// Reservation is a question that was counted before it was asked, so that many at the same
// time do not go over a limit.
type Reservation struct {
	surface Surface
	month   string
	counted bool
}

// Reserve fails with Exhausted when a limit has no question left.
func Reserve(ctx context.Context, surface Surface) (*Reservation, error) {
	reserved := &Reservation{surface, Month(ctx), true}
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		hold, err := limits(ctx, surface, reserved.month)
		if err != nil {
			return err
		}
		for _, limit := range hold {
			if limit.Remaining == 0 {
				return &Exhausted{limit, reserved.month}
			}
		}

		return reserved.add(ctx, Spent{Questions: 1})
	})
	if err != nil {
		return nil, err
	}

	return reserved, nil
}

// Refused tells a member which of the limits ended, and is any other error as it was.
func Refused(err error) error {
	over, ok := errors.AsType[*Exhausted](err)
	if !ok {
		return err
	}

	return api.Fail(http.StatusTooManyRequests, api.AILimitReached, "The questions of this month are used up.",
		failure.Details("limit", over.Quota.Limit, "period", over.Period, "whose", over.Whose))
}

// Continue is for what goes on with a question that was already counted.
func Continue(ctx context.Context, surface Surface) *Reservation {
	return &Reservation{surface: surface, month: Month(ctx)}
}

// Settle writes down what the answer cost. One that did not come is not counted, but what
// was spent on it is.
func (r *Reservation) Settle(ctx context.Context, usage llm.Usage, answered bool) error {
	spent := Spent{Input: max(0, usage.Input), Output: max(0, usage.Output)}
	if !answered && r.counted {
		spent.Questions = -1
	}

	return r.add(ctx, spent)
}

func (r *Reservation) add(ctx context.Context, spent Spent) error {
	home, now := tenant.Organization(ctx).ID, date.Now(ctx)
	more := db.Values{
		"questions": db.Raw("questions + ?", spent.Questions), "input_tokens": db.Raw("input_tokens + ?", spent.Input),
		"output_tokens": db.Raw("output_tokens + ?", spent.Output), "updated_at": now,
	}
	count := func(table, column string, value any, more db.Values) error {
		_, err := db.Table(table).InsertOrIgnore(ctx, db.Values{
			"organization_id": home, "period": r.month, column: value,
			"questions": 0, "input_tokens": 0, "output_tokens": 0, "created_at": now, "updated_at": now,
		})
		if err != nil {
			return err
		}
		_, err = db.Table(table).WhereEq("organization_id", home).WhereEq("period", r.month).WhereEq(column, value).Update(ctx, more)

		return err
	}
	if err := count("ai_usage_counters", "surface", string(r.surface), more); err != nil {
		return err
	}
	switch r.surface {
	case Studio:
		more = maps.Clone(more)
		more["shared_questions"] = db.Raw("shared_questions + ?", spent.Questions)
	case OwnAccounts:
	default:
		return nil
	}

	return count("ai_member_usage", "user_id", tenant.UserID(ctx), more)
}

// Quota is what the month has left, as the API tells it.
type Quota struct {
	Used  int64 `json:"used"`
	Limit int64 `json:"limit"`
	// Remaining is -1 when there is no limit.
	Remaining int64 `json:"remaining"`
}

func quota(used, limit int64) Quota { return Quota{used, limit, max(0, limit-used)} }

// QuotaOf is what is left of a limit of the settings, where zero is none.
func QuotaOf(used, limit int64) Quota {
	if limit <= 0 {
		return Quota{used, limit, -1}
	}

	return quota(used, limit)
}
