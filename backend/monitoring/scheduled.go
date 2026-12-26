package monitoring

import (
	"cmp"
	"context"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/boards"
	"app/customers"
	"app/deliveries"
	"app/engine/schedule"
	"app/models"
	"app/services"
	"app/tenant"
)

// Planned is something that is done again and again, and when the next time is.
type Planned struct {
	Task     models.Task        `json:"task"`
	ULID     string             `json:"ulid"`
	Subject  *Subject           `json:"subject"`
	Detail   *string            `json:"detail"` // the name of a rollup
	Schedule *schedule.Schedule `json:"schedule"`
	LastAt   *string            `json:"lastAt"`
	NextAt   *string            `json:"nextAt"`
	next     time.Time
}

// Scheduled lists everything with an hour in the current organization. Alerts are looked at
// all the time, and are not here.
func Scheduled(ctx context.Context) ([]Planned, error) {
	all, now := []Planned{}, date.Now(ctx)
	add := func(one Planned, when schedule.Schedule, last *time.Time) {
		next, err := when.Next(now)
		if err != nil {
			return
		}
		one.Schedule, one.LastAt, one.NextAt, one.next = &when, api.Time(last), api.Time(&next), next
		all = append(all, one)
	}

	boardsFound, err := tenant.Query[models.Dashboard](ctx).Get(ctx)
	if err != nil {
		return nil, err
	}
	ofBoard := map[int64]*Subject{}
	for i := range boardsFound {
		board := &boardsFound[i]
		ofBoard[board.ID] = &Subject{Kind: models.DashboardKind, ULID: board.ULID, Name: board.Name}
		if board.PublishedVersionID == nil {
			continue
		}
		policy, err := boards.PolicyFor(ctx, board, nil)
		if err != nil {
			tenant.Unreadable(ctx, "cache policy", board.ID, err)

			continue
		}
		if policy.Mode == "scheduled" && policy.Schedule != nil {
			add(Planned{Task: models.WarmingTask, ULID: board.ULID, Subject: ofBoard[board.ID]}, *policy.Schedule, board.CacheWarmedAt)
		}
	}

	reports, err := tenant.Readable(ctx, tenant.Query[models.DashboardSubscription](ctx).WhereEq("enabled", true).OrderBy("id"))
	if err != nil {
		return nil, err
	}
	for i := range reports {
		if board := ofBoard[reports[i].DashboardID]; board != nil {
			add(Planned{Task: models.ReportsTask, ULID: reports[i].ULID, Subject: board}, deliveries.ScheduleOf(&reports[i]), reports[i].LastSentAt)
		}
	}

	outlets, err := tenant.Readable(ctx, tenant.Query[models.WidgetOutlet](ctx).WhereEq("enabled", true).OrderBy("id"))
	if err != nil {
		return nil, err
	}
	names := Names{}
	for i := range outlets {
		names.Want(models.WidgetKind, outlets[i].WidgetID)
	}
	if err := names.Find(ctx); err != nil {
		return nil, err
	}
	for i := range outlets {
		if card := names.Of(models.WidgetKind, outlets[i].WidgetID); card != nil && !card.Deleted {
			add(Planned{Task: models.OutletsTask, ULID: outlets[i].ULID, Subject: card, Detail: &outlets[i].Name}, deliveries.OutletSchedule(&outlets[i]), outlets[i].LastRunAt)
		}
	}

	if !services.From(ctx).Settings.Copies.Enabled {
		return sorted(all), nil
	}
	datasets, err := tenant.Query[models.Dataset](ctx).Get(ctx)
	if err != nil {
		return nil, err
	}
	awake, err := customers.Awake(ctx, tenant.Query[models.DataSource](ctx)).Pluck[int64](ctx, "id")
	if err != nil {
		return nil, err
	}
	ofDataset := map[int64]*Subject{}
	for i := range datasets {
		dataset := &datasets[i]
		if !slices.Contains(awake, dataset.DataSourceID) {
			continue // of an archived customer
		}
		ofDataset[dataset.ID] = &Subject{Kind: models.DatasetKind, ULID: dataset.ULID, Name: dataset.Name}
		copied, err := dataset.Copy()
		if err != nil {
			tenant.Unreadable(ctx, "materialization", dataset.ID, err)

			continue
		}
		if copied.Mode == "table" && copied.Schedule != nil {
			add(Planned{Task: models.CopiesTask, ULID: dataset.ULID, Subject: ofDataset[dataset.ID]}, *copied.Schedule, copied.LastRunAt)
		}
	}
	rollups, err := tenant.Readable(ctx, tenant.Query[models.DatasetRollup](ctx).OrderBy("id"))
	if err != nil {
		return nil, err
	}
	for i := range rollups {
		if dataset := ofDataset[rollups[i].DatasetID]; dataset != nil {
			add(Planned{Task: models.RollupsTask, ULID: rollups[i].ULID, Subject: dataset, Detail: &rollups[i].Name}, rollups[i].Schedule.V, rollups[i].LastRunAt)
		}
	}

	return sorted(all), nil
}

func sorted(all []Planned) []Planned {
	slices.SortStableFunc(all, func(a, b Planned) int { return cmp.Or(a.next.Compare(b.next), cmp.Compare(a.ULID, b.ULID)) })

	return all
}

// LastCommands is the last time of each command of the scheduler.
func LastCommands(ctx context.Context) (map[string]*models.ScheduledRun, error) {
	latest := db.Table("scheduled_runs").GroupBy("command").SelectRaw("MAX(id)")
	runs, err := model.Query[models.ScheduledRun]().WhereIn("id", latest).Get(ctx)
	if err != nil {
		return nil, err
	}
	last := map[string]*models.ScheduledRun{}
	for i := range runs {
		last[runs[i].Command] = &runs[i]
	}

	return last, nil
}
