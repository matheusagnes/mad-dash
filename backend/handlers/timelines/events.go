package timelines

import (
	"context"
	"errors"
	"net/http"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/engine/timeline"
	"app/input"
	"app/models"
	"app/permissions"
	"app/services"
	"app/tenant"
	"app/timelines"
)

type event struct {
	ULID        string  `json:"ulid"`
	Timeline    named   `json:"timeline"`
	Title       string  `json:"title"`
	Description *string `json:"description"`
	Icon        *string `json:"icon"`
	Color       *string `json:"color"`
	AllDay      bool    `json:"allDay"`
	At          string  `json:"at"`    // on the clock of the organization
	AtUTC       *string `json:"atUtc"` // null for a whole day, which is not a moment
	// Number is what a card showed then, or how a goal ended. It is left out without one, and for
	// who may not see where it came from.
	Number    *Number `json:"number,omitzero"`
	CreatedAt *string `json:"createdAt"`
	UpdatedAt *string `json:"updatedAt"`
}

func IndexEvents(r *web.Request) *web.Response {
	data, may, err := read(r,
		input.F("timeline", "sometimes|nullable|string|max:26"),
		input.F("search", "sometimes|nullable|string|max:255"),
		input.F("perPage", "sometimes|integer|between:1,200"),
	)
	if err != nil {
		return web.Fail(err)
	}
	zone, err := tenant.Organization(r).Clock()
	if err != nil {
		return web.Fail(err)
	}
	query, err := timelines.Events(r, may)
	if err != nil {
		return web.Fail(err)
	}
	query = query.WhereContainsIf(data.String("search") != "", "title", data.String("search"))
	if ulid := data.String("timeline"); ulid != "" {
		query = query.WhereIn("timeline_id", tenant.Query[models.Timeline](r).WhereEq("ulid", ulid).Select("id"))
	}
	page, err := query.With("timeline").OrderByDesc("occurred_at").OrderByDesc("id").Paginate(r, r.Page(size(data, 50)))
	if err != nil {
		return web.Fail(err)
	}
	if err := timelines.Reveal(r, page.Items(), timelines.Member(may)); err != nil {
		return web.Fail(err)
	}
	shown := make([]event, len(page.Items()))
	for i := range page.Items() {
		shown[i] = describe(&page.Items()[i], zone)
	}

	return api.Page(page, shown)
}

func StoreEvent(r *web.Request) *web.Response {
	data, may, err := read(r, append(eventFields("required"), numberFields()...)...)
	if err != nil {
		return web.Fail(err)
	}
	t, err := findToEdit(r, may, r.PathValue("ulid"))
	if err != nil {
		return web.Fail(err)
	}
	e := models.TimelineEvent{TimelineID: t.ID, Timeline: t, CreatedBy: tenant.Author(r)}
	if err := take(r, may, data, &e); err != nil {
		return web.Fail(err)
	}

	return write(r, may, data, &e, api.Created, func(ctx context.Context) error { return tenant.Create(ctx, &e) })
}

func UpdateEvent(r *web.Request) *web.Response {
	data, may, err := read(r, append(eventFields("sometimes"), input.F("timeline", "sometimes|string|size:26"), input.F("widget", "sometimes|nullable|string"))...)
	if err != nil {
		return web.Fail(err)
	}
	e, err := findEvent(r, may)
	if err != nil {
		return web.Fail(err)
	}
	if data.Has("timeline") {
		if e.Timeline, err = findToEdit(r, may, data.String("timeline")); err != nil {
			return web.Fail(err)
		}
		e.TimelineID = e.Timeline.ID
		if err := mustKnow(r, may, e); err != nil { // others may read it there
			return web.Fail(err)
		}
		if e.CustomerID != nil {
			if _, err := timelines.Whose(r, e.Timeline, []int64{*e.CustomerID}); err != nil {
				return web.Fail(err)
			}
		}
	}
	if data.String("widget") != "" {
		return web.Fail(errNumber)
	}
	if data.Has("widget") { // and what it came from, which a goal that ended needs, stays
		e.Number, e.WidgetID, e.CustomerID = nil, nil, nil
	}

	return write(r, may, data, e, api.OK, func(ctx context.Context) error { return model.Save(ctx, e) })
}

func DestroyEvent(r *web.Request) *web.Response {
	_, may, err := read(r)
	if err != nil {
		return web.Fail(err)
	}
	e, err := findEvent(r, may)
	if err != nil {
		return web.Fail(err)
	}

	return store(r, func(ctx context.Context) error {
		return model.Update(ctx, e, db.Values{"deleted_at": date.Now(ctx), "deleted_by": tenant.Author(ctx)})
	}, web.NoContent)
}

// Import adds the events of a spreadsheet. A line that cannot be read is part of the
// answer, and the others go in.
func Import(r *web.Request) *web.Response {
	data, may, err := read(r, input.F("csv", "required|string|max:1000000"))
	if err != nil {
		return web.Fail(err)
	}
	t, err := findToEdit(r, may, r.PathValue("ulid"))
	if err != nil {
		return web.Fail(err)
	}
	zone, err := tenant.Organization(r).Clock()
	if err != nil {
		return web.Fail(err)
	}
	rows, skipped, err := timeline.ReadCSV(data.String("csv"), zone, services.From(r).Settings.ImportRows)
	if refusal, ok := errors.AsType[*timeline.Refusal](err); ok {
		return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.TimelineImportInvalid, refusal.Error(), refusal))
	}
	if err != nil {
		return web.Fail(err)
	}

	return store(r, func(ctx context.Context) error {
		for _, row := range rows {
			e := models.TimelineEvent{
				TimelineID: t.ID, Title: row.Title, OccurredAt: row.At, AllDay: row.AllDay, CreatedBy: tenant.Author(ctx),
			}
			if row.Description != "" {
				e.Description = &row.Description
			}
			if err := tenant.Create(ctx, &e); err != nil {
				return err
			}
		}

		return nil
	}, func() *web.Response {
		return api.OK(struct {
			Imported int                `json:"imported"`
			Skipped  []timeline.Skipped `json:"skipped"`
		}{len(rows), skipped})
	})
}

func eventFields(need string) []input.Field {
	return []input.Field{
		input.F("title", need+"|string|max:255"),
		input.F("at", need+"|string|max:64"),
		input.F("description", "sometimes|nullable|string|max:1000"),
		input.F("icon", "sometimes|nullable|string", input.In(models.TimelineIcons...)),
		input.F("color", "sometimes|nullable|string|max:32"),
	}
}

func findEvent(r *web.Request, may *permissions.Permissions) (*models.TimelineEvent, error) {
	events, err := timelines.Events(r, may)
	if err != nil {
		return nil, err
	}
	found, err := events.WhereEq("ulid", r.PathValue("ulid")).First(r)
	if err != nil {
		return nil, err
	}
	t, err := tenant.Query[models.Timeline](r).WhereEq("id", found.TimelineID).With("dashboard").With("dataset").First(r)
	if err != nil {
		return nil, err
	}
	found.Timeline = &t

	return &found, timelines.MustEdit(may, &t)
}

// write fills the event with what came, and stores it.
func write(r *web.Request, may *permissions.Permissions, data input.Data, e *models.TimelineEvent, answer func(any) *web.Response, keep func(context.Context) error) *web.Response {
	zone, err := tenant.Organization(r).Clock()
	if err != nil {
		return web.Fail(err)
	}
	if data.Has("title") {
		e.Title = data.String("title")
	}
	if data.Has("description") {
		e.Description = data.StringOrNil("description")
	}
	if data.Has("icon") {
		e.Icon = data.StringOrNil("icon")
	}
	if data.Has("color") {
		e.Color = nil
		if chosen := colorOf(data); chosen != "" {
			e.Color = &chosen
		}
	}
	if data.Has("at") {
		var ok bool
		if e.OccurredAt, e.AllDay, ok = timeline.ParseDate(data.String("at"), zone); !ok {
			return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed,
				"The event date must be YYYY-MM-DD, YYYY-MM-DDTHH:MM, or a full ISO-8601 timestamp with an offset.",
				map[string]string{"field": "at"}))
		}
	}

	return store(r, keep, func() *web.Response {
		shown := []models.TimelineEvent{*e}
		if err := timelines.Reveal(r, shown, timelines.Member(may)); err != nil {
			return web.Fail(err)
		}

		return answer(describe(&shown[0], zone))
	})
}

// At is when it was, on the clock of the organization.
func At(e *models.TimelineEvent, zone *time.Location) string {
	if e.AllDay {
		return e.OccurredAt.UTC().Format(time.DateOnly)
	}

	return e.OccurredAt.In(zone).Format("2006-01-02T15:04")
}

func describe(e *models.TimelineEvent, zone *time.Location) event {
	moment := api.Time(&e.OccurredAt)
	if e.AllDay {
		moment = nil
	}

	return event{
		ULID: e.ULID, Timeline: named{e.Timeline.ULID, e.Timeline.Name}, Title: e.Title, Description: e.Description,
		Icon: e.Icon, Color: e.Color, AllDay: e.AllDay, At: At(e, zone), AtUTC: moment, Number: NumberOf(e),
		CreatedAt: api.Time(&e.CreatedAt), UpdatedAt: api.Time(&e.UpdatedAt),
	}
}
