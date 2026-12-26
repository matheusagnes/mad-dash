// Package audit is the screen with the trail of the organization. Nothing here changes it.
package audit

import (
	"encoding/json/jsontext"
	"io"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/engine/sheet"
	"app/input"
	"app/models"
	"app/services"
	"app/tenant"
)

type person struct {
	ULID  string `json:"ulid"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

type subject struct {
	Kind string  `json:"kind"`
	Ref  *string `json:"ref"`
	Name *string `json:"name"`
}

type event struct {
	ID        int64              `json:"id"`
	At        *string            `json:"at"`
	Action    models.AuditAction `json:"action"`
	Channel   models.Channel     `json:"channel"`
	Actor     *string            `json:"actor"`  // the name then, or nil when it was nobody with an account
	Person    *person            `json:"person"` // the account now, or nil when it is gone
	Subject   *subject           `json:"subject"`
	Details   jsontext.Value     `json:"details"`
	IPAddress *string            `json:"ipAddress"`
}

func shown(e *models.AuditEvent) event {
	one := event{ID: e.ID, At: api.Time(&e.CreatedAt), Action: e.Action, Channel: e.Channel, Actor: e.UserName, Details: jsontext.Value("{}"), IPAddress: e.IPAddress}
	if e.User != nil && !e.User.Service {
		one.Person = &person{e.User.ULID, e.User.Name, e.User.Email}
	}
	if e.SubjectKind != nil {
		one.Subject = &subject{*e.SubjectKind, e.SubjectRef, e.SubjectName}
	}
	if e.Details != nil {
		one.Details = jsontext.Value(*e.Details)
	}

	return one
}

func Index(r *web.Request) *web.Response {
	query, _, err := asked(r)
	if err != nil {
		return web.Fail(err)
	}
	page, err := query.OrderByDesc("id").Paginate(r, r.Page(50))
	if err != nil {
		return web.Fail(err)
	}
	found := page.Items()
	lines := make([]event, len(found))
	for i := range found {
		lines[i] = shown(&found[i])
	}

	return api.WithMeta(lines, struct {
		Page          int                  `json:"page"`
		PerPage       int                  `json:"perPage"`
		Total         int                  `json:"total"`
		Actions       []models.AuditAction `json:"actions"` // to filter by
		RetentionDays int                  `json:"retentionDays"`
	}{page.CurrentPage(), page.PerPage(), page.Total(), models.AuditActions, int(services.From(r).Settings.AuditAge / (24 * time.Hour))})
}

const batch = 1000

// File has all the lines that the filters let through, the oldest first.
func File(r *web.Request) *web.Response {
	query, data, err := asked(r, input.F("format", "sometimes", input.In("csv", "json")))
	if err != nil {
		return web.Fail(err)
	}
	format := sheet.CSV
	if data.String("format") == string(sheet.JSON) {
		format = sheet.JSON
	}
	about := audit.Subject{Kind: audit.Trail}
	if err := audit.Record(r, models.DownloadedAction, about, audit.Details{"format": string(format)}); err != nil {
		return web.Fail(err)
	}
	// Not the ones that come in while it is being written.
	last, err := query.OrderByDesc("id").First(r)
	if err != nil && !db.IsNotFound(err) {
		return web.Fail(err)
	}
	name := sheet.FileName("audit-"+date.Now(r).UTC().Format(time.DateOnly), format)

	return web.StreamDownload(name, func(w io.Writer) error {
		to := sheet.NewWriter(w, format, "audit", nil)
		if err := to.Header([]string{"at", "action", "channel", "person", "email", "subject_kind", "subject", "subject_id", "details", "ip"}); err != nil {
			return err
		}
		for after := int64(0); ; {
			some, err := query.Where("id", ">", after).Where("id", "<=", last.ID).OrderBy("id").Limit(batch).Get(r)
			if err != nil {
				return err
			}
			for i := range some {
				if err := to.Row(row(shown(&some[i]))); err != nil {
					return err
				}
				after = some[i].ID
			}
			if len(some) < batch {
				return to.Close()
			}
		}
	}).WithHeader("Cache-Control", "private, no-store")
}

func row(e event) []sheet.Cell {
	cell := func(text *string) sheet.Cell {
		if text == nil {
			return sheet.Cell{}
		}

		return sheet.Cell{Value: *text}
	}
	cells := []sheet.Cell{cell(e.At), {Value: string(e.Action)}, {Value: string(e.Channel)}, cell(e.Actor), {}, {}, {}, {}, {Value: string(e.Details)}, cell(e.IPAddress)}
	if e.Person != nil {
		cells[4] = cell(&e.Person.Email)
	}
	if e.Subject != nil {
		cells[5], cells[6], cells[7] = cell(&e.Subject.Kind), cell(e.Subject.Name), cell(e.Subject.Ref)
	}

	return cells
}

var day = input.Matching(func(text string) bool {
	_, err := time.Parse(time.DateOnly, text)

	return err == nil
})

// asked reads the filters. The days are the ones of the organization.
func asked(r *web.Request, more ...input.Field) (*model.Builder[models.AuditEvent], input.Data, error) {
	data, err := input.Read(r)
	if err != nil {
		return nil, data, err
	}
	actions := make([]string, len(models.AuditActions))
	for i, action := range models.AuditActions {
		actions[i] = string(action)
	}
	data, err = data.Validate(r, slices.Concat([]input.Field{
		input.F("person", "sometimes|nullable|string|max:26"),
		input.F("action", "sometimes|nullable|string", input.In(actions...)),
		input.F("subject", "sometimes|nullable|string|max:64"),
		input.F("from", "sometimes|nullable|string", day),
		input.F("to", "sometimes|nullable|string", day),
	}, more)...)
	if err != nil {
		return nil, data, err
	}
	query := tenant.Query[models.AuditEvent](r).With("user")
	if ulid := data.String("person"); ulid != "" {
		query = query.WhereIn("user_id", db.Table("users").WhereEq("ulid", ulid).Select("id"))
	}
	if action := data.String("action"); action != "" {
		query = query.WhereEq("action", action)
	}
	if ref := data.String("subject"); ref != "" {
		query = query.WhereEq("subject_ref", ref)
	}
	zone, err := tenant.Organization(r).Clock()
	if err != nil {
		return nil, data, err
	}
	for field, limit := range map[string]struct {
		op   string
		more int
	}{"from": {">=", 0}, "to": {"<", 1}} {
		if text := data.String(field); text != "" {
			begins, err := time.ParseInLocation(time.DateOnly, text, zone)
			if err != nil {
				return nil, data, err
			}
			query = query.Where("created_at", limit.op, begins.AddDate(0, 0, limit.more))
		}
	}

	return query, data, nil
}
