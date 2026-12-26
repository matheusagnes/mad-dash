package lakes

import (
	"go.laravel.com/web"

	"app/api"
	"app/input"
	"app/lakes"
	"app/models"
	"app/permissions"
	"app/tenant"
)

// Runs are the times that a table was copied, the last first.
func Runs(r *web.Request) *web.Response {
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	table, err := lakes.Find(r, may, r.PathValue("ulid"))
	if err != nil {
		return web.Fail(err)
	}
	page, err := tenant.Query[models.LakeRun](r).WhereEq("lake_table_id", table.ID).OrderByDesc("id").Paginate(r, r.Page(20))
	if err != nil {
		return web.Fail(err)
	}
	shown := make([]models.LakeRunSummary, len(page.Items()))
	for i := range page.Items() {
		shown[i] = page.Items()[i].Summary()
	}

	return api.Page(page, shown)
}

// Start copies a table now. With whole, all of it again.
func Start(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("whole", "sometimes|boolean")); err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	table, _, err := change(r, may, r.PathValue("ulid"))
	if err != nil {
		return web.Fail(err)
	}
	if err := lakes.Ask(r, table, tenant.Author(r), data.Bool("whole")); err != nil {
		return web.Fail(err)
	}

	return answer(r, table, false)
}

func Cancel(r *web.Request) *web.Response {
	return decide(r, func(_ *models.LakeTable, run *models.LakeRun) error { return lakes.Cancel(r, run) })
}

// Publish lets through a run that a check held.
func Publish(r *web.Request) *web.Response {
	return decide(r, func(table *models.LakeTable, run *models.LakeRun) error { return lakes.Decide(r, table, run, true) })
}

func Discard(r *web.Request) *web.Response {
	return decide(r, func(table *models.LakeTable, run *models.LakeRun) error { return lakes.Decide(r, table, run, false) })
}

func decide(r *web.Request, do func(*models.LakeTable, *models.LakeRun) error) *web.Response {
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	table, _, err := change(r, may, r.PathValue("ulid"))
	if err != nil {
		return web.Fail(err)
	}
	run, err := lakes.FindRun(r, table, r.PathValue("run"))
	if err != nil {
		return web.Fail(err)
	}
	if err := do(table, run); err != nil {
		return web.Fail(err)
	}

	return answer(r, table, false)
}
