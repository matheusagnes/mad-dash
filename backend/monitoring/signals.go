// Package monitoring tells what needs attention from what is already written: it asks
// nothing of the databases of the customers, and sends nothing.
package monitoring

import (
	"time"

	"app/api"
	"app/deliveries"
	"app/engine/schedule"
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
	if since.Before(now.Add(-grace)) {
		return Signal{Attention, "alert_overdue", signal.CheckedAt}
	}

	return signal
}

// ofReport also notices one whose hour came and went.
func ofReport(subscription *models.DashboardSubscription, outcome *models.DeliveryOutcome, now time.Time) Signal {
	return ofScheduled(deliveries.ScheduleOf(subscription), subscription.CreatedAt, subscription.UpdatedAt, subscription.LastSentAt, outcome, now)
}

func ofScheduled(when schedule.Schedule, created, saved time.Time, last *time.Time, outcome *models.DeliveryOutcome, now time.Time) Signal {
	signal := ofDelivery(outcome, now)
	if outcome != nil && signal.State != Fine {
		return signal
	}
	since := created
	if last != nil {
		since = *last
	}
	due, err := when.Last(now)
	if err != nil || since.After(now) || saved.After(now) {
		return Signal{Unverified, "delivery_unverified", nil}
	}
	// Saving it forgets how the last one went, and the schedule needs a moment to notice.
	late := now.Add(-grace)
	if due.After(since) && due.Before(late) && saved.Before(late) {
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
