package notifications

import (
	"context"
	"math"
	"reflect"
	"strconv"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/boards"
	"app/content"
	"app/customers"
	"app/deliveries"
	"app/engine/dashboard"
	"app/engine/insight"
	"app/engine/ordered"
	"app/input"
	"app/models"
	"app/permissions"
	"app/tenant"
)

type alert struct {
	ULID              string                  `json:"ulid"`
	MetricPath        string                  `json:"metricPath"`
	Operator          string                  `json:"operator"`
	Threshold         float64                 `json:"threshold"`
	Aggregation       string                  `json:"aggregation"`
	Recipients        []string                `json:"recipients"`
	Channels          []string                `json:"channels"`
	CooldownMinutes   int64                   `json:"cooldownMinutes"`
	Enabled           bool                    `json:"enabled"`
	NeedsAccessReview bool                    `json:"needsAccessReview"` // whoever saved it can no longer have it sent
	LastTriggeredAt   *string                 `json:"lastTriggeredAt"`
	Evaluation        *models.DeliveryOutcome `json:"evaluation"`
	LastValue         *float64                `json:"lastValue"`
	Customer          *customers.Name         `json:"customer,omitzero"` // whose databases it reads
	CreatedAt         *string                 `json:"createdAt"`
	UpdatedAt         *string                 `json:"updatedAt"`
}

func presentAlerts(ctx context.Context, w *models.Widget, rows ...models.WidgetAlert) ([]alert, error) {
	var ids, people []int64
	for i := range rows {
		ids = append(ids, rows[i].ID)
		if user := rows[i].RunAsUserID; user != nil {
			people = append(people, *user)
		}
	}
	channels, err := alertChannels.of(ctx, ids...)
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
	of := make([]*int64, len(rows))
	for i := range rows {
		of[i] = rows[i].CustomerID
	}
	names, err := customers.Names(ctx, of)
	if err != nil {
		return nil, err
	}
	shown := make([]alert, len(rows))
	for i := range rows {
		row := &rows[i]
		to := destinations{channels: channels[row.ID]}
		how := deliveries.ShowAlert(ctx, guard.Alert(w), row)
		shown[i] = alert{
			ULID: row.ULID, MetricPath: row.MetricPath, Operator: row.Operator, Threshold: row.Threshold, Aggregation: row.Aggregation,
			Recipients: append([]string{}, row.Recipients.V...), Channels: to.ulids(),
			CooldownMinutes: row.CooldownMinutes, Enabled: row.Enabled, NeedsAccessReview: orphan(owners, row.RunAsUserID, row.ExecutionBound),
			Evaluation: how.State, CreatedAt: api.Time(&row.CreatedAt), UpdatedAt: api.Time(&row.UpdatedAt),
		}
		if row.CustomerID != nil {
			shown[i].Customer = names[*row.CustomerID]
		}
		if how.Reading {
			shown[i].LastTriggeredAt, shown[i].LastValue = api.Time(row.LastTriggeredAt), row.LastValue
		}
	}

	return shown, nil
}

func orphan(owners map[int64]*models.Membership, user *int64, bound bool) bool {
	return !bound || user == nil || owners[*user] == nil
}

func IndexAlerts(r *web.Request) *web.Response {
	w, _, err := findWidget(r)
	if err != nil {
		return web.Fail(err)
	}
	rows, err := tenant.Readable(r, customers.Known(r, tenant.Query[models.WidgetAlert](r).WhereEq("widget_id", w.ID)).OrderByDesc("created_at").OrderByDesc("id"))
	if err != nil {
		return web.Fail(err)
	}
	shown, err := presentAlerts(r, w, rows...)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown)
}

func StoreAlert(r *web.Request) *web.Response {
	w, err := editableWidget(r)
	if err != nil {
		return web.Fail(err)
	}
	row := models.WidgetAlert{WidgetID: w.ID, Aggregation: string(insight.First), CooldownMinutes: 60, Enabled: true, CreatedBy: tenant.Author(r)}

	return saveAlert(r, w, &row, destinations{}, "required", api.Created)
}

func UpdateAlert(r *web.Request) *web.Response {
	row, w, err := findAlert(r)
	if err != nil {
		return web.Fail(err)
	}
	channels, err := alertChannels.of(r, row.ID)
	if err != nil {
		return web.Fail(err)
	}

	return saveAlert(r, w, row, destinations{row.Recipients.V, channels[row.ID]}, "sometimes", api.OK)
}

func DestroyAlert(r *web.Request) *web.Response {
	row, _, err := findAlert(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := model.Update(r, row, db.Values{"deleted_at": date.Now(r), "deleted_by": tenant.UserID(r)}); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// saveAlert makes whoever saves it the one whose access it is sent with.
func saveAlert(r *web.Request, w *models.Widget, row *models.WidgetAlert, to destinations, presence string, answer func(any) *web.Response) *web.Response {
	data, err := read(r, append(condition(presence),
		append(destinationFields(r),
			input.F("cooldownMinutes", "sometimes|integer|between:0,10080"), // zero is for every time it is looked at
			input.F("enabled", "sometimes|boolean"),
			input.F(customers.Field, "sometimes|nullable|string|max:26"),
		)...)...)
	if err != nil {
		return web.Fail(err)
	}
	w, err := tenant.Query[models.Widget](r).WhereEq("id", row.WidgetID).First(r)
	if err != nil {
		return web.Fail(err)
	}
	before, of := deliveries.RuleOf(row), row.CustomerID
	if row.CustomerID, err = reader(r, data, of, w.CollectionID); err != nil {
		return web.Fail(err)
	}
	if err := changeRule(data, row); err != nil {
		return web.Fail(err)
	}
	if err := to.change(r, data, "An alert"); err != nil {
		return web.Fail(err)
	}
	row.Recipients.V = to.recipients
	if minutes := data.IntOrNil("cooldownMinutes"); minutes != nil {
		row.CooldownMinutes = *minutes
	}
	if data.Has("enabled") {
		row.Enabled = data.Bool("enabled")
	}
	if deliveries.RuleOf(row) != before || !reflect.DeepEqual(row.CustomerID, of) {
		// They are of the other condition, or of another customer: a percentage would be read as a value.
		row.LastValue, row.LastValueScopeHash, row.LastTriggeredAt, row.LastState = nil, nil, nil, nil
	}
	if err := mayBeAbout(r, w); err != nil {
		return web.Fail(err)
	}
	row.RunAsUserID, row.ExecutionBound, row.LastEvaluation = tenant.Author(r), true, nil
	if row.Customers.V, err = deliveries.AlertIsOf(r, w); err != nil {
		return web.Fail(err)
	}
	err = db.Transaction(r, func(ctx context.Context) error {
		if err := saveRow(ctx, row, row.ID); err != nil {
			return err
		}

		return alertChannels.store(ctx, row.ID, to.channels)
	})
	if err != nil {
		return web.Fail(err)
	}
	shown, err := presentAlerts(r, w, *row)
	if err != nil {
		return web.Fail(err)
	}

	return answer(shown[0])
}

// mayBeAbout says why an alert about the card would never be sent. One that cannot be read now may
// be corrected later.
func mayBeAbout(ctx context.Context, w *models.Widget) error {
	customer, err := customers.Of(ctx, w.CollectionID)
	if err != nil {
		return err
	}
	card, err := boards.Live(ctx, w)
	if err != nil {
		return nil
	}

	return card.MayGoTo(ctx, customer)
}

func saveRow[M any, P interface {
	*M
	SetOrganization(id int64)
}](ctx context.Context, row P, id int64) error {
	if id == 0 {
		return tenant.Create[M](ctx, row)
	}

	return model.Save(ctx, (*M)(row))
}

// condition has the fields of what an alert waits for.
func condition(presence string) []input.Field {
	aggregation := presence
	if presence == "required" {
		aggregation = "sometimes"
	}

	return []input.Field{
		input.F("metricPath", presence+"|string|max:255"),
		input.F("operator", presence+"|string", oneOf(insight.Operators)),
		input.F("threshold", presence+"|numeric", input.Rule{Name: "finite", Check: func(_ context.Context, value any) (bool, error) {
			number, err := strconv.ParseFloat(input.Text(value), 64)

			// What is not a number is told by the rule before.
			return math.Abs(number) < deliveries.LargestNumber || err != nil && number == 0, nil
		}}),
		input.F("aggregation", aggregation+"|string", oneOf(insight.Aggregations)),
	}
}

func oneOf[T ~string](values []T) input.Rule {
	names := make([]string, len(values))
	for i, value := range values {
		names[i] = string(value)
	}

	return input.In(names...)
}

func changeRule(data input.Data, row *models.WidgetAlert) error {
	if data.Has("metricPath") {
		row.MetricPath = data.String("metricPath")
	}
	if data.Has("operator") {
		row.Operator = data.String("operator")
	}
	if data.Has("aggregation") {
		row.Aggregation = data.String("aggregation")
	}
	if value, sent := data.Get("threshold"); sent {
		var err error
		if row.Threshold, err = strconv.ParseFloat(input.Text(value), 64); err != nil {
			return err
		}
	}
	switch row.Aggregation {
	case string(insight.Rows):
		row.MetricPath = string(insight.Rows)
	case string(insight.Goal):
		row.MetricPath, row.Operator, row.Threshold = string(insight.Goal), string(insight.Equal), 0
	}
	if (row.Aggregation == string(insight.AgeHours) || row.Aggregation == string(insight.Rows)) && row.Threshold < 0 {
		failures := &ordered.Map{}
		failures.Set("threshold", []any{"min:0"})

		return api.Invalid(failures)
	}

	return nil
}

// PreviewAlert tells which numbers a widget has to wait for, or what a condition would give
// now. Nothing is stored and nobody is told.
func PreviewAlert(r *web.Request) *web.Response {
	w, err := editableWidget(r)
	if err != nil {
		return web.Fail(err)
	}
	sent, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	asked := sent.Has("metricPath") || sent.Has("aggregation") || sent.Has("operator") || sent.Has("threshold")
	var row models.WidgetAlert
	if asked {
		fields := condition("required")
		fields = append(fields[:1], append([]input.Field{input.F("aggregation", "required", oneOf(insight.Aggregations))}, fields[1:3]...)...)
		data, err := sent.Validate(r, fields...)
		if err != nil {
			return web.Fail(err)
		}
		if err := changeRule(data, &row); err != nil {
			return web.Fail(err)
		}
	}

	card, err := boards.Live(r, w)
	if err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	if !card.Sees(may) {
		return web.Fail(boards.ErrFeed)
	}
	customer, err := customers.Reader(r, sent.String(customers.Field), w.CollectionID)
	if err != nil {
		return web.Fail(err)
	}
	ctx := r.Context()
	if customer != nil {
		ctx = tenant.WithDatabaseOf(ctx, customer.ID)
	}
	drawing, err := card.Draw(ctx, &boards.Request{
		Access: dashboard.Access{Studio: true}, Origin: "render",
		Fresh: asked, Live: row.Aggregation == string(insight.AgeHours),
	})
	if err != nil {
		return web.Fail(err)
	}
	zone, err := tenant.Organization(r).Clock()
	if err != nil {
		return web.Fail(err)
	}
	now := date.Now(r).In(zone)
	shown := struct {
		Metrics        []string `json:"metrics"`
		DateMetrics    []string `json:"dateMetrics"`
		Status         string   `json:"status"` // metrics, ready or unavailable
		EvaluatedAt    *string  `json:"evaluatedAt"`
		GeneratedAt    *string  `json:"generatedAt"`
		MaterializedAt *string  `json:"materializedAt"`
		Truncated      bool     `json:"truncated"`
		// PerCustomer: each customer has its own numbers, so somebody chooses whose.
		PerCustomer bool `json:"perCustomer,omitzero"`
		*insight.Reading
		ConditionMet *bool  `json:"conditionMet,omitzero"`
		Reason       string `json:"reason,omitzero"`
	}{
		Metrics: append([]string{}, insight.Metrics(drawing.Block)...), DateMetrics: append([]string{}, insight.Dates(drawing.Block)...),
		PerCustomer: card.Source.PerCustomer && tenant.IsStaff(r),
		Status:      "metrics", EvaluatedAt: api.Time(&now), GeneratedAt: drawing.Meta.GeneratedAt, Truncated: drawing.Meta.Truncated,
	}
	if drawing.Meta.Prepared != nil {
		shown.MaterializedAt = drawing.Meta.MaterializedAt
	}
	if !asked {
		return api.OK(shown)
	}
	reading, met, err := deliveries.RuleOf(&row).Evaluate(drawing.Answer(), now)
	switch reason := insight.Reason(err); {
	case reason != "":
		shown.Status, shown.Reason = "unavailable", reason
	case err != nil:
		return web.Fail(err)
	default:
		shown.Status, shown.Reading, shown.ConditionMet = "ready", &reading, &met
	}

	return api.OK(shown)
}

func findWidget(r *web.Request) (*models.Widget, *permissions.Permissions, error) {
	may, err := permissions.Of(r)
	if err != nil {
		return nil, nil, err
	}
	w, err := content.Find[models.Widget](r, may, r.PathValue("widget"))

	return w, may, err
}

func editableWidget(r *web.Request) (*models.Widget, error) {
	w, may, err := findWidget(r)
	if err != nil {
		return nil, err
	}

	return w, may.MustEditContent(permissions.Place{Collection: w.CollectionID, Source: &w.DataSourceID})
}

func findAlert(r *web.Request) (*models.WidgetAlert, *models.Widget, error) {
	w, err := editableWidget(r)
	if err != nil {
		return nil, nil, err
	}
	found, err := customers.Known(r, tenant.Query[models.WidgetAlert](r)).WhereEq("widget_id", w.ID).WhereEq("ulid", r.PathValue("alert")).First(r)

	return &found, w, err
}
