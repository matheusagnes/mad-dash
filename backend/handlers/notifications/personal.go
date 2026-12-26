package notifications

import (
	"context"
	"net/http"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/boards"
	"app/customers"
	"app/deliveries"
	"app/engine/insight"
	"app/engine/ordered"
	"app/engine/schedule"
	"app/input"
	"app/models"
	"app/permissions"
	"app/tenant"
)

// mostNotices is how many of each kind one person may have in the organization.
const mostNotices = 50

// ownNotices is what a person asked to be told about one dashboard.
type ownNotices struct {
	Email        string     `json:"email"` // the only address that they go to
	Subscription *following `json:"subscription"`
	Alerts       []ownAlert `json:"alerts"`
	Formats      []string   `json:"formats"` // of the files that may go with it
}

type following struct {
	Attachments  []string                `json:"attachments"`
	Filters      map[string]string       `json:"filters"`
	OnlyWithRows bool                    `json:"onlyWithRows"`
	ScheduleKind string                  `json:"scheduleKind"`
	Hour         int64                   `json:"hour"`
	Weekday      *int64                  `json:"weekday"`
	Monthday     *int64                  `json:"monthday"`
	Timezone     string                  `json:"timezone"`
	Enabled      bool                    `json:"enabled"`
	LastSentAt   *string                 `json:"lastSentAt"`
	Delivery     *models.DeliveryOutcome `json:"delivery"`
}

type ownAlert struct {
	ULID            string                  `json:"ulid"`
	Widget          string                  `json:"widget"`
	WidgetName      string                  `json:"widgetName"`
	MetricPath      string                  `json:"metricPath"`
	Operator        string                  `json:"operator"`
	Threshold       float64                 `json:"threshold"`
	Aggregation     string                  `json:"aggregation"`
	CooldownMinutes int64                   `json:"cooldownMinutes"`
	Enabled         bool                    `json:"enabled"`
	LastTriggeredAt *string                 `json:"lastTriggeredAt"`
	Evaluation      *models.DeliveryOutcome `json:"evaluation"`
}

// readable finds a published dashboard that the person sees. The rest does not exist for them.
func readable(r *web.Request) (*models.Dashboard, *permissions.Permissions, error) {
	board, may, err := findDashboard(r)
	if err == nil && board.PublishedVersionID == nil {
		err = api.NotFound()
	}

	return board, may, err
}

func ownSubscription(r *web.Request, board *models.Dashboard) *model.Builder[models.DashboardSubscription] {
	return of(r, tenant.Query[models.DashboardSubscription](r)).WhereEq("dashboard_id", board.ID)
}

func ownAlerts(r *web.Request, board *models.Dashboard) *model.Builder[models.WidgetAlert] {
	return of(r, tenant.Query[models.WidgetAlert](r)).WhereEq("dashboard_id", board.ID)
}

// of leaves what the person asked for themselves, for the customer that is open when they are of one.
func of[M any](r *web.Request, rows *model.Builder[M]) *model.Builder[M] {
	rows = rows.WhereEq("personal", true).WhereEq("run_as_user_id", tenant.UserID(r))
	if one := tenant.Customer(r); one != 0 {
		rows = rows.WhereEq("customer_id", one)
	}

	return rows
}

func IndexNotices(r *web.Request) *web.Response {
	board, _, err := readable(r)
	if err != nil {
		return web.Fail(err)
	}
	shown := ownNotices{Email: r.User[models.User]().Email, Alerts: []ownAlert{}, Formats: []string{}}
	may, err := mayAttach(r)
	if err != nil {
		return web.Fail(err)
	}
	if may {
		for _, format := range formats {
			shown.Formats = append(shown.Formats, string(format))
		}
	}
	row, err := ownSubscription(r, board).First(r)
	if err != nil && !db.IsNotFound(err) {
		return web.Fail(err)
	}
	if err == nil {
		shown.Subscription = presentFollowing(&row)
	}
	alerts, err := ownAlerts(r, board).OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	cards, err := cardsOf(r, alerts)
	if err != nil {
		return web.Fail(err)
	}
	for i := range alerts {
		if card := cards[alerts[i].WidgetID]; card != nil { // it goes with the alert when it is deleted
			shown.Alerts = append(shown.Alerts, presentOwn(&alerts[i], card))
		}
	}

	return api.OK(shown)
}

func cardsOf(ctx context.Context, alerts []models.WidgetAlert) (map[int64]*models.Widget, error) {
	ids := make([]int64, len(alerts))
	for i := range alerts {
		ids[i] = alerts[i].WidgetID
	}
	found, err := tenant.Query[models.Widget](ctx).WhereIn("id", ids).Get(ctx)
	cards := map[int64]*models.Widget{}
	for i := range found {
		cards[found[i].ID] = &found[i]
	}

	return cards, err
}

func presentFollowing(row *models.DashboardSubscription) *following {
	shown := &following{
		Attachments: attachmentsOf(row), Filters: filtersOf(row), OnlyWithRows: row.OnlyWithRows,
		ScheduleKind: row.ScheduleKind, Hour: row.Hour, Weekday: row.Weekday, Monthday: row.Monthday, Timezone: row.Timezone,
		Enabled: row.Enabled, LastSentAt: api.Time(row.LastSentAt),
	}
	if row.LastDelivery != nil {
		shown.Delivery = &row.LastDelivery.V.DeliveryOutcome
	}

	return shown
}

func presentOwn(row *models.WidgetAlert, card *models.Widget) ownAlert {
	shown := ownAlert{
		ULID: row.ULID, Widget: card.ULID, WidgetName: card.Name, MetricPath: row.MetricPath,
		Operator: row.Operator, Threshold: row.Threshold, Aggregation: row.Aggregation,
		CooldownMinutes: row.CooldownMinutes, Enabled: row.Enabled, LastTriggeredAt: api.Time(row.LastTriggeredAt),
	}
	if row.LastEvaluation != nil {
		shown.Evaluation = &row.LastEvaluation.V.DeliveryOutcome
	}

	return shown
}

// mayAttach is false for a session in the page of another system that was not given the files.
func mayAttach(r *web.Request) (bool, error) {
	if inside := r.User[models.User]().Inside; inside != nil && !slices.Contains(inside.Can, models.CanDownload) {
		return false, nil
	}

	return permissions.MayDownload(r)
}

// Follow has the dashboard sent to the person, and to nobody else.
func Follow(r *web.Request) *web.Response {
	board, _, err := readable(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := read(r,
		input.F("scheduleKind", "required|string", oneOf([]schedule.Kind{schedule.Daily, schedule.Weekly, schedule.Monthly})),
		input.F("hour", "required|integer|between:0,23"),
		input.F("weekday", "sometimes|nullable|integer|between:0,6"),
		input.F("monthday", "sometimes|nullable|integer|between:1,31"),
		input.F("timezone", "sometimes|string|max:64"),
		input.F("enabled", "sometimes|boolean"),
		input.F("filters", "sometimes|nullable|array"),
		input.F("filters.*", "present|nullable|string|max:1000"),
		input.F("onlyWithRows", "sometimes|boolean"),
		input.F("attachments", "sometimes|array|max:3"),
		input.F("attachments.*", "required|string", oneOf(formats)),
	)
	if err != nil {
		return web.Fail(err)
	}
	row, err := ownSubscription(r, board).First(r)
	if err != nil && !db.IsNotFound(err) {
		return web.Fail(err)
	}
	if err != nil {
		row = models.DashboardSubscription{
			DashboardID: board.ID, Mode: "digest", Charts: true, Insight: &db.JSON[models.InsightOptions]{V: models.InsightOptions{}},
			Attachments: &db.JSON[[]string]{V: []string{}}, Timezone: "UTC", Enabled: true, CreatedBy: tenant.Author(r),
		}
	}
	row.Recipients.V = []string{}
	if len(data.Strings("attachments")) > 0 {
		may, err := mayAttach(r)
		if err == nil && !may {
			err = permissions.NoDownloads()
		}
		if err != nil {
			return web.Fail(err)
		}
	}
	if err := attachAll(r, data, &row); err != nil {
		return web.Fail(err)
	}
	if data.Has("filters") {
		if err := filter(r, board, &row, data); err != nil {
			return web.Fail(err)
		}
	}
	if data.Has("onlyWithRows") {
		row.OnlyWithRows = data.Bool("onlyWithRows")
	}
	if data.Has("enabled") {
		row.Enabled = data.Bool("enabled")
	}
	if err := timetableOf(&row).follow(data); err != nil {
		return web.Fail(err)
	}
	if row.CustomerID, err = openCustomer(r, board); err != nil {
		return web.Fail(err)
	}
	row.RunAsUserID, row.ExecutionBound, row.Personal, row.LastDelivery = tenant.Author(r), true, true, nil
	if row.Customers.V, err = deliveries.SubscriptionIsOf(r, board); err != nil {
		return web.Fail(err)
	}
	err = db.Transaction(r, func(ctx context.Context) error {
		if err := room(r.WithContext(ctx), row.ID, of(r.WithContext(ctx), tenant.Query[models.DashboardSubscription](ctx))); err != nil {
			return err
		}

		return saveRow(ctx, &row, row.ID)
	})
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(presentFollowing(&row))
}

// room refuses one more than a person may have.
func room[M any](r *web.Request, id int64, rows *model.Builder[M]) error {
	if id != 0 {
		return nil
	}
	if err := tenant.Lock(r); err != nil {
		return err
	}
	count, err := rows.Count(r)
	if err == nil && count >= mostNotices {
		err = api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "You have as many of these as you may.",
			map[string]any{"reason": "too_many", "max": mostNotices})
	}

	return err
}

// openCustomer is whose databases the person reads now. The one of the dashboard comes first, for
// somebody of two customers may have no other open.
func openCustomer(r *web.Request, board *models.Dashboard) (*int64, error) {
	if tenant.External(r) {
		owner, err := customers.Of(r, board.CollectionID)
		if err != nil {
			return nil, err
		}
		if owner != nil {
			return &owner.ID, nil
		}
		if tenant.DatabaseOf(r) == 0 {
			return nil, api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "Say which customer this is for.", map[string][]string{customers.Field: {"required"}})
		}
	}
	if open := tenant.DatabaseOf(r); open != 0 {
		return &open, nil
	}

	return nil, nil
}

func Unfollow(r *web.Request) *web.Response {
	board, _, err := readable(r)
	if err != nil {
		return web.Fail(err)
	}
	if _, err := ownSubscription(r, board).Delete(r); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// ShowMetrics lists the numbers of a card that the person may ask to be told about: the ones that
// it shows them.
func ShowMetrics(r *web.Request) *web.Response {
	board, may, err := readable(r)
	if err != nil {
		return web.Fail(err)
	}
	drawing, _, err := drawn(r, may, board, r.PathValue("widget"))
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(struct {
		Metrics     []string `json:"metrics"`
		DateMetrics []string `json:"dateMetrics"`
	}{append([]string{}, insight.Metrics(drawing.Block)...), append([]string{}, insight.Dates(drawing.Block)...)})
}

func drawn(r *web.Request, may *permissions.Permissions, board *models.Dashboard, widget string) (*boards.Drawing, *models.Widget, error) {
	request := &boards.Request{Origin: "render"}
	card, err := boards.Find(r, may, request, widget, board.ULID, false)
	if err != nil {
		return nil, nil, err
	}
	drawing, err := card.Draw(r, request)

	return drawing, card.Widget, err
}

// StoreNotice tells the person, and nobody else, when a number passes a limit.
func StoreNotice(r *web.Request) *web.Response {
	board, may, err := readable(r)
	if err != nil {
		return web.Fail(err)
	}

	return saveNotice(r, may, board, &models.WidgetAlert{
		DashboardID: &board.ID, Aggregation: string(insight.First), CooldownMinutes: 1440, Enabled: true, CreatedBy: tenant.Author(r),
	}, "required")
}

func UpdateNotice(r *web.Request) *web.Response {
	board, may, err := readable(r)
	if err != nil {
		return web.Fail(err)
	}
	row, err := ownAlerts(r, board).WhereEq("ulid", r.PathValue("alert")).First(r)
	if err != nil {
		return web.Fail(err)
	}

	return saveNotice(r, may, board, &row, "sometimes")
}

func saveNotice(r *web.Request, may *permissions.Permissions, board *models.Dashboard, row *models.WidgetAlert, presence string) *web.Response {
	fields := append(condition(presence),
		input.F("cooldownMinutes", "sometimes|integer|between:60,10080"),
		input.F("enabled", "sometimes|boolean"))
	if row.ID == 0 {
		fields = append(fields, input.F("widget", "required|string|max:26"))
	}
	data, err := read(r, fields...)
	if err != nil {
		return web.Fail(err)
	}
	card := &models.Widget{ULID: data.String("widget")}
	if row.ID != 0 {
		cards, err := cardsOf(r, []models.WidgetAlert{*row})
		if err == nil && cards[row.WidgetID] == nil {
			err = api.NotFound()
		}
		if err != nil {
			return web.Fail(err)
		}
		card = cards[row.WidgetID]
	}
	before := deliveries.RuleOf(row)
	if err := changeRule(data, row); err != nil {
		return web.Fail(err)
	}
	if minutes := data.IntOrNil("cooldownMinutes"); minutes != nil {
		row.CooldownMinutes = *minutes
	}
	if data.Has("enabled") {
		row.Enabled = data.Bool("enabled")
	}
	rule := deliveries.RuleOf(row)
	if row.ID == 0 || rule != before {
		drawing, w, err := drawn(r, may, board, card.ULID)
		if err != nil {
			return web.Fail(err)
		}
		if err := shows(drawing, rule); err != nil {
			return web.Fail(err)
		}
		card, row.WidgetID = w, w.ID
		row.LastValue, row.LastValueScopeHash, row.LastTriggeredAt, row.LastState = nil, nil, nil, nil
	}
	if row.CustomerID, err = openCustomer(r, board); err != nil {
		return web.Fail(err)
	}
	row.Recipients.V = []string{}
	row.RunAsUserID, row.ExecutionBound, row.Personal, row.LastEvaluation = tenant.Author(r), true, true, nil
	if row.Customers.V, err = deliveries.SubscriptionIsOf(r, board); err != nil {
		return web.Fail(err)
	}
	created := row.ID == 0
	err = db.Transaction(r, func(ctx context.Context) error {
		if err := room(r.WithContext(ctx), row.ID, of(r.WithContext(ctx), tenant.Query[models.WidgetAlert](ctx))); err != nil {
			return err
		}

		return saveRow(ctx, row, row.ID)
	})
	if err != nil {
		return web.Fail(err)
	}
	if created {
		return api.Created(presentOwn(row, card))
	}

	return api.OK(presentOwn(row, card))
}

// shows refuses a number that the card does not show to the person, in the same words whether the
// data has it or not.
func shows(drawing *boards.Drawing, rule insight.Rule) error {
	known := insight.Metrics(drawing.Block)
	switch rule.Aggregation {
	case insight.Rows, insight.Goal:
		return nil
	case insight.AgeHours:
		known = insight.Dates(drawing.Block)
	}
	if slices.Contains(known, rule.Metric) {
		return nil
	}
	failures := &ordered.Map{}
	failures.Set("metricPath", []any{"in"})

	return api.Invalid(failures)
}

func DestroyNotice(r *web.Request) *web.Response {
	board, _, err := readable(r)
	if err != nil {
		return web.Fail(err)
	}
	gone, err := ownAlerts(r, board).WhereEq("ulid", r.PathValue("alert")).Delete(r)
	if err == nil && gone == 0 {
		err = api.NotFound()
	}
	if err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}
