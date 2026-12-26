package deliveries

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/queue"

	"app/audit"
	"app/boards"
	"app/customers"
	"app/engine/dashboard"
	"app/engine/insight"
	"app/engine/schedule"
	"app/engine/sheet"
	"app/engine/sqlgen"
	"app/models"
	"app/notify"
	"app/permissions"
	"app/services"
	"app/tenant"
)

// DueSubscriptions are the ones to send now, of every organization.
func DueSubscriptions(ctx context.Context) ([]models.DashboardSubscription, error) {
	subscriptions, err := tenant.Readable(ctx, tenant.Unscoped[models.DashboardSubscription]("the schedule works for every organization").
		WhereEq("enabled", true).
		WhereExists(db.Table("dashboards").WhereColumn("dashboards.id", "=", "dashboard_subscriptions.dashboard_id").
			WhereColumn("dashboards.organization_id", "=", "dashboard_subscriptions.organization_id").WhereNull("dashboards.deleted_at")).
		OrderBy("id"))
	if err != nil {
		return nil, err
	}
	now := date.Now(ctx)
	var due []models.DashboardSubscription
	for _, subscription := range subscriptions {
		ready, err := isDue(&subscription, now)
		if err != nil {
			slog.WarnContext(ctx, "a subscription has a schedule that cannot be followed", "subscription", subscription.ULID, "error", err)
		}
		if ready {
			due = append(due, subscription)
		}
	}

	return due, nil
}

// QueueSubscriptions puts in the queue the subscriptions to send now. One that cannot be
// put there does not hold the others.
func QueueSubscriptions(ctx context.Context) (int, error) {
	due, err := DueSubscriptions(ctx)
	if err != nil {
		return 0, err
	}
	var failures []error
	for _, subscription := range due {
		_, err := queue.Dispatch(ctx, SendSubscription{subscription.ID})
		failures = append(failures, err)
	}

	return len(due), errors.Join(failures...)
}

// ScheduleOf is when a subscription is sent.
func ScheduleOf(s *models.DashboardSubscription) schedule.Schedule {
	when := schedule.Schedule{Kind: schedule.Kind(s.ScheduleKind), Hour: int(s.Hour), Timezone: s.Timezone}
	if s.Weekday != nil {
		when.Weekday = new(time.Weekday(*s.Weekday))
	}
	if s.Monthday != nil {
		when.Monthday = new(int(*s.Monthday))
	}

	return when
}

func isDue(s *models.DashboardSubscription, now time.Time) (bool, error) {
	since := s.CreatedAt
	if s.LastSentAt != nil {
		since = *s.LastSentAt
	}

	return ScheduleOf(s).Due(since, now)
}

// SendSubscription draws a dashboard and sends it.
type SendSubscription struct{ SubscriptionID int64 }

func (SendSubscription) JobName() string           { return "subscriptions.send" }
func (SendSubscription) JobOptions() queue.Options { return options() }
func (j SendSubscription) UniqueID() string        { return strconv.FormatInt(j.SubscriptionID, 10) }

func (j SendSubscription) Handle(ctx context.Context) error {
	ctx, err := inside[models.DashboardSubscription](ctx, j.SubscriptionID)
	if err != nil || ctx == nil {
		return err
	}
	t := &try[models.DashboardSubscription]{
		id: j.SubscriptionID, column: "last_delivery",
		of: func(s *models.DashboardSubscription) *db.JSON[models.DeliveryState] { return s.LastDelivery },
	}
	subscription, err := t.begin(ctx, func(s *models.DashboardSubscription) (bool, error) {
		if !s.Enabled {
			return false, nil
		}

		return isDue(s, date.Now(ctx))
	})
	if err != nil || subscription == nil {
		return err
	}

	values, err := send(ctx, t, subscription)
	switch {
	case errors.Is(err, errReplaced):
		return nil
	case errors.Is(err, errUnpublished):
		t.state.Status, t.state.Reason = "skipped", "unpublished"
	case err != nil:
		t.fail(ctx, err, "report")
	}

	return t.finish(ctx, values)
}

var (
	errUnpublished = errors.New("the dashboard has no published version")
	errNothing     = errors.New("no widget of the dashboard could be drawn")
)

// patience is for how long the same delivery is tried again when it reached nobody. After
// that it waits for the next one: an address that does not exist would be tried forever.
const patience = 2 * time.Hour

// send gives what is left to write on the subscription.
func send(ctx context.Context, t *try[models.DashboardSubscription], s *models.DashboardSubscription) (db.Values, error) {
	allowed, err := allowSubscription(ctx, s)
	if err != nil {
		return nil, err
	}
	t.state.Scope = &allowed.key
	if len(s.Recipients.V)+len(allowed.channels) == 0 {
		t.state.Status, t.state.Reason = "skipped", "no_destination"

		return nil, nil
	}

	settings := &services.From(ctx).Settings
	cards := allowed.cards[:min(len(allowed.cards), max(1, settings.Widgets))]
	contents := &models.DeliveryContents{OmittedWidgets: len(allowed.cards) - len(cards), Version: allowed.version}
	t.state.DeliveryContents = contents
	var rendered []notify.Rendered
	var drawn []insight.Widget
	hidden := 0
	for _, card := range cards {
		if card.card == nil {
			contents.UnavailableWidgets++
			continue
		}
		shown := notify.Rendered{Widget: insight.Widget{ULID: card.ulid, Name: card.card.Name}, Failed: true}
		drawing, err := allowed.draw(ctx, card, nil)
		switch {
		case ctx.Err() != nil:
			return nil, ctx.Err()
		case isDenied(err) && !errors.Is(err, sqlgen.ErrHidden):
			return nil, err
		case err != nil: // a card with a hidden column is as empty as on the screen of its owner
			contents.UnavailableWidgets++
			slog.WarnContext(ctx, "a widget of a subscription was not drawn", "dashboard", allowed.board.Dashboard.ULID, "widget", card.ulid, "error", explain(err))
		case drawing.Meta.RowCount == 0 && allowed.board.Layout.HidesEmpty(card.ulid):
			hidden++

			continue
		default:
			contents.RenderedWidgets++
			shown.Answer, shown.Failed = drawing.Answer(), false
			drawn = append(drawn, shown.Widget)
		}
		rendered = append(rendered, shown)
	}
	if hidden > 0 && hidden == len(cards) {
		t.state.Status, t.state.Reason = "skipped", "empty"

		return db.Values{"last_sent_at": date.Now(ctx)}, nil
	}
	if len(cards) > 0 && len(drawn) == 0 {
		return nil, errNothing
	}

	now, err := clock(ctx)
	if err != nil {
		return nil, err
	}
	var report *notify.Report
	if s.Mode == "insight" {
		if report, err = allowed.report(ctx, s, drawn, now); err != nil {
			return nil, err
		}
		report.Narrative = narrate(ctx, report)
	}
	formats := []sheet.Format{}
	if s.Attachments != nil && allowed.downloads {
		for _, format := range s.Attachments.V {
			formats = append(formats, sheet.Format(format))
		}
	}
	board, organization := allowed.board.Dashboard, tenant.Organization(ctx)
	message := notify.NewDigest(board.Name, rendered, report, formats, settings.StudioURL+"/dashboards/"+board.ULID, now, notify.About{
		Dashboard:    &notify.Thing{ULID: board.ULID, Name: board.Name},
		Subscription: &notify.Thing{ULID: s.ULID},
		Organization: &notify.Thing{ULID: organization.ULID, Name: organization.Name},
	}, settings.Notify, readerOf(ctx))
	contents.AttachmentWarnings = len(message.TooLarge) + len(message.Cut)

	still := func() error {
		if err := t.still(ctx); err != nil {
			return err
		}
		again, err := allowSubscription(ctx, s)
		if err == nil && again.key != allowed.key {
			err = errDenied
		}

		return err
	}
	if err := still(); err != nil {
		return nil, err
	}
	if err := t.record(ctx, db.Values{"last_sent_at": now}); err != nil {
		return nil, err
	}
	customer, err := customers.Of(ctx, board.CollectionID)
	if err != nil {
		return nil, err
	}
	counts, stopped := deliver(ctx, message, customer, s.Recipients.V, allowed.channels, still)
	details := audit.Details{"recipients": len(s.Recipients.V), "channels": len(allowed.channels), "accepted": counts.Accepted, "formats": formats}
	if err := audit.Record(allowed.as(ctx), models.SentAction, audit.OfDashboard(board), details); err != nil {
		slog.ErrorContext(ctx, "A delivery is missing from the audit trail.", "error", err)
	}
	t.sent(counts, stopped, contents.UnavailableWidgets+contents.OmittedWidgets+contents.AttachmentWarnings > 0)
	if counts.Accepted == 0 && counts.Failed > 0 {
		if since, err := ScheduleOf(s).Last(now); err == nil && now.Sub(since) < patience {
			return db.Values{"last_sent_at": s.LastSentAt}, nil
		}
	}

	return nil, nil
}

// allowance is a dashboard as whoever subscribed may see it.
type allowance struct {
	*permit
	board    *boards.Document
	version  int64
	cards    []frozen
	channels []models.NotificationChannel
	// downloads is false when the owner may not take results out in a file.
	downloads bool
}

// frozen is a widget of the published version. With an err it cannot be drawn, and without
// a card nothing is known of it.
type frozen struct {
	ulid string
	card *boards.Card
	err  error
}

func allowSubscription(ctx context.Context, s *models.DashboardSubscription) (*allowance, error) {
	board, err := tenant.Query[models.Dashboard](ctx).WhereEq("id", s.DashboardID).First(ctx)
	if err != nil {
		return nil, err
	}
	if board.PublishedVersionID == nil {
		return nil, errUnpublished
	}
	owner, err := become(ctx, s.RunAsUserID, s.ExecutionBound)
	if err != nil {
		return nil, err
	}
	if !owner.may.EditContent(permissions.Place{Collection: board.CollectionID}) {
		return nil, errDenied
	}
	version, err := boards.Versions(&board).WhereEq("id", *board.PublishedVersionID).First(ctx)
	if err != nil {
		return nil, err
	}
	a := &allowance{permit: owner, version: version.Version}
	if a.board, err = boards.At(&board, &version); err != nil {
		return nil, err
	}
	sources, _ := a.board.Sources()
	if closed, err := customers.Closed(ctx, board.CollectionID, a.board.Layout.Widgets(), sources); err != nil {
		return nil, err
	} else if closed {
		return nil, errDenied
	}
	if a.downloads, err = permissions.MayDownload(owner.as(ctx)); err != nil {
		return nil, err
	}
	seen := []any{a.downloads}
	for _, ulid := range a.board.Layout.Widgets() {
		if slices.ContainsFunc(a.cards, func(f frozen) bool { return f.ulid == ulid }) {
			continue
		}
		card, err := a.board.Card(ctx, ulid)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		a.cards = append(a.cards, frozen{ulid, card, err})
		if card == nil {
			continue
		}
		// All of them, even the ones that a message has no room for.
		parts, err := owner.sees(ctx, card)
		if err != nil {
			return nil, err
		}
		seen = append(seen, parts)
	}
	channels, to, err := destinations(ctx, "dashboard_subscription_channels", "dashboard_subscription_id", s.ID)
	if err != nil {
		return nil, err
	}
	a.channels = channels

	return a, owner.seal("subscription", s.ULID, version.ID, seen, to)
}

// draw asks for a widget as the dashboard shows it when it is opened, or with the value of
// a filter.
func (a *allowance) draw(ctx context.Context, f frozen, filters map[string]any) (*boards.Drawing, error) {
	if f.err != nil {
		return nil, f.err
	}
	request := &boards.Request{
		Board: a.board.Board, Dashboard: a.board.Dashboard, Access: dashboard.Access{Studio: true},
		Sent: dashboard.Sent{Filters: filters}, Origin: "render",
	}
	for key := range filters {
		affected, err := f.card.Affected(ctx, request)
		if err != nil {
			return nil, err
		}
		if _, ok := affected[key]; !ok {
			return nil, errUnfiltered
		}
	}

	return f.card.Draw(a.as(ctx), request)
}

var errUnfiltered = errors.New("the filter does nothing to the widget")

// report looks for what is worth telling.
func (a *allowance) report(ctx context.Context, s *models.DashboardSubscription, widgets []insight.Widget, now time.Time) (*notify.Report, error) {
	ulids := make([]string, len(widgets))
	for i, w := range widgets {
		ulids[i] = w.ULID
	}
	found, err := tenant.Query[models.Widget](ctx).WhereIn("ulid", ulids).Get(ctx)
	if err != nil {
		return nil, err
	}
	names, ids := map[int64]string{}, []int64{}
	for _, w := range found {
		names[w.ID], ids = w.ULID, append(ids, w.ID)
	}
	rows, err := tenant.Readable(ctx, tenant.Query[models.WidgetAlert](ctx).WhereEq("enabled", true).WhereIn("widget_id", ids).OrderBy("id"))
	if err != nil {
		return nil, err
	}
	alerts := make([]insight.Alert, len(rows))
	for i := range rows {
		alerts[i] = insight.Alert{WidgetULID: names[rows[i].WidgetID], Rule: RuleOf(&rows[i])}
	}

	settings := &services.From(ctx).Settings.Insight
	report := &notify.Report{Findings: insight.Find(widgets, alerts, now, settings.Limits), Inspected: insight.Inspected(widgets)}
	if s.Insight != nil && !s.Insight.V.Drill {
		return report, nil
	}
	var filters []insight.Filter
	for _, filter := range a.board.Filters {
		choices := insight.Filter{Key: filter.Key, Label: filter.Label}
		for _, option := range filter.Options {
			choices.Values = append(choices.Values, option.Value)
		}
		if len(choices.Values) > 0 {
			filters = append(filters, choices)
		}
	}
	report.Drills = insight.Explain(ctx, report.Findings, widgets, filters, func(ctx context.Context, ulid, filter, value string) (insight.Answer, error) {
		i := slices.IndexFunc(a.cards, func(f frozen) bool { return f.ulid == ulid })
		if i < 0 {
			return insight.Answer{}, errUnfiltered
		}
		drawing, err := a.draw(ctx, a.cards[i], map[string]any{filter: value})
		if err != nil {
			return insight.Answer{}, err
		}

		return drawing.Answer(), nil
	}, settings.Budget)

	return report, nil
}

// ShowSubscription is for a subscription of the current member's organization.
func ShowSubscription(ctx context.Context, enforced bool, s *models.DashboardSubscription) *models.DeliveryOutcome {
	return show(ctx, enforced, s.RunAsUserID, s.LastDelivery, nil, func() string {
		allowed, err := allowSubscription(ctx, s)
		if err != nil {
			return hidden(ctx, err)
		}

		return allowed.key
	}).State
}
