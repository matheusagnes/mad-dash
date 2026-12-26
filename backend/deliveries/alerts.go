package deliveries

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"slices"
	"strconv"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/queue"

	"app/boards"
	"app/customers"
	"app/engine/dashboard"
	"app/engine/insight"
	"app/models"
	"app/notify"
	"app/services"
	"app/tenant"
	"app/webhooks"
)

// DueAlerts are the ones to look at now, of every organization.
func DueAlerts(ctx context.Context) ([]models.WidgetAlert, error) {
	alerts, err := tenant.Readable(ctx, tenant.Unscoped[models.WidgetAlert]("the schedule works for every organization").
		WhereEq("enabled", true).
		WhereExists(db.Table("widgets").WhereColumn("widgets.id", "=", "widget_alerts.widget_id").
			WhereColumn("widgets.organization_id", "=", "widget_alerts.organization_id").WhereNull("widgets.deleted_at")).
		OrderBy("id"))
	if err != nil {
		return nil, err
	}
	now := date.Now(ctx)
	var due []models.WidgetAlert
	for _, alert := range alerts {
		if rested(&alert, now) {
			due = append(due, alert)
		}
	}

	return due, nil
}

// QueueAlerts puts in the queue the alerts to look at now. One that cannot be put there
// does not hold the others.
func QueueAlerts(ctx context.Context) (int, error) {
	due, err := DueAlerts(ctx)
	if err != nil {
		return 0, err
	}
	var failures []error
	for _, alert := range due {
		_, err := queue.Dispatch(ctx, CheckAlert{alert.ID})
		failures = append(failures, err)
	}

	return len(due), errors.Join(failures...)
}

// rested tells whether enough time passed since the alert last told somebody.
func rested(alert *models.WidgetAlert, now time.Time) bool {
	return alert.LastTriggeredAt == nil ||
		!alert.LastTriggeredAt.Add(time.Duration(alert.CooldownMinutes)*time.Minute).After(now)
}

// CheckAlert looks at the number of an alert, and tells who wants to know.
type CheckAlert struct{ AlertID int64 }

func (CheckAlert) JobName() string           { return "alerts.check" }
func (CheckAlert) JobOptions() queue.Options { return options() }
func (j CheckAlert) UniqueID() string        { return strconv.FormatInt(j.AlertID, 10) }

func (j CheckAlert) Handle(ctx context.Context) error {
	ctx, err := inside[models.WidgetAlert](ctx, j.AlertID)
	if err != nil || ctx == nil {
		return err
	}
	t := &try[models.WidgetAlert]{
		id: j.AlertID, column: "last_evaluation",
		of: func(a *models.WidgetAlert) *db.JSON[models.DeliveryState] { return a.LastEvaluation },
	}
	alert, err := t.begin(ctx, func(a *models.WidgetAlert) (bool, error) {
		return a.Enabled && rested(a, date.Now(ctx)), nil
	})
	if err != nil || alert == nil {
		return err
	}

	values, err := check(ctx, t, alert)
	switch {
	case errors.Is(err, errReplaced):
		return nil
	case insight.Reason(err) != "":
		t.state.Status, t.state.Reason = "unavailable", insight.Reason(err)
	case err != nil:
		t.fail(ctx, err, "query")
	}
	if err := t.finish(ctx, values); err != nil {
		return err
	}
	t.note(ctx, models.AlertsTask, models.WidgetKind, alert.WidgetID)
	if alert.Personal {
		return nil
	}

	return t.warn(ctx, alert.RunAsUserID, func() (name, path string, err error) {
		w, err := tenant.Query[models.Widget](ctx).WhereEq("id", alert.WidgetID).First(ctx)

		return w.Name, "/widgets/" + w.ULID, err
	})
}

// RuleOf is what the alert waits for.
func RuleOf(alert *models.WidgetAlert) insight.Rule {
	return insight.Rule{
		Metric: alert.MetricPath, Aggregation: insight.Aggregation(alert.Aggregation),
		Operator: insight.Operator(alert.Operator), Threshold: alert.Threshold,
	}
}

// check gives what is left to write on the alert.
func check(ctx context.Context, t *try[models.WidgetAlert], alert *models.WidgetAlert) (db.Values, error) {
	owner, card, channels, err := allowAlert(ctx, alert)
	if err != nil {
		return nil, err
	}
	place := card.Widget.CollectionID
	if owner.shown != nil {
		place = owner.shown.Dashboard.CollectionID
	}
	t.state.Scope = &owner.key
	rule := RuleOf(alert)
	request := &boards.Request{
		Access: dashboard.Access{Studio: true}, Origin: "render",
		// How old the data is cannot come from an answer that was kept.
		Fresh: rule.Aggregation == insight.AgeHours, Live: rule.Aggregation == insight.AgeHours,
	}
	page := "/widgets/" + card.Widget.ULID
	if owner.shown != nil {
		request.Board, request.Dashboard, request.Access = owner.shown.Board, owner.shown.Dashboard, boards.AccessOf(owner.may, owner.shown)
		page = "/dashboards/" + owner.shown.Dashboard.ULID
	}
	drawing, err := card.Draw(owner.as(ctx), request)
	if err != nil {
		return nil, err
	}
	now, err := clock(ctx)
	if err != nil {
		return nil, err
	}
	reading, met, err := rule.Evaluate(drawing.Answer(), now)
	if err != nil {
		return nil, err
	}

	still := func() error {
		if err := t.still(ctx); err != nil {
			return err
		}
		again, _, _, err := allowAlert(ctx, alert)
		if err == nil && again.key != owner.key {
			err = errDenied
		}

		return err
	}
	if err := still(); err != nil {
		return nil, err
	}
	values := db.Values{"last_value": storable(reading.Value), "last_value_scope_hash": owner.key}
	if goal := reading.Goal; goal != nil {
		last := ""
		if alert.LastState != nil && alert.LastValueScopeHash != nil && *alert.LastValueScopeHash == owner.key {
			last = *alert.LastState
		}
		met, values["last_state"] = goal.Tells(last), goal.Key()
	}
	if !met {
		t.state.Status = "quiet"

		return values, nil
	}
	values["last_triggered_at"] = now
	if err := t.record(ctx, values); err != nil {
		return nil, err
	}

	organization := tenant.Organization(ctx)
	settings := &services.From(ctx).Settings
	message := notify.NewAlert(
		insight.Widget{ULID: card.Widget.ULID, Name: card.Name, Answer: drawing.Answer()},
		notify.Condition{Rule: rule, Reading: reading},
		settings.StudioURL+page, now,
		notify.About{
			Widget:       &notify.Thing{ULID: card.Widget.ULID, Name: card.Name},
			Alert:        &notify.Thing{ULID: alert.ULID},
			Organization: &notify.Thing{ULID: organization.ULID, Name: organization.Name},
		}, settings.Notify, readerOf(ctx))
	customer, err := owner.look(ctx, place)
	if err != nil {
		return nil, err
	}
	counts, stopped := deliver(ctx, message, customer, owner.to(alert.Recipients.V), channels, still)
	t.sent(counts, stopped, false)
	if counts.Accepted == 0 && counts.Failed > 0 {
		// Nobody knows yet, so it does not rest.
		return db.Values{"last_triggered_at": alert.LastTriggeredAt, "last_state": alert.LastState}, nil
	}
	if alert.Personal {
		return nil, nil
	}
	webhooks.Emit(ctx, webhooks.AlertTriggered, webhooks.Subject{
		Kind: "widget", ULID: card.Widget.ULID, Name: card.Name, URL: webhooks.Page(ctx, "/widgets/"+card.Widget.ULID),
	}, map[string]any{"alert": alert.ULID})

	return nil, nil
}

// allowAlert gives what an alert reads, if whoever saved it may still see it.
func allowAlert(ctx context.Context, alert *models.WidgetAlert) (*permit, *boards.Card, []models.NotificationChannel, error) {
	if alert.Personal {
		return allowPersonal(ctx, alert)
	}
	owner, err := become(ctx, alert.RunAsUserID, alert.ExecutionBound, false)
	if err != nil {
		return nil, nil, nil, err
	}
	w, err := tenant.Query[models.Widget](ctx).WhereEq("id", alert.WidgetID).First(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	if !owner.may.EditContent(place(&w)) {
		return nil, nil, nil, errDenied
	}
	if err := owner.attend(ctx, alert.CustomerID, w.CollectionID); err != nil {
		return nil, nil, nil, err
	}
	card, err := boards.Live(ctx, &w)
	if err != nil {
		return nil, nil, nil, err
	}
	parts, err := boards.PartsOf(ctx, w.ULID)
	if err != nil {
		return nil, nil, nil, err
	}
	if card.Source != nil {
		parts.Sources = []string{card.Source.ULID}
	}
	if closed, err := customers.Closed(ctx, w.CollectionID, parts); err != nil {
		return nil, nil, nil, err
	} else if closed {
		return nil, nil, nil, errDenied
	}
	if err := stillOf(ctx, w.CollectionID, parts, alert.Customers.V); err != nil {
		return nil, nil, nil, err
	}
	customer, err := customers.Of(ctx, w.CollectionID)
	if err != nil {
		return nil, nil, nil, err
	}
	if err := card.MayGoTo(ctx, customer); err != nil {
		return nil, nil, nil, err
	}
	seen, err := owner.sees(ctx, nil, card)
	if err != nil {
		return nil, nil, nil, err
	}
	channels, to, err := destinations(ctx, "widget_alert_channels", "widget_alert_id", alert.ID)
	if err != nil {
		return nil, nil, nil, err
	}

	return owner, card, channels, owner.seal("alert", alert.ULID, seen, to, []any{alert.MetricPath, alert.Aggregation, alert.Operator, alert.Threshold})
}

// allowPersonal is allowAlert for who only reads, on the dashboard where they see the card.
func allowPersonal(ctx context.Context, alert *models.WidgetAlert) (*permit, *boards.Card, []models.NotificationChannel, error) {
	if alert.DashboardID == nil {
		return nil, nil, nil, errDenied
	}
	// The dashboard is asked for as if it was to be sent to them, which looks at the same things.
	allowed, err := allowSubscription(ctx, &models.DashboardSubscription{
		ULID: alert.ULID, DashboardID: *alert.DashboardID, RunAsUserID: alert.RunAsUserID, ExecutionBound: alert.ExecutionBound,
		Personal: true, Customers: alert.Customers, CustomerID: alert.CustomerID,
	})
	if errors.Is(err, errUnpublished) {
		err = errDenied
	}
	if err != nil {
		return nil, nil, nil, err
	}
	w, err := tenant.Query[models.Widget](ctx).WhereEq("id", alert.WidgetID).First(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	at := slices.IndexFunc(allowed.cards, func(f frozen) bool { return f.ulid == w.ULID })
	if at < 0 || allowed.cards[at].card == nil {
		return nil, nil, nil, errDenied
	}
	owner := allowed.permit
	owner.shown = allowed.board

	return owner, allowed.cards[at].card, nil,
		owner.seal("alert", alert.ULID, owner.key, []any{alert.MetricPath, alert.Aggregation, alert.Operator, alert.Threshold})
}

// storable is nil for a number that does not fit in the column.
func storable(value float64) *float64 {
	if math.Abs(value) >= LargestNumber {
		return nil
	}

	return &value
}

// LargestNumber is the first one that the limit and the last value of an alert cannot be.
const LargestNumber = 1e14

// clock is the time where the organization is.
func clock(ctx context.Context) (time.Time, error) {
	zone, err := tenant.Organization(ctx).Clock()
	if err != nil {
		return time.Time{}, err
	}

	return date.Now(ctx).In(zone), nil
}

// Shown gives what the member may see of how an alert went. When the organization protects
// rows, that is only for whoever saved it, while they have the same access: a number says
// something about the rows it came from.
type Shown struct {
	State   *models.DeliveryOutcome
	Reading bool // whether the last value may be seen too
}

// ShowAlert is for an alert of the current member's organization.
func ShowAlert(ctx context.Context, closed bool, alert *models.WidgetAlert) Shown {
	key := func() string {
		owner, _, _, err := allowAlert(ctx, alert)
		if err != nil {
			return hidden(ctx, err)
		}

		return owner.key
	}

	return show(ctx, closed, alert.RunAsUserID, alert.LastEvaluation, alert.LastValueScopeHash, key)
}

func hidden(ctx context.Context, err error) string {
	if !isDenied(err) {
		slog.WarnContext(ctx, "a delivery is shown without its state", "error", explain(err))
	}

	return ""
}

func show(ctx context.Context, closed bool, owner *int64, state *db.JSON[models.DeliveryState], reading *string, key func() string) Shown {
	shown := Shown{Reading: true}
	if state != nil {
		shown.State = &state.V.DeliveryOutcome
	}
	if !closed {
		return shown
	}
	if owner == nil || *owner != tenant.UserID(ctx) || state == nil && reading == nil {
		return Shown{}
	}
	now := key()
	if state != nil && (state.V.Scope == nil || now == "" || *state.V.Scope != now) {
		shown.State = nil
	}
	shown.Reading = reading != nil && now != "" && *reading == now

	return shown
}
