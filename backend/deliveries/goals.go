package deliveries

import (
	"context"
	"errors"
	"strconv"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/queue"

	"app/background"
	"app/boards"
	"app/customers"
	"app/engine/block"
	"app/engine/target"
	"app/models"
	"app/notify"
	"app/rowaccess"
	"app/tenant"
	"app/timelines"
)

const (
	// marksAt is the hour in which the goals of the day before are looked at, on the clock of the
	// organization: rows often come in at night.
	marksAt = 8
	// marksFor is for how many days one that could not be read is tried again.
	marksFor = 7
)

// markedUnits are the periods whose end is an event. One of each day would be a lot of them.
var markedUnits = []string{"month", "year"}

// QueueGoals puts in the queue the goals that say how each period ended in a timeline.
func QueueGoals(ctx context.Context) (int, error) {
	goals, err := tenant.Readable(ctx, tenant.Unscoped[models.Goal]("the schedule works for every organization").
		WhereNotNull("timeline_id").OrderBy("id"))
	if err != nil {
		return 0, err
	}
	var failures []error
	for _, goal := range goals {
		_, err := queue.Dispatch(ctx, MarkGoal{goal.ID})
		failures = append(failures, err)
	}

	return len(goals), errors.Join(failures...)
}

// MarkGoal writes how the last month and the last year of a goal ended, once each.
type MarkGoal struct{ GoalID int64 }

func (MarkGoal) JobName() string           { return "goals.mark" }
func (MarkGoal) JobOptions() queue.Options { return options() }
func (j MarkGoal) UniqueID() string        { return strconv.FormatInt(j.GoalID, 10) }

func (j MarkGoal) Handle(ctx context.Context) error {
	ctx, err := inside[models.Goal](ctx, j.GoalID)
	if err != nil || ctx == nil {
		return err
	}
	goal, err := tenant.Query[models.Goal](ctx).WhereEq("id", j.GoalID).WhereNotNull("timeline_id").First(ctx)
	if err != nil {
		return ignoreMissing(err)
	}
	now, err := clock(ctx)
	if err != nil || now.Hour() != marksAt {
		return err
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	for _, unit := range markedUnits {
		span := target.Of(unit, target.Of(unit, today).From.AddDate(0, 0, -1))
		if today.After(span.To.AddDate(0, 0, marksFor)) {
			continue
		}
		began := date.Now(ctx)
		written, err := mark(ctx, &goal, unit, span)
		run := background.Run{Task: models.GoalsTask, Kind: models.DatasetKind, SubjectID: goal.DatasetID, Began: began}
		switch {
		case err != nil:
			run.Status, run.Reason = background.Failed, explain(err)
		case written:
			run.Status = background.Done
		default:
			continue
		}
		background.Note(ctx, run)
	}

	return nil
}

// mark writes the event of a period, and tells whether it did. One that somebody deleted is not
// written again.
func mark(ctx context.Context, goal *models.Goal, unit string, span target.Span) (bool, error) {
	period := unit + " " + span.From.Format(time.DateOnly)
	there, err := tenant.WithTrash[models.TimelineEvent](ctx).WhereEq("goal_id", goal.ID).WhereEq("period", period).Exists(ctx)
	if err != nil || there {
		return false, err
	}
	owner, err := become(ctx, goal.MarksAsUserID, true, false)
	if err != nil {
		return false, err
	}
	as := owner.as(ctx)
	dataset, err := tenant.Query[models.Dataset](ctx).WhereEq("id", goal.DatasetID).First(ctx)
	if db.IsNotFound(err) {
		return false, nil // in the trash, and the goal is out of sight with it
	}
	if err != nil {
		return false, err
	}
	goal.Dataset = &dataset
	t, err := timelines.Query(as, owner.may).WhereEq("id", *goal.TimelineID).With("dashboard").With("dataset").First(as)
	if db.IsNotFound(err) {
		return false, errDenied
	}
	if err != nil {
		return false, err
	}
	if err := timelines.MustEdit(owner.may, &t); err != nil {
		return false, err
	}
	if !owner.may.EditContent(boards.PlaceOf(&dataset)) {
		return false, errDenied
	}
	source, err := tenant.Query[models.DataSource](ctx).WhereEq("id", dataset.DataSourceID).First(ctx)
	if err != nil {
		return false, err
	}
	if err := rowaccess.MustReadAll(as, &source); err != nil {
		return false, err
	}
	card, err := boards.GoalCard(as, goal, &source)
	if err != nil {
		return false, err
	}
	wanted, isWanted, err := boards.Wanted(as, goal, card, unit, span.From)
	if err != nil || !isWanted {
		return false, err
	}
	whose, err := customers.Whose(ctx, dataset.CollectionID, customers.Parts{Models: []string{dataset.ULID}})
	if err != nil {
		return false, err
	}
	customer, err := timelines.Whose(ctx, &t, whose)
	if err != nil {
		return false, err
	}
	drawing, err := boards.Ended(as, goal, card, wanted, span)
	if err != nil {
		return false, err
	}
	gauge, _ := drawing.Block.(*block.Gauge)
	if gauge == nil || gauge.Pace == nil {
		return false, nil // nobody knows the number, and an event would say that it is zero
	}

	return true, write(ctx, &models.TimelineEvent{
		TimelineID: t.ID, Title: ending(ctx, goal.Name, unit, span, gauge.Pace.State), Icon: new(iconOf(gauge.Pace.State)),
		OccurredAt: span.To, AllDay: true, GoalID: &goal.ID, Period: &period, CustomerID: customer, CreatedBy: goal.MarksAsUserID,
		Number: &db.JSON[models.EventNumber]{V: models.EventNumber{
			Label: goal.Name, Value: gauge.Value, Format: gauge.Format, Target: &wanted, State: string(gauge.Pace.State),
		}},
	})
}

func write(ctx context.Context, event *models.TimelineEvent) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Create(ctx, event); err != nil {
			return err
		}

		return timelines.Changed(ctx)
	})
}

// ending is in the language of the organization, as everything that nobody wrote.
func ending(ctx context.Context, name, unit string, span target.Span, state target.State) string {
	period := span.From.Format("2006")
	if unit == "month" {
		period = readerOf(ctx).Date(span.From.Format("2006-01"))
	}

	return notify.GoalEnded(ctx, name, period, !state.IsBad())
}

func iconOf(state target.State) string {
	if state.IsBad() {
		return "alert"
	}

	return "star"
}
