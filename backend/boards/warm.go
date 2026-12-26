package boards

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"

	"app/api"
	"app/background"
	"app/engine/dashboard"
	"app/engine/failure"
	"app/models"
	"app/rowaccess"
	"app/services"
	"app/tenant"
)

// Warmed tells how asking for the numbers of a dashboard went.
type Warmed struct {
	Widgets    int   `json:"widgets"`
	Warmed     int   `json:"warmed"`
	Failed     int   `json:"failed"`
	Skipped    int   `json:"skipped"` // there was no time for them, or each person sees other rows
	DurationMS int64 `json:"durationMs"`
}

// Warm asks for the numbers of the published dashboard, so that they are kept when people
// come. It asks as a reader does. One widget that fails does not stop the others.
func Warm(ctx context.Context, board *models.Dashboard) (*Warmed, error) {
	began := date.Now(ctx)
	settings := services.From(ctx).Settings.Warm
	ctx = tenant.WithMembership(ctx, &models.Membership{Organization: tenant.Organization(ctx), Role: models.Viewer})
	limited, cancel := context.WithTimeout(ctx, settings.Budget)
	defer cancel()

	warmed := &Warmed{}
	if board.PublishedVersionID != nil {
		document, err := opened(ctx, board, false)
		if err != nil {
			return nil, err
		}
		widgets := document.Layout.Widgets()
		warmed.Widgets = len(widgets)
		for i, ulid := range widgets {
			if i >= settings.Widgets || limited.Err() != nil {
				warmed.Skipped = len(widgets) - i + warmed.Skipped

				break
			}
			drawn, err := document.warm(limited, ulid)
			switch {
			case err != nil && limited.Err() != nil, err == nil && !drawn:
				warmed.Skipped++
			case err != nil:
				warmed.Failed++
				told(ctx, ulid, err)
			default:
				warmed.Warmed++
			}
		}
		if err := ctx.Err(); err != nil {
			return nil, err // whoever asked left
		}
	}
	now := date.Now(ctx)
	warmed.DurationMS = now.Sub(began).Milliseconds()

	return warmed, model.Update(ctx, board, db.Values{"cache_warmed_at": now, "updated_at": tenant.SameMoment})
}

// warm gives false for a widget whose rows are not the same for everybody.
func (d *Document) warm(ctx context.Context, ulid string) (bool, error) {
	card, err := d.Card(ctx, ulid)
	if err != nil {
		return false, err
	}
	if card.Source != nil && card.Source.PerCustomer {
		return false, nil
	}
	if restricted, err := rowaccess.Restricted(ctx, card.Source); err != nil || restricted {
		return false, ignoreRefused(err)
	}
	_, err = card.Draw(ctx, &Request{
		Board: d.Board, Dashboard: d.Dashboard, Access: dashboard.Access{Studio: true}, Origin: "warm", Fresh: true, Table: FirstPage(),
	})

	return err == nil, err
}

func ignoreRefused(err error) error {
	if known, ok := errors.AsType[*api.Error](err); ok && known.Code == api.AuthForbidden {
		return nil
	}

	return err
}

// told leaves the reason in the log. The words of a database can hold what is in it, so
// only our own are there.
func told(ctx context.Context, ulid string, err error) {
	reason := fmt.Sprintf("%T", err)
	if known, ok := errors.AsType[*api.Error](err); ok {
		reason = known.Code
	}
	if refused, ok := errors.AsType[*failure.Error](err); ok {
		reason = refused.Code
	}
	slog.WarnContext(ctx, "A widget was not warmed.", "widget", ulid, "reason", reason)
}

// WarmDashboard is Warm in the queue.
type WarmDashboard struct{ DashboardID int64 }

func (WarmDashboard) JobName() string { return "dashboards.warm" }
func (WarmDashboard) JobOptions() queue.Options {
	return queue.Options{Timeout: 10 * time.Minute, UniqueFor: time.Hour}
}
func (j WarmDashboard) UniqueID() string { return strconv.FormatInt(j.DashboardID, 10) }

func (j WarmDashboard) Handle(ctx context.Context) error {
	board, err := tenant.Unscoped[models.Dashboard]("a job only knows the id, and works in the organization of the row").
		WhereEq("id", j.DashboardID).First(ctx)
	if err != nil {
		return ignoreMissing(err)
	}
	organization, err := model.Query[models.Organization]().WhereEq("id", board.OrganizationID).WhereNull("deleted_at").First(ctx)
	if err != nil {
		return ignoreMissing(err)
	}
	ctx = tenant.WithOrganization(ctx, &organization)
	run := background.Run{Task: models.WarmingTask, Kind: models.DashboardKind, SubjectID: board.ID, Began: date.Now(ctx), Status: background.Done}
	warmed, err := Warm(ctx, &board)
	if err != nil {
		run.Status, run.Reason = background.Failed, background.Reason(err)
	} else if warmed.Failed > 0 {
		run.Status, run.Reason = background.Failed, "partial"
	}
	background.Note(ctx, run)

	return err
}

func ignoreMissing(err error) error {
	if db.IsNotFound(err) {
		return nil
	}

	return err
}

// DueToWarm are the published dashboards whose policy has an hour that came, beginning
// with the ones that wait for longer. With a ULID it is that one, whatever its policy.
func DueToWarm(ctx context.Context, only string) ([]models.Dashboard, error) {
	organizations, err := model.Query[models.Organization]().WhereNull("deleted_at").Get(ctx)
	if err != nil {
		return nil, err
	}
	var due []models.Dashboard
	since := func(board *models.Dashboard) time.Time { return *cmp.Or(board.CacheWarmedAt, &board.CreatedAt) }
	for i := range organizations {
		ctx := tenant.WithOrganization(ctx, &organizations[i])
		query := tenant.Query[models.Dashboard](ctx).WhereNotNull("published_version_id")
		if only != "" {
			query = query.WhereEq("ulid", only)
		}
		found, err := query.OrderBy("id").Get(ctx)
		if err != nil {
			return nil, err
		}
		for _, board := range found {
			policy, err := PolicyFor(ctx, &board, nil)
			if err != nil {
				tenant.Unreadable(ctx, "cache policy", board.ID, err)

				continue
			}
			if only == "" {
				if policy.Mode != "scheduled" || policy.Schedule == nil {
					continue
				}
				if passed, err := policy.Schedule.Due(since(&board), date.Now(ctx)); err != nil || !passed {
					continue
				}
			}
			due = append(due, board)
		}
	}
	slices.SortStableFunc(due, func(a, b models.Dashboard) int { return since(&a).Compare(since(&b)) })

	return due[:min(len(due), max(1, services.From(ctx).Settings.Warm.Dashboards))], nil
}

// QueueWarming puts in the queue the dashboards that are due.
func QueueWarming(ctx context.Context, only string) (int, error) {
	due, err := DueToWarm(ctx, only)
	if err != nil {
		return 0, err
	}
	var failures []error
	for _, board := range due {
		_, err := queue.Dispatch(ctx, WarmDashboard{board.ID})
		failures = append(failures, err)
	}

	return len(due), errors.Join(failures...)
}
