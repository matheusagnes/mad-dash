package deliveries

import (
	"context"
	"errors"
	"log/slog"
	"maps"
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
	"app/prints"
	"app/services"
	"app/tenant"
)

// DueSubscriptions are the ones to send now, of every organization.
func DueSubscriptions(ctx context.Context) ([]models.DashboardSubscription, error) {
	subscriptions, err := tenant.Readable(ctx, tenant.Unscoped[models.DashboardSubscription]("the schedule works for every organization").
		// Nobody but who works in a space should hear of what is in it.
		WhereNotIn("organization_id", db.Table("organizations").WhereNotNull("space_of").Select("id")).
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
		_, err := queue.Dispatch(ctx, SendSubscription{SubscriptionID: subscription.ID})
		failures = append(failures, err)
	}

	return len(due), errors.Join(failures...)
}

// ScheduleOf is when a subscription is sent.
func ScheduleOf(s *models.DashboardSubscription) schedule.Schedule {
	return scheduleOf(s.ScheduleKind, s.Hour, s.Weekday, s.Monthday, s.Timezone)
}

func scheduleOf(kind string, hour int64, weekday, monthday *int64, timezone string) schedule.Schedule {
	when := schedule.Schedule{Kind: schedule.Kind(kind), Hour: int(hour), Timezone: timezone}
	if weekday != nil {
		when.Weekday = new(time.Weekday(*weekday))
	}
	if monthday != nil {
		when.Monthday = new(int(*monthday))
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
type SendSubscription struct {
	SubscriptionID int64
	// Now is for somebody who asked for it, whatever the schedule says.
	Now bool
}

func (SendSubscription) JobName() string           { return "subscriptions.send" }
func (SendSubscription) JobOptions() queue.Options { return options() }
func (j SendSubscription) UniqueID() string {
	id := strconv.FormatInt(j.SubscriptionID, 10)
	if j.Now {
		return id + " now"
	}

	return id
}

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
		if j.Now || !s.Enabled {
			return j.Now, nil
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
	case errors.Is(err, errFilters):
		t.state.Status, t.state.Reason = "failed", "filters"
	case err != nil:
		t.fail(ctx, err, "report")
	}
	if err := t.finish(ctx, values); err != nil {
		return err
	}
	t.note(ctx, models.ReportsTask, models.DashboardKind, subscription.DashboardID)
	if subscription.Personal { // they see it beside the dashboard, and it is of nobody else
		return nil
	}

	return t.warn(ctx, subscription.RunAsUserID, func() (name, path string, err error) {
		board, err := tenant.Query[models.Dashboard](ctx).WhereEq("id", subscription.DashboardID).First(ctx)

		return board.Name, "/dashboards/" + board.ULID, err
	})
}

var (
	errUnpublished = errors.New("the dashboard has no published version")
	errNothing     = errors.New("no widget of the dashboard could be drawn")
	// errFilters keeps the rows that a filter was there to leave out from being sent.
	errFilters = errors.New("the dashboard does not have a filter of the subscription any more")
)

// patience is for how long the same delivery is tried again when it reached nobody. After
// that it waits for the next one: an address that does not exist would be tried forever.
func patience(kind string) time.Duration {
	if kind == string(schedule.Hourly) {
		return 30 * time.Minute
	}

	return 2 * time.Hour
}

// send gives what is left to write on the subscription.
func send(ctx context.Context, t *try[models.DashboardSubscription], s *models.DashboardSubscription) (db.Values, error) {
	allowed, err := allowSubscription(ctx, s)
	if err != nil {
		return nil, err
	}
	t.state.Scope = &allowed.key
	to, err := allowed.audience(ctx, s.Recipients.V, allowed.groups)
	if err != nil {
		return nil, err
	}
	if to.count()+len(allowed.channels) == 0 {
		t.state.Status, t.state.Reason = "skipped", "no_destination"

		return nil, nil
	}

	settings := &services.From(ctx).Settings
	done, err := allowed.render(ctx)
	if err != nil {
		return nil, err
	}
	contents := &done.DeliveryContents
	t.state.DeliveryContents = contents
	cards, rendered, drawn, outcomes := done.cards, done.rendered, done.drawn, done.outcomes
	isEmpty := s.OnlyWithRows && done.rows == 0 && contents.UnavailableWidgets+contents.OmittedWidgets == 0
	if len(cards) > 0 && (done.hidden == len(cards) || isEmpty) {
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
	if s.Charts {
		if err := allowed.charts(ctx, rendered, outcomes); err != nil {
			return nil, err
		}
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
	if s.Subject != nil {
		message.Subject = *s.Subject
	}
	if s.ReplyTo != nil {
		message.ReplyTo = *s.ReplyTo
	}
	if s.Filters != nil {
		message.Values = s.Filters.V
	}
	message.Filters = prints.Filters(ctx, boards.Effect{Filters: allowed.board.Filters, Values: allowed.filters}, language(ctx))
	takesFiles := len(to.whole) > 0 || slices.ContainsFunc(allowed.channels, func(c models.NotificationChannel) bool { return notify.ChannelType(c.Type).TakesFiles() })
	if takesFiles && slices.Contains(formats, sheet.PDF) {
		pdf, err := allowed.pdf(ctx, board.Name, outcomes, now)
		switch {
		case ctx.Err() != nil:
			return nil, ctx.Err()
		case err != nil:
			contents.PDFFailed, message.PDFFailed = true, true
			slog.WarnContext(ctx, "the PDF of a subscription was not made", "dashboard", board.ULID, "error", explain(err))
		default:
			message.Attach(pdf)
		}
	}
	if s.Summary != nil {
		contents.Unsaid = len(message.Say(ctx, *s.Summary))
	}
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
	customer, err := allowed.look(ctx, board.CollectionID)
	if err != nil {
		return nil, err
	}
	counts, isWhole, stopped := deliver(ctx, message, customer, to, allowed.channels, still)
	details := audit.Details{"recipients": to.count(), "channels": len(allowed.channels), "accepted": counts.Accepted, "formats": formats}
	if err := audit.Record(allowed.as(ctx), models.SentAction, audit.OfDashboard(board), details); err != nil {
		slog.ErrorContext(ctx, "A delivery is missing from the audit trail.", "error", err)
	}
	t.sent(counts, stopped, !isWhole || contents.PDFFailed || contents.UnavailableWidgets+contents.OmittedWidgets+contents.AttachmentWarnings+contents.Unsaid > 0)
	if counts.Accepted == 0 && counts.Failed > 0 {
		if since, err := ScheduleOf(s).Last(now); err == nil && now.Sub(since) < patience(s.ScheduleKind) {
			return db.Values{"last_sent_at": s.LastSentAt}, nil
		}
	}

	return nil, nil
}

// drawing is what came of the cards of a dashboard.
type drawing struct {
	models.DeliveryContents
	cards        []frozen
	rendered     []notify.Rendered
	drawn        []insight.Widget
	outcomes     map[string]outcome
	hidden, rows int
}

// render draws the cards, as many as a message may have.
func (a *allowance) render(ctx context.Context) (*drawing, error) {
	placed := slices.DeleteFunc(slices.Clone(a.cards), func(card frozen) bool { return !a.board.Has(card.ulid) })
	cards := placed[:min(len(placed), max(1, services.From(ctx).Settings.Widgets))]
	d := &drawing{cards: cards, outcomes: map[string]outcome{}}
	d.OmittedWidgets, d.Version = len(placed)-len(cards), a.version
	for _, card := range cards {
		if card.card == nil {
			d.UnavailableWidgets++
			continue
		}
		shown := notify.Rendered{Widget: insight.Widget{ULID: card.ulid, Name: card.card.Name}, Failed: true}
		drawn, err := a.draw(ctx, card, nil)
		d.outcomes[card.ulid] = outcome{drawn, err}
		switch {
		case ctx.Err() != nil:
			return nil, ctx.Err()
		case isDenied(err) && !errors.Is(err, sqlgen.ErrHidden):
			return nil, err
		case err != nil: // a card with a hidden column is as empty as on the screen of its owner
			d.UnavailableWidgets++
			slog.WarnContext(ctx, "a widget of a subscription was not drawn", "dashboard", a.board.Dashboard.ULID, "widget", card.ulid, "error", explain(err))
		case drawn.Meta.RowCount == 0 && a.board.Layout.HidesEmpty(card.ulid):
			d.hidden++

			continue
		default:
			d.RenderedWidgets++
			d.rows += drawn.Meta.RowCount
			shown.Answer, shown.Failed = drawn.Answer(), false
			d.drawn = append(d.drawn, shown.Widget)
		}
		d.rendered = append(d.rendered, shown)
	}

	return d, nil
}

// Said is a summary as it would go now, and what else it may say.
type Said struct {
	Text    string         `json:"text"`
	Missing []string       `json:"missing"` // names that nothing has
	Tokens  []notify.Token `json:"tokens"`
}

// SummaryOf writes the summary of a subscription that may not be stored yet, as its owner sees
// the dashboard.
func SummaryOf(ctx context.Context, s *models.DashboardSubscription) (*Said, error) {
	allowed, err := allowSubscription(ctx, s)
	if err != nil {
		return nil, err
	}
	done, err := allowed.render(ctx)
	if err != nil {
		return nil, err
	}
	now, err := clock(ctx)
	if err != nil {
		return nil, err
	}
	ctx = Speaking(ctx, tenant.Organization(ctx))
	message := notify.NewDigest(allowed.board.Dashboard.Name, done.rendered, nil, nil, "", now, notify.About{}, services.From(ctx).Settings.Notify, readerOf(ctx))
	message.Filters = prints.Filters(ctx, boards.Effect{Filters: allowed.board.Filters, Values: allowed.filters}, language(ctx))

	return say(ctx, &message, s.Summary), nil
}

func say(ctx context.Context, message *notify.Message, summary *string) *Said {
	said := &Said{Tokens: notify.Tokens(ctx, *message), Missing: []string{}}
	if summary != nil {
		said.Missing = append(said.Missing, message.Say(ctx, *summary)...)
		said.Text = message.Summary
	}

	return said
}

// SummaryOfAlert writes the summary of an alert as if it told somebody of this reading.
func SummaryOfAlert(ctx context.Context, widget insight.Widget, condition notify.Condition, now time.Time, summary string) *Said {
	ctx = Speaking(ctx, tenant.Organization(ctx))
	message := notify.NewAlert(widget, condition, nil, "", now, notify.About{}, services.From(ctx).Settings.Notify, readerOf(ctx))

	return say(ctx, &message, &summary)
}

// allowance is a dashboard as whoever subscribed may see it.
type allowance struct {
	*permit
	board    *boards.Document
	version  int64
	cards    []frozen
	channels []models.NotificationChannel
	groups   []int64
	filters  map[string]any // of the subscription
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
	owner, err := become(ctx, s.RunAsUserID, s.ExecutionBound, s.Personal)
	if err != nil {
		return nil, err
	}
	at := permissions.Place{Collection: board.CollectionID}
	if !owner.may.SeeContent(at) || !s.Personal && !owner.may.EditContent(at) {
		return nil, errDenied
	}
	if err := owner.attend(ctx, s.CustomerID, board.CollectionID); err != nil {
		return nil, err
	}
	version, err := boards.Versions(&board).WhereEq("id", *board.PublishedVersionID).First(ctx)
	if err != nil {
		return nil, err
	}
	a := &allowance{permit: owner, version: version.Version}
	if a.board, err = boards.At(&board, &version); err != nil {
		return nil, err
	}
	parts, err := a.board.Parts(ctx)
	if err != nil {
		return nil, err
	}
	if closed, err := customers.Closed(ctx, board.CollectionID, parts); err != nil {
		return nil, err
	} else if closed {
		return nil, errDenied
	}
	if err := stillOf(ctx, board.CollectionID, parts, s.Customers.V); err != nil {
		return nil, err
	}
	if err := a.board.MayGoOut(ctx); err != nil {
		return nil, err
	}
	if s.Filters != nil {
		a.filters = map[string]any{}
		for key, value := range s.Filters.V {
			if !slices.ContainsFunc(a.board.Filters, func(f dashboard.Filter) bool { return f.Key == key }) {
				return nil, errFilters
			}
			a.filters[key] = value
		}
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
		parts, err := owner.sees(ctx, &board, card)
		if s.Personal && isDenied(err) { // its place is as closed as on their screen
			a.cards[len(a.cards)-1], parts, err = frozen{ulid: ulid, err: err}, []any{ulid}, nil
		}
		if err != nil {
			return nil, err
		}
		seen = append(seen, parts)
	}
	var to []any
	if a.channels, a.groups, to, err = destinations(ctx, SubscriptionChannels, SubscriptionGroups, s.ID); err != nil {
		return nil, err
	}
	// Nobody reads here what the owner may not.
	if err := boards.CloseLinks(owner.as(ctx), owner.may, &a.board.Layout); err != nil {
		return nil, err
	}

	return a, owner.seal("subscription", s.ULID, version.ID, seen, to)
}

// draw asks for a widget as the dashboard shows it with the filters of the subscription, and
// with the value of one more.
func (a *allowance) draw(ctx context.Context, f frozen, filters map[string]any) (*boards.Drawing, error) {
	if f.err != nil {
		return nil, f.err
	}
	sent := maps.Clone(a.filters)
	if sent == nil {
		sent = map[string]any{}
	}
	maps.Copy(sent, filters)
	request := &boards.Request{
		Board: a.board.Board, Dashboard: a.board.Dashboard, Access: boards.AccessOf(a.may, a.board),
		Sent: dashboard.Sent{Filters: sent}, Origin: "render",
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
	// What somebody asked to be told of is theirs, and the report goes to others.
	waiting := tenant.Query[models.WidgetAlert](ctx).WhereEq("enabled", true).WhereEq("personal", false).WhereIn("widget_id", ids)
	if s.CustomerID == nil {
		waiting = waiting.WhereNull("customer_id")
	} else {
		waiting = waiting.WhereEq("customer_id", *s.CustomerID)
	}
	rows, err := tenant.Readable(ctx, waiting.OrderBy("id"))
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
		if _, isOwn := a.filters[filter.Key]; isOwn {
			continue // the other values are not of this subscription
		}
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
func ShowSubscription(ctx context.Context, closed bool, s *models.DashboardSubscription) *models.DeliveryOutcome {
	return show(ctx, closed, s.RunAsUserID, s.LastDelivery, nil, func() string {
		allowed, err := allowSubscription(ctx, s)
		if err != nil {
			return hidden(ctx, err)
		}

		return allowed.key
	}).State
}
