package monitoring

import (
	"context"

	"go.laravel.com/date"

	"app/api"
	"app/deliveries"
	"app/engine/schedule"
	"app/models"
	"app/rowaccess"
	"app/tenant"
)

// Delivery is an alert or a report of the organization, turned on or not, for administrators.
type Delivery struct {
	Kind     string   `json:"kind"` // alert or report
	ULID     string   `json:"ulid"`
	Resource *Subject `json:"resource"`
	Enabled  bool     `json:"enabled"`
	// Owner is whose access it is sent with. It is nil when they left, and nothing is sent.
	Owner      *Person            `json:"owner"`
	Recipients int                `json:"recipients"`
	Schedule   *schedule.Schedule `json:"schedule"` // of a report or an outlet
	LastSentAt *string            `json:"lastSentAt"`
	Signal     Signal             `json:"signal"`
}

type Person struct {
	ULID string `json:"ulid"`
	Name string `json:"name"`
}

// ReadDeliveries lists the alerts first, then the outlets, and each kind by the name of its card or dashboard.
func ReadDeliveries(ctx context.Context) ([]Delivery, error) {
	alerts, err := tenant.Readable(ctx, tenant.Query[models.WidgetAlert](ctx).WhereEq("personal", false).OrderBy("id"))
	if err != nil {
		return nil, err
	}
	reports, err := tenant.Readable(ctx, tenant.Query[models.DashboardSubscription](ctx).WhereEq("personal", false).OrderBy("id"))
	if err != nil {
		return nil, err
	}
	outlets, err := tenant.Readable(ctx, tenant.Query[models.WidgetOutlet](ctx).OrderBy("id"))
	if err != nil {
		return nil, err
	}
	names, people := Names{}, []int64{}
	for i := range alerts {
		names.Want(models.WidgetKind, alerts[i].WidgetID)
		if id := alerts[i].RunAsUserID; id != nil {
			people = append(people, *id)
		}
	}
	for i := range outlets {
		names.Want(models.WidgetKind, outlets[i].WidgetID)
		if id := outlets[i].RunAsUserID; id != nil {
			people = append(people, *id)
		}
	}
	for i := range reports {
		names.Want(models.DashboardKind, reports[i].DashboardID)
		if id := reports[i].RunAsUserID; id != nil {
			people = append(people, *id)
		}
	}
	if err := names.Find(ctx); err != nil {
		return nil, err
	}
	owners, err := deliveries.Owners(ctx, people)
	if err != nil {
		return nil, err
	}
	enforced, err := rowaccess.Enforced(ctx)
	if err != nil {
		return nil, err
	}
	owner := func(id *int64, bound bool) *Person {
		if !bound || id == nil || owners[*id] == nil || owners[*id].User == nil {
			return nil
		}

		return &Person{owners[*id].User.ULID, owners[*id].User.Name}
	}

	all, now := []Delivery{}, date.Now(ctx)
	for i := range alerts {
		a := &alerts[i]
		card := names.Of(models.WidgetKind, a.WidgetID)
		if card == nil || card.Deleted {
			continue
		}
		one := Delivery{
			Kind: "alert", ULID: a.ULID, Resource: card, Enabled: a.Enabled, Owner: owner(a.RunAsUserID, a.ExecutionBound),
			Recipients: len(a.Recipients.V), LastSentAt: api.Time(a.LastTriggeredAt), Signal: ofDelivery(nil, now),
		}
		if shown := deliveries.ShowAlert(ctx, enforced, a).State; !withheld(ctx, enforced, a.RunAsUserID, a.LastEvaluation != nil, shown) {
			one.Signal = ofAlert(a, shown, now)
		}
		all = append(all, one.settled())
	}
	for i := range outlets {
		o := &outlets[i]
		card := names.Of(models.WidgetKind, o.WidgetID)
		if card == nil || card.Deleted {
			continue
		}
		one := Delivery{
			Kind: "outlet", ULID: o.ULID, Resource: card, Enabled: o.Enabled, Owner: owner(o.RunAsUserID, o.ExecutionBound),
			Recipients: 1, Schedule: new(deliveries.OutletSchedule(o)), LastSentAt: api.Time(o.LastSentAt), Signal: ofDelivery(nil, now),
		}
		if shown := deliveries.ShowOutlet(ctx, enforced, o); !withheld(ctx, enforced, o.RunAsUserID, o.LastDelivery != nil, shown) {
			one.Signal = ofScheduled(deliveries.OutletSchedule(o), o.CreatedAt, o.UpdatedAt, o.LastRunAt, shown, now)
		}
		all = append(all, one.settled())
	}
	for i := range reports {
		s := &reports[i]
		board := names.Of(models.DashboardKind, s.DashboardID)
		if board == nil || board.Deleted {
			continue
		}
		one := Delivery{
			Kind: "report", ULID: s.ULID, Resource: board, Enabled: s.Enabled, Owner: owner(s.RunAsUserID, s.ExecutionBound),
			Recipients: len(s.Recipients.V), Schedule: new(deliveries.ScheduleOf(s)), LastSentAt: api.Time(s.LastSentAt), Signal: ofDelivery(nil, now),
		}
		if shown := deliveries.ShowSubscription(ctx, enforced, s); !withheld(ctx, enforced, s.RunAsUserID, s.LastDelivery != nil, shown) {
			one.Signal = ofReport(s, shown, now)
		}
		all = append(all, one.settled())
	}

	return all, nil
}

// settled says of the ones that will not be sent why, before how the last time went.
func (d Delivery) settled() Delivery {
	switch {
	case !d.Enabled:
		d.Signal = Signal{Unverified, "delivery_paused", d.Signal.CheckedAt}
	case d.Owner == nil:
		d.Signal = Signal{Attention, "delivery_ownerless", d.Signal.CheckedAt}
	}

	return d
}
