package monitoring

import (
	"go.laravel.com/date"
	"go.laravel.com/web"

	"app/api"
	"app/background"
	"app/input"
	"app/models"
	"app/monitoring"
	"app/tenant"
)

type runShown struct {
	ID      int64               `json:"id"`
	Task    models.Task         `json:"task"`
	Subject *monitoring.Subject `json:"subject"` // nil for what was erased, and for a file of a person
	Status  string              `json:"status"`
	Reason  *string             `json:"reason"`
	TookMS  int64               `json:"tookMs"`
	EndedAt *string             `json:"endedAt"`
}

// IndexRuns lists for administrators how the work that nobody waited for went.
func IndexRuns(r *web.Request) *web.Response {
	tasks := make([]string, len(models.Tasks))
	for i, task := range models.Tasks {
		tasks[i] = string(task)
	}
	data, err := read(r,
		input.F("task", "sometimes|nullable", input.In(tasks...)),
		input.F("status", "sometimes|nullable", input.In(background.Done, background.Quiet, background.Failed)),
		input.F("page", "sometimes|integer|min:1"),
	)
	if err != nil {
		return web.Fail(err)
	}
	query := tenant.Query[models.BackgroundRun](r)
	for _, column := range []string{"task", "status"} {
		if value := data.String(column); value != "" {
			query = query.WhereEq(column, value)
		}
	}
	page, err := query.OrderByDesc("id").Paginate(r, r.Page(pageSize))
	if err != nil {
		return web.Fail(err)
	}
	rows, names := page.Items(), monitoring.Names{}
	for i := range rows {
		if rows[i].SubjectType != nil {
			names.Want(*rows[i].SubjectType, *rows[i].SubjectID)
		}
	}
	if err := names.Find(r); err != nil {
		return web.Fail(err)
	}
	shown := make([]runShown, len(rows))
	for i := range rows {
		one := &rows[i]
		shown[i] = runShown{ID: one.ID, Task: one.Task, Status: one.Status, Reason: one.Reason, TookMS: one.TookMS, EndedAt: api.Time(&one.CreatedAt)}
		if one.SubjectType != nil {
			shown[i].Subject = names.Of(*one.SubjectType, *one.SubjectID)
		}
	}

	return api.Page(page, shown)
}

// IndexScheduled lists what will be done in the organization, beginning with the next one.
func IndexScheduled(r *web.Request) *web.Response {
	all, err := monitoring.Scheduled(r)
	if err != nil {
		return web.Fail(err)
	}
	if all, err = monitoring.Seen(r, all, func(p *monitoring.Planned) *monitoring.Subject { return p.Subject }); err != nil {
		return web.Fail(err)
	}
	now := date.Now(r)

	return api.WithMeta(all, struct {
		ObservedAt *string `json:"observedAt"`
	}{api.Time(&now)})
}
