package notifications

import (
	"context"
	"net/http"
	"reflect"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/boards"
	"app/connectors"
	"app/customers"
	"app/deliveries"
	"app/engine/connector"
	"app/engine/ordered"
	"app/engine/schedule"
	"app/input"
	"app/models"
	"app/permissions"
	"app/tenant"
)

type outlet struct {
	ULID      string `json:"ulid"`
	Name      string `json:"name"`
	Connector string `json:"connector"`
	Service   string `json:"service"` // its title
	// Connection is nil for who may not know of it.
	Connection        *through                `json:"connection"`
	Table             *string                 `json:"table"` // of BigQuery
	URL               *string                 `json:"url"`   // where the rows are, after the first time
	ScheduleKind      string                  `json:"scheduleKind"`
	Hour              int64                   `json:"hour"`
	Weekday           *int64                  `json:"weekday"`
	Monthday          *int64                  `json:"monthday"`
	Timezone          string                  `json:"timezone"`
	Enabled           bool                    `json:"enabled"`
	NeedsAccessReview bool                    `json:"needsAccessReview"` // whoever saved it can no longer have it sent
	Delivery          *models.DeliveryOutcome `json:"delivery"`
	LastSentAt        *string                 `json:"lastSentAt"`
	Rows              *int64                  `json:"rows"`
	Customer          *customers.Name         `json:"customer,omitzero"` // whose databases it reads
	CreatedAt         *string                 `json:"createdAt"`
	UpdatedAt         *string                 `json:"updatedAt"`
}

type through struct {
	ULID string `json:"ulid"`
	Name string `json:"name"`
}

func presentOutlets(ctx context.Context, w *models.Widget, rows ...models.WidgetOutlet) ([]outlet, error) {
	var people, used []int64
	of := make([]*int64, len(rows))
	for i := range rows {
		of[i], used = rows[i].CustomerID, append(used, rows[i].ConnectorConnectionID)
		if user := rows[i].RunAsUserID; user != nil {
			people = append(people, *user)
		}
	}
	owners, err := deliveries.Owners(ctx, people)
	if err != nil {
		return nil, err
	}
	guard, err := deliveries.GuardOf(ctx)
	if err != nil {
		return nil, err
	}
	names, err := customers.Names(ctx, of)
	if err != nil {
		return nil, err
	}
	all, err := tenant.Query[models.ConnectorConnection](ctx).WhereIn("id", used).Get(ctx)
	if err != nil {
		return nil, err
	}
	known, err := connectors.Connections(ctx).WhereIn("id", used).Pluck[int64](ctx, "id")
	if err != nil {
		return nil, err
	}
	connections, mine := map[int64]*models.ConnectorConnection{}, map[int64]bool{}
	for i := range all {
		connections[all[i].ID] = &all[i]
	}
	for _, id := range known {
		mine[id] = true
	}

	shown := make([]outlet, len(rows))
	for i := range rows {
		row, connection := &rows[i], connections[rows[i].ConnectorConnectionID]
		how := deliveries.ShowOutlet(ctx, guard.Card(w), row)
		shown[i] = outlet{
			ULID: row.ULID, Name: row.Name, Table: placed(row, "table"), URL: placed(row, connector.PlaceURL),
			ScheduleKind: row.ScheduleKind, Hour: row.Hour, Weekday: row.Weekday, Monthday: row.Monthday, Timezone: row.Timezone,
			Enabled: row.Enabled, NeedsAccessReview: orphan(owners, row.RunAsUserID, row.ExecutionBound), Delivery: how,
			LastSentAt: api.Time(row.LastSentAt), CreatedAt: api.Time(&row.CreatedAt), UpdatedAt: api.Time(&row.UpdatedAt),
		}
		if connection != nil {
			shown[i].Connector, shown[i].Service = connection.Connector, titleOf(connection)
			if mine[connection.ID] {
				shown[i].Connection = &through{connection.ULID, connection.Name}
			}
		}
		if row.CustomerID != nil {
			shown[i].Customer = names[*row.CustomerID]
		}
		if how != nil && how.Status == "accepted" {
			shown[i].Rows = row.Rows
		}
	}

	return shown, nil
}

func titleOf(connection *models.ConnectorConnection) string {
	if service := connector.Find(connection.Connector); service != nil {
		return service.Spec().Title
	}

	return connection.Connector
}

// note writes in the trail what is made of an outlet. It says which service, and not where in it
// nor with which account: whoever reads the trail may not know of them.
func note(ctx context.Context, action models.AuditAction, w *models.Widget, row *models.WidgetOutlet, details audit.Details, change func(context.Context) error) error {
	connection, err := tenant.Query[models.ConnectorConnection](ctx).WhereEq("id", row.ConnectorConnectionID).First(ctx)
	if err != nil {
		return err
	}
	details["service"] = titleOf(&connection)

	return audit.Change(ctx, action, audit.OfWidget(w), details, change)
}

// changesOf are the parts that differ, by the names that the trail has for them.
func changesOf(before, after *models.WidgetOutlet, startOver bool) []string {
	changed := []string{}
	for _, part := range []struct {
		name    string
		differs bool
	}{
		{"destination", startOver || before.ConnectorConnectionID != after.ConnectorConnectionID || before.Place.V["table"] != after.Place.V["table"]},
		{"runsAs", !reflect.DeepEqual(before.RunAsUserID, after.RunAsUserID)},
		{"enabled", before.Enabled != after.Enabled},
		{"schedule", !reflect.DeepEqual(deliveries.OutletSchedule(before), deliveries.OutletSchedule(after))},
		{"name", before.Name != after.Name},
		{"customer", !reflect.DeepEqual(before.CustomerID, after.CustomerID)},
	} {
		if part.differs {
			changed = append(changed, part.name)
		}
	}

	return changed
}

func placed(row *models.WidgetOutlet, what string) *string {
	if value := row.Place.V[what]; value != "" {
		return &value
	}

	return nil
}

func IndexOutlets(r *web.Request) *web.Response {
	w, err := editableWidget(r)
	if err != nil {
		return web.Fail(err)
	}
	rows, err := tenant.Readable(r, customers.Known(r, tenant.Query[models.WidgetOutlet](r).WhereEq("widget_id", w.ID)).OrderByDesc("created_at").OrderByDesc("id"))
	if err != nil {
		return web.Fail(err)
	}
	shown, err := presentOutlets(r, w, rows...)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown)
}

func StoreOutlet(r *web.Request) *web.Response {
	w, err := editableWidget(r)
	if err != nil {
		return web.Fail(err)
	}
	row := models.WidgetOutlet{
		WidgetID: w.ID, Timezone: "UTC", Enabled: true, CreatedBy: tenant.Author(r),
		Place: db.NewJSON(connector.Place{}), Types: db.NewJSON(map[string]connector.Type{}),
	}

	return saveOutlet(r, w, &row, "required", api.Created)
}

func UpdateOutlet(r *web.Request) *web.Response {
	row, w, err := findOutlet(r)
	if err != nil {
		return web.Fail(err)
	}

	return saveOutlet(r, w, row, "sometimes", api.OK)
}

// SendOutlet sends one now, whatever its schedule says.
func SendOutlet(r *web.Request) *web.Response {
	row, w, err := findOutlet(r)
	if err != nil {
		return web.Fail(err)
	}
	if _, err := queue.Dispatch(r, deliveries.SendOutlet{OutletID: row.ID, Now: true}); err != nil {
		return web.Fail(err)
	}
	again, err := tenant.Query[models.WidgetOutlet](r).WhereEq("id", row.ID).First(r)
	if err != nil {
		return web.Fail(err)
	}
	shown, err := presentOutlets(r, w, again)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown[0]).WithStatus(http.StatusAccepted)
}

// DestroyOutlet stops sending. What is at the service stays there: it is of the person.
func DestroyOutlet(r *web.Request) *web.Response {
	row, w, err := findOutlet(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := note(r, models.OutletDeleted, w, row, audit.Details{}, func(ctx context.Context) error { return model.Delete(ctx, row) }); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// saveOutlet makes whoever saves it the one whose access it is sent with.
func saveOutlet(r *web.Request, w *models.Widget, row *models.WidgetOutlet, presence string, answer func(any) *web.Response) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, append(scheduleFields(data, presence),
		input.F("connection", presence+"|string|max:26"),
		input.F("name", presence+"|string|max:120"),
		input.F("table", "sometimes|nullable|string|max:200"),
		input.F("startOver", "sometimes|boolean"), // in another place, and the one from before stays as it is
		input.F("enabled", "sometimes|boolean"),
		input.F(customers.Field, "sometimes|nullable|string|max:26"),
	)...)
	if err != nil {
		return web.Fail(err)
	}
	if row.ID != 0 && onlyStops(data) {
		// Any editor may stop one, also with an account that is not theirs.
		return stopOutlet(r, w, row, answer)
	}
	before := *row
	if err := permissions.MustDownload(r); err != nil {
		return web.Fail(err)
	}
	if err := mustHaveRows(r, w); err != nil {
		return web.Fail(err)
	}
	if err := direct(r, data, row); err != nil {
		return web.Fail(err)
	}
	if row.CustomerID, err = reader(r, data, row.CustomerID, w.CollectionID); err != nil {
		return web.Fail(err)
	}
	if data.Has("name") {
		row.Name = data.String("name")
	}
	if data.Has("enabled") {
		row.Enabled = data.Bool("enabled")
	}
	times := timetable{&row.ScheduleKind, &row.Hour, &row.Weekday, &row.Monthday, &row.Timezone, func() schedule.Schedule { return deliveries.OutletSchedule(row) }}
	if err := times.follow(data); err != nil {
		return web.Fail(err)
	}
	if err := mayBeAbout(r, w); err != nil {
		return web.Fail(err)
	}
	row.RunAsUserID, row.ExecutionBound, row.LastDelivery = tenant.Author(r), true, nil
	if row.Customers.V, err = deliveries.CardIsOf(r, w); err != nil {
		return web.Fail(err)
	}
	action, details := models.OutletCreated, audit.Details{"enabled": row.Enabled}
	if row.ID != 0 {
		action, details["changed"] = models.OutletChanged, changesOf(&before, row, data.Bool("startOver"))
	}
	if err := note(r, action, w, row, details, func(ctx context.Context) error { return saveRow(ctx, row, row.ID) }); err != nil {
		return web.Fail(err)
	}
	shown, err := presentOutlets(r, w, *row)
	if err != nil {
		return web.Fail(err)
	}

	return answer(shown[0])
}

func onlyStops(data input.Data) bool {
	return data.Has("enabled") && !data.Bool("enabled") &&
		!slices.ContainsFunc([]string{"scheduleKind", "hour", "weekday", "monthday", "timezone", "connection", "name", "table", "startOver", customers.Field}, data.Has)
}

func stopOutlet(ctx context.Context, w *models.Widget, row *models.WidgetOutlet, answer func(any) *web.Response) *web.Response {
	if row.Enabled {
		details := audit.Details{"enabled": false, "changed": []string{"enabled"}}
		stop := func(ctx context.Context) error { return model.Update(ctx, row, db.Values{"enabled": false}) }
		if err := note(ctx, models.OutletChanged, w, row, details, stop); err != nil {
			return web.Fail(err)
		}
	}
	shown, err := presentOutlets(ctx, w, *row)
	if err != nil {
		return web.Fail(err)
	}

	return answer(shown[0])
}

// direct says where the rows go. Whoever saves it has to have the connection: from then on it is
// their access that sends.
func direct(ctx context.Context, data input.Data, row *models.WidgetOutlet) error {
	connections := connectors.Connections(ctx)
	if data.Has("connection") {
		connections = connections.WhereEq("ulid", data.String("connection"))
	} else {
		connections = connections.WhereEq("id", row.ConnectorConnectionID)
	}
	connection, err := connections.First(ctx)
	if db.IsNotFound(err) {
		return broke("connection", "exists")
	}
	if err != nil {
		return err
	}
	service := connector.Find(connection.Connector)
	if _, takes := service.(connector.Destination); !takes {
		return broke("connection", "in")
	}
	table := row.Place.V["table"]
	if data.Has("table") {
		table = data.String("table")
	}
	if !slices.ContainsFunc(service.Spec().Options, func(f connector.Field) bool { return f.Name == "table" }) {
		table = ""
	} else if !connector.TableName(table) {
		return broke("table", "regex")
	}
	if connection.ID != row.ConnectorConnectionID || table != row.Place.V["table"] || data.Bool("startOver") {
		row.Place.V, row.Types.V = connector.Place{}, map[string]connector.Type{}
		if table != "" {
			row.Place.V["table"] = table
		}
	}
	row.ConnectorConnectionID = connection.ID

	return nil
}

func broke(field, rule string) error {
	failures := &ordered.Map{}
	failures.Set(field, []any{rule})

	return api.Invalid(failures)
}

// mustHaveRows refuses a card that is not a table. One that cannot be read now may be corrected
// later.
func mustHaveRows(ctx context.Context, w *models.Widget) error {
	card, err := boards.Live(ctx, w)
	if err != nil {
		return nil
	}

	return card.MustBeTable()
}

func findOutlet(r *web.Request) (*models.WidgetOutlet, *models.Widget, error) {
	w, err := editableWidget(r)
	if err != nil {
		return nil, nil, err
	}
	found, err := customers.Known(r, tenant.Query[models.WidgetOutlet](r)).WhereEq("widget_id", w.ID).WhereEq("ulid", r.PathValue("outlet")).First(r)

	return &found, w, err
}
