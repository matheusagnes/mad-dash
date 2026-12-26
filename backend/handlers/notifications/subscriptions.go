package notifications

import (
	"context"
	"net/http"
	"slices"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/web"

	"app/api"
	"app/boards"
	"app/content"
	"app/customers"
	"app/deliveries"
	"app/engine/dashboard"
	"app/engine/ordered"
	"app/engine/schedule"
	"app/engine/sheet"
	"app/input"
	"app/models"
	"app/outside"
	"app/permissions"
	"app/prints"
	"app/tenant"
)

var formats = []sheet.Format{sheet.CSV, sheet.XLSX, sheet.PDF}

type subscription struct {
	ULID              string                  `json:"ulid"`
	Mode              string                  `json:"mode"`
	Insight           models.InsightOptions   `json:"insight"`
	Recipients        []string                `json:"recipients"`
	Groups            []string                `json:"groups"`
	Channels          []string                `json:"channels"`
	Attachments       []string                `json:"attachments"`
	Filters           map[string]string       `json:"filters"`
	Charts            bool                    `json:"charts"`
	OnlyWithRows      bool                    `json:"onlyWithRows"`
	Subject           *string                 `json:"subject"`
	ReplyTo           *string                 `json:"replyTo"`
	Summary           *string                 `json:"summary"`
	ScheduleKind      string                  `json:"scheduleKind"`
	Hour              int64                   `json:"hour"`
	Weekday           *int64                  `json:"weekday"`
	Monthday          *int64                  `json:"monthday"`
	Timezone          string                  `json:"timezone"`
	Customer          *customers.Name         `json:"customer,omitzero"` // whose databases it reads
	Enabled           bool                    `json:"enabled"`
	NeedsAccessReview bool                    `json:"needsAccessReview"` // whoever saved it can no longer have it sent
	LastSentAt        *string                 `json:"lastSentAt"`
	Delivery          *models.DeliveryOutcome `json:"delivery"`
	NextRunAt         *string                 `json:"nextRunAt"`
	CreatedAt         *string                 `json:"createdAt"`
	UpdatedAt         *string                 `json:"updatedAt"`
}

func presentSubscriptions(ctx context.Context, board *models.Dashboard, rows ...models.DashboardSubscription) ([]subscription, error) {
	var ids, people []int64
	for i := range rows {
		ids = append(ids, rows[i].ID)
		if user := rows[i].RunAsUserID; user != nil {
			people = append(people, *user)
		}
	}
	sentTo, err := ofSubscriptions.of(ctx, ids...)
	if err != nil {
		return nil, err
	}
	owners, err := deliveries.Owners(ctx, people)
	if err != nil {
		return nil, err
	}
	guard, err := deliveries.GuardOf(ctx)
	if err != nil {
		return nil, err
	}
	closed, err := guard.Subscription(ctx, board)
	if err != nil {
		return nil, err
	}
	of := make([]*int64, len(rows))
	for i := range rows {
		of[i] = rows[i].CustomerID
	}
	names, err := customers.Names(ctx, of)
	if err != nil {
		return nil, err
	}
	shown := make([]subscription, len(rows))
	for i := range rows {
		row := &rows[i]
		to := sentTo[row.ID]
		next, err := deliveries.ScheduleOf(row).Next(date.Now(ctx))
		if err != nil {
			return nil, err
		}
		shown[i] = subscription{
			ULID: row.ULID, Mode: row.Mode, Insight: insightOf(row),
			Recipients: append([]string{}, row.Recipients.V...), Groups: to.groupULIDs(), Channels: to.channelULIDs(), Attachments: attachmentsOf(row),
			Filters: filtersOf(row), Charts: row.Charts, OnlyWithRows: row.OnlyWithRows, Subject: row.Subject, ReplyTo: row.ReplyTo, Summary: row.Summary,
			ScheduleKind: row.ScheduleKind, Hour: row.Hour, Weekday: row.Weekday, Monthday: row.Monthday, Timezone: row.Timezone,
			Enabled: row.Enabled, NeedsAccessReview: orphan(owners, row.RunAsUserID, row.ExecutionBound),
			LastSentAt: api.Time(row.LastSentAt), Delivery: deliveries.ShowSubscription(ctx, closed, row), NextRunAt: api.Time(&next),
			CreatedAt: api.Time(&row.CreatedAt), UpdatedAt: api.Time(&row.UpdatedAt),
		}
		if row.CustomerID != nil {
			shown[i].Customer = names[*row.CustomerID]
		}
	}

	return shown, nil
}

func insightOf(row *models.DashboardSubscription) models.InsightOptions {
	if row.Insight == nil {
		return models.InsightOptions{Drill: true}
	}

	return row.Insight.V
}

func attachmentsOf(row *models.DashboardSubscription) []string {
	if row.Attachments == nil {
		return []string{}
	}

	return append([]string{}, row.Attachments.V...)
}

func filtersOf(row *models.DashboardSubscription) map[string]string {
	if row.Filters == nil {
		return nil // which is {} for who reads it
	}

	return row.Filters.V
}

func IndexSubscriptions(r *web.Request) *web.Response {
	board, _, err := findDashboard(r)
	if err != nil {
		return web.Fail(err)
	}
	rows, err := tenant.Readable(r, customers.Known(r, tenant.Query[models.DashboardSubscription](r).WhereEq("personal", false).WhereEq("dashboard_id", board.ID)).OrderByDesc("created_at").OrderByDesc("id"))
	if err != nil {
		return web.Fail(err)
	}
	shown, err := presentSubscriptions(r, board, rows...)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown)
}

func StoreSubscription(r *web.Request) *web.Response {
	board, err := editableDashboard(r)
	if err != nil {
		return web.Fail(err)
	}
	row := models.DashboardSubscription{
		DashboardID: board.ID, Mode: "digest", Charts: true, Insight: &db.JSON[models.InsightOptions]{V: models.InsightOptions{Drill: true}},
		Attachments: &db.JSON[[]string]{V: []string{}}, Timezone: "UTC", Enabled: true, CreatedBy: tenant.Author(r),
	}

	return saveSubscription(r, board, &row, destinations{}, "required", api.Created)
}

func UpdateSubscription(r *web.Request) *web.Response {
	board, row, err := findSubscription(r)
	if err != nil {
		return web.Fail(err)
	}
	sentTo, err := ofSubscriptions.of(r, row.ID)
	if err != nil {
		return web.Fail(err)
	}
	to := sentTo[row.ID]
	to.recipients = row.Recipients.V

	return saveSubscription(r, board, row, to, "sometimes", api.OK)
}

// SendSubscription sends it now, with everything as the schedule would.
func SendSubscription(r *web.Request) *web.Response {
	board, row, err := findSubscription(r)
	if err != nil {
		return web.Fail(err)
	}
	if _, err := queue.Dispatch(r, deliveries.SendSubscription{SubscriptionID: row.ID, Now: true}); err != nil {
		return web.Fail(err)
	}
	again, err := tenant.Query[models.DashboardSubscription](r).WhereEq("id", row.ID).First(r)
	if err != nil {
		return web.Fail(err)
	}
	shown, err := presentSubscriptions(r, board, again)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown[0]).WithStatus(http.StatusAccepted)
}

// PreviewSummary writes the summary of a subscription as it would go now, and tells which
// numbers it may have. Nothing is stored or sent.
func PreviewSummary(r *web.Request) *web.Response {
	board, err := editableDashboard(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := read(r, summaryField, input.F("filters", "sometimes|nullable|array"), input.F("filters.*", "present|nullable|string|max:1000"),
		input.F(customers.Field, "sometimes|nullable|string|max:26"))
	if err != nil {
		return web.Fail(err)
	}
	row := models.DashboardSubscription{DashboardID: board.ID, RunAsUserID: tenant.Author(r), ExecutionBound: true, Summary: data.StringOrNil("summary")}
	if data.Has("filters") {
		if err := filter(r, board, &row, data); err != nil {
			return web.Fail(err)
		}
	}
	if row.CustomerID, err = reader(r, data, nil, board.CollectionID); err != nil {
		return web.Fail(err)
	}
	if row.Customers.V, err = deliveries.SubscriptionIsOf(r, board); err != nil {
		return web.Fail(err)
	}
	said, err := deliveries.SummaryOf(r, &row)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(said)
}

func DestroySubscription(r *web.Request) *web.Response {
	_, row, err := findSubscription(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := model.Update(r, row, db.Values{"deleted_at": date.Now(r), "deleted_by": tenant.UserID(r)}); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// saveSubscription makes whoever saves it the one whose access it is sent with.
func saveSubscription(r *web.Request, board *models.Dashboard, row *models.DashboardSubscription, to destinations, presence string, answer func(any) *web.Response) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, slices.Concat(destinationFields(r), scheduleFields(data, presence), []input.Field{
		input.F(customers.Field, "sometimes|nullable|string|max:26"),
		input.F("attachments", "sometimes|array|max:3"),
		input.F("attachments.*", "required|string", oneOf(formats)),
		input.F("mode", "sometimes|string", input.In("digest", "insight")),
		input.F("insight", "sometimes|array"),
		input.F("insight.drill", "sometimes|boolean"),
		input.F("enabled", "sometimes|boolean"),
		input.F("filters", "sometimes|nullable|array"),
		input.F("filters.*", "present|nullable|string|max:1000"),
		input.F("charts", "sometimes|boolean"),
		input.F("onlyWithRows", "sometimes|boolean"),
		input.F("subject", "sometimes|nullable|string|max:200"),
		input.F("replyTo", "sometimes|nullable|email:rfc|max:255"),
		summaryField,
	})...)
	if err != nil {
		return web.Fail(err)
	}
	if err := to.change(r, data, "A subscription"); err != nil {
		return web.Fail(err)
	}
	row.Recipients.V = to.recipients
	if err := attachAll(r, data, row); err != nil {
		return web.Fail(err)
	}
	if data.Has("filters") {
		if err := filter(r, board, row, data); err != nil {
			return web.Fail(err)
		}
	}
	if row.CustomerID, err = reader(r, data, row.CustomerID, board.CollectionID); err != nil {
		return web.Fail(err)
	}
	if data.Has("charts") {
		row.Charts = data.Bool("charts")
	}
	if data.Has("onlyWithRows") {
		row.OnlyWithRows = data.Bool("onlyWithRows")
	}
	if data.Has("subject") {
		row.Subject = data.StringOrNil("subject")
	}
	if data.Has("replyTo") {
		row.ReplyTo = data.StringOrNil("replyTo")
	}
	if data.Has("summary") {
		row.Summary = data.StringOrNil("summary")
	}
	if data.Has("mode") {
		row.Mode = data.String("mode")
	}
	if data.Has("insight") {
		row.Insight = &db.JSON[models.InsightOptions]{V: models.InsightOptions{Drill: !data.Has("insight.drill") || data.Bool("insight.drill")}}
	}
	if data.Has("enabled") {
		row.Enabled = data.Bool("enabled")
	}
	if err := timetableOf(row).follow(data); err != nil {
		return web.Fail(err)
	}
	if board.PublishedVersionID != nil {
		document, err := outside.Published(r, board)
		if err == nil {
			err = document.MayGoOut(r)
		}
		if err != nil {
			return web.Fail(err)
		}
	}
	row.RunAsUserID, row.ExecutionBound, row.LastDelivery = tenant.Author(r), true, nil
	if row.Customers.V, err = deliveries.SubscriptionIsOf(r, board); err != nil {
		return web.Fail(err)
	}
	err = db.Transaction(r, func(ctx context.Context) error {
		if err := saveRow(ctx, row, row.ID); err != nil {
			return err
		}

		return ofSubscriptions.store(ctx, row.ID, to)
	})
	if err != nil {
		return web.Fail(err)
	}
	shown, err := presentSubscriptions(r, board, *row)
	if err != nil {
		return web.Fail(err)
	}

	return answer(shown[0])
}

// attachAll chooses the files that go with a dashboard.
func attachAll(ctx context.Context, data input.Data, row *models.DashboardSubscription) error {
	if !data.Has("attachments") {
		return nil
	}
	chosen, err := attach(ctx, data, formats)
	if err != nil {
		return err
	}
	row.Attachments = &db.JSON[[]string]{V: chosen}
	if slices.Contains(chosen, string(sheet.PDF)) && prints.Missing(ctx) {
		return prints.NoPDF()
	}

	return nil
}

// reader is the customer that a delivery is for after a request that may say it.
func reader(ctx context.Context, data input.Data, now, place *int64) (*int64, error) {
	if !data.Has(customers.Field) {
		return now, nil
	}
	chosen, err := customers.Reader(ctx, data.String(customers.Field), place)
	if err != nil || chosen == nil {
		return nil, err
	}

	return &chosen.ID, nil
}

// filter keeps the values of a subscription, for filters that its dashboard has.
func filter(ctx context.Context, board *models.Dashboard, row *models.DashboardSubscription, data input.Data) error {
	sent, _ := data.Get("filters")
	chosen, _ := sent.(*ordered.Map)
	row.Filters = nil
	if chosen == nil || chosen.Len() == 0 {
		return nil
	}
	may, err := permissions.Of(ctx)
	if err != nil {
		return err
	}
	document, err := boards.Open(ctx, may, board, false)
	if err != nil {
		return err
	}
	values, failures := map[string]string{}, &ordered.Map{}
	for key, value := range chosen.All() {
		if !slices.ContainsFunc(document.Filters, func(f dashboard.Filter) bool { return f.Key == key }) {
			failures.Set("filters."+key, []any{"in"})
		}
		values[key], _ = value.(string) // nothing is for all of them, whatever the filter starts with
	}
	if failures.Len() > 0 {
		return api.Invalid(failures)
	}
	row.Filters = &db.JSON[map[string]string]{V: values}

	return nil
}

// timetable is where a row keeps when it is sent.
type timetable struct {
	kind              *string
	hour              *int64
	weekday, monthday **int64
	timezone          *string
	schedule          func() schedule.Schedule
}

func timetableOf(row *models.DashboardSubscription) timetable {
	return timetable{&row.ScheduleKind, &row.Hour, &row.Weekday, &row.Monthday, &row.Timezone, func() schedule.Schedule { return deliveries.ScheduleOf(row) }}
}

// scheduleFields are the ones of a timetable. No hour is needed for what is sent in all of them.
func scheduleFields(sent input.Data, presence string) []input.Field {
	hour := presence
	if sent.String("scheduleKind") == string(schedule.Hourly) {
		hour = "sometimes"
	}

	return []input.Field{
		input.F("scheduleKind", presence+"|string", oneOf([]schedule.Kind{schedule.Hourly, schedule.Daily, schedule.Weekly, schedule.Monthly})),
		input.F("hour", hour+"|integer|between:0,23"),
		input.F("weekday", "sometimes|nullable|integer|between:0,6"),
		input.F("monthday", "sometimes|nullable|integer|between:1,31"),
		input.F("timezone", "sometimes|string|max:64"),
	}
}

// follow changes when it is sent. A day that the kind does not use is forgotten.
func (t timetable) follow(data input.Data) error {
	if data.Has("scheduleKind") {
		*t.kind = data.String("scheduleKind")
	}
	if hour := data.IntOrNil("hour"); hour != nil {
		*t.hour = *hour
	}
	if data.Has("weekday") {
		*t.weekday = data.IntOrNil("weekday")
	}
	if data.Has("monthday") {
		*t.monthday = data.IntOrNil("monthday")
	}
	if data.Has("timezone") {
		*t.timezone = data.String("timezone")
	}
	when := t.schedule()
	if err := when.Check(); err != nil {
		return unfollowed(err, "")
	}
	if when.Weekday == nil {
		*t.weekday = nil
	}
	if when.Monthday == nil {
		*t.monthday = nil
	}

	return nil
}

func findDashboard(r *web.Request) (*models.Dashboard, *permissions.Permissions, error) {
	may, err := permissions.Of(r)
	if err != nil {
		return nil, nil, err
	}
	board, err := content.Find[models.Dashboard](r, may, r.PathValue("dashboard"))

	return board, may, err
}

func editableDashboard(r *web.Request) (*models.Dashboard, error) {
	board, may, err := findDashboard(r)
	if err != nil {
		return nil, err
	}

	return board, may.MustEditContent(permissions.Place{Collection: board.CollectionID})
}

func findSubscription(r *web.Request) (*models.Dashboard, *models.DashboardSubscription, error) {
	board, err := editableDashboard(r)
	if err != nil {
		return nil, nil, err
	}
	found, err := customers.Known(r, tenant.Query[models.DashboardSubscription](r)).WhereEq("personal", false).WhereEq("dashboard_id", board.ID).WhereEq("ulid", r.PathValue("subscription")).First(r)

	return board, &found, err
}
