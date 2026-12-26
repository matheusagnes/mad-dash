// Package monitoring tells what needs attention from what is already written: it asks
// nothing of the databases of the customers, and sends nothing.
package monitoring

import (
	"slices"
	"time"

	"app/api"
	"app/deliveries"
	"app/models"
)

type State string

const (
	Attention  State = "attention"
	Unverified State = "unverified" // nobody knows
	Running    State = "running"
	Fine       State = "recorded_ok"
)

var States = []State{Attention, Unverified, Running, Fine}

// Signal is how something was when it was last looked at. The studio has a text for each
// Code.
type Signal struct {
	State     State   `json:"state"`
	Code      string  `json:"code"`
	CheckedAt *string `json:"checkedAt"`
}

const (
	checked = 24 * time.Hour   // for how long the last test of a connection says something
	running = 15 * time.Minute // for how long a delivery may take
	grace   = 30 * time.Minute // the schedule may be this late
)

func ofConnection(source *models.DataSource, now time.Time) Signal {
	at := api.Time(source.LastCheckedAt)
	switch source.Status {
	case "offline", "error":
		return Signal{Attention, "connection_failed", at}
	case "online", "ok":
		if source.LastCheckedAt != nil && !source.LastCheckedAt.After(now) && now.Sub(*source.LastCheckedAt) <= checked {
			return Signal{Fine, "connection_ok", at}
		}
	}

	return Signal{Unverified, "connection_unverified", at}
}

// ofCopy is nil for a model that keeps no copy.
func ofCopy(dataset *models.Dataset, now time.Time, age time.Duration) *Signal {
	copied, err := dataset.Copy()
	if err != nil {
		return &Signal{Unverified, "local_unverified", nil}
	}
	at := api.Time(copied.LastRunAt)
	switch {
	case copied.Mode != "table":
		return nil
	case copied.Status == "error":
		return &Signal{Attention, "local_failed", at}
	case copied.Status != "ok" || copied.LastRunAt == nil || copied.LastRunAt.After(now):
		return &Signal{Unverified, "local_unverified", at}
	case !copied.Fresh(now, age):
		return &Signal{Attention, "local_stale", at}
	}

	return &Signal{Fine, "local_ok", at}
}

// ofLake takes how the copy of a table is from the lake, which says the same in its own screen.
func ofLake(table *models.LakeTable, last *models.LakeRun, now time.Time) Signal {
	state := table.State(last, now)
	signal := Signal{Attention, "lake_" + string(state), api.Time(table.PublishedAt)}
	if state == models.LakeBroken && last.Error != nil && *last.Error == api.LakeKeyUnknown {
		signal.Code = "lake_key_unknown"
	}
	gone := func(change models.LakeChange) bool { return change.Kind == models.LakeColumnGone }
	switch state {
	case models.LakeOK:
		if signal.State = Fine; slices.ContainsFunc(table.Changed(), gone) {
			signal.State, signal.Code = Attention, "lake_changed"
		}
	case models.LakeRunning:
		signal.State = Running
	case models.LakeEmpty:
		signal.State = Unverified
	}

	return signal
}

// ofTransform tells how a table that is made of a query is.
func ofTransform(made *models.Transform, last *models.TransformRun) Signal {
	at := api.Time(made.PublishedAt)
	switch {
	case last != nil && last.Status == models.TransformFailed:
		return Signal{Attention, "transform_failed", at}
	case last != nil && last.OpenTransformID != nil:
		return Signal{Running, "transform_running", at}
	case made.PublishedAt == nil:
		return Signal{Unverified, "transform_empty", at}
	}

	return Signal{Fine, "transform_ok", at}
}

func ofTest(test *models.DataTest) Signal {
	at := api.Time(test.CheckedAt)
	switch {
	case test.Status == nil:
		return Signal{Unverified, "test_unverified", at}
	case *test.Status == models.TestPassed:
		return Signal{Fine, "test_ok", at}
	case *test.Status == models.TestBroken:
		return Signal{Attention, "test_broken", at}
	}

	return Signal{Attention, "test_failed", at}
}

func lastOf(made *models.Transform, runs []models.TransformRun) *models.TransformRun {
	for i := range runs {
		if made.LastRunID != nil && runs[i].ID == *made.LastRunID {
			return &runs[i]
		}
	}

	return nil
}

func ofDelivery(outcome *models.DeliveryOutcome, now time.Time) Signal {
	if outcome == nil {
		return Signal{Unverified, "delivery_unverified", nil}
	}
	when := moment(outcome.FinishedAt)
	if outcome.FinishedAt == nil {
		when = moment(&outcome.StartedAt)
	}
	at := api.Time(when)
	switch outcome.Status {
	case "failed", "partial", "skipped", "unavailable":
		return Signal{Attention, "delivery_" + outcome.Status, at}
	case "started":
		if since := moment(&outcome.StartedAt); since != nil && !since.After(now) && now.Sub(*since) <= running {
			return Signal{Running, "delivery_running", at}
		}

		return Signal{Attention, "delivery_stalled", at}
	case "accepted", "quiet":
		if when != nil && !when.After(now) {
			return Signal{Fine, "delivery_" + outcome.Status, at}
		}

		return Signal{Unverified, "delivery_unverified", nil}
	}

	return Signal{Unverified, "delivery_unverified", at}
}

// ofAlert also notices one that nobody looks at any more.
func ofAlert(alert *models.WidgetAlert, outcome *models.DeliveryOutcome, now time.Time) Signal {
	signal := ofDelivery(outcome, now)
	if outcome != nil && signal.State != Fine {
		return signal
	}
	since := alert.UpdatedAt
	if at := moment(signal.CheckedAt); at != nil {
		since = *at
	}
	if last := alert.LastTriggeredAt; last != nil {
		if last.After(now) {
			return Signal{Unverified, "delivery_unverified", nil}
		}
		if rested := last.Add(time.Duration(alert.CooldownMinutes) * time.Minute); rested.After(since) {
			since = rested
		}
	}
	// One that is looked at often always has a time that just came: the one before the grace counts.
	due, err := alert.Schedule.V.Last(now.Add(-grace))
	if err != nil || due.After(since) {
		return Signal{Attention, "alert_overdue", signal.CheckedAt}
	}

	return signal
}

// ofReport also notices one whose hour came and went.
func ofReport(subscription *models.DashboardSubscription, outcome *models.DeliveryOutcome, now time.Time) Signal {
	signal := ofDelivery(outcome, now)
	if outcome != nil && signal.State != Fine {
		return signal
	}
	since := subscription.CreatedAt
	if subscription.LastSentAt != nil {
		since = *subscription.LastSentAt
	}
	due, err := deliveries.ScheduleOf(subscription).Last(now)
	if err != nil || since.After(now) || subscription.UpdatedAt.After(now) {
		return Signal{Unverified, "delivery_unverified", nil}
	}
	// Saving it forgets how the last one went, and the schedule needs a moment to notice.
	late := now.Add(-grace)
	if due.After(since) && due.Before(late) && subscription.UpdatedAt.Before(late) {
		return Signal{Attention, "report_overdue", signal.CheckedAt}
	}

	return signal
}

// moment reads one that was written by api.Time.
func moment(text *string) *time.Time {
	if text == nil {
		return nil
	}
	at, err := time.Parse(time.RFC3339, *text)
	if err != nil {
		return nil
	}

	return &at
}
