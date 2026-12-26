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
	current, err := lakes.Current(r, table)
	if err != nil {
		return web.Fail(err)
	}
	shown := make([]models.LakeRunSummary, len(page.Items()))
	for i := range page.Items() {
		run := &page.Items()[i]
		shown[i] = run.Summary()
		shown[i].Back = run.ID != current && lakes.HasVersion(r, table, run)
	}

	return api.Page(page, shown)
}

// Start copies a table now. With whole, all of it again, and with a period the rows of some days.
func Start(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("whole", "sometimes|boolean"),
		input.F("period", "sometimes|nullable|array"), input.F("period.column", "required_with:period|string|max:191"),
		input.F("period.from", "required_with:period|date_format:Y-m-d"), input.F("period.to", "required_with:period|date_format:Y-m-d")); err != nil {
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
	if data.String("period.column") != "" {
		period, err := lakes.Days(r, table, data.String("period.column"), data.String("period.from"), data.String("period.to"))
		if err != nil {
			return web.Fail(err)
		}
		if err := lakes.AskPeriod(r, table, period); err != nil {
			return web.Fail(err)
		}
	} else if err := lakes.Ask(r, table, tenant.Author(r), data.Bool("whole")); err != nil {
		return web.Fail(err)
	}

	return answer(r, table, false)
}

// ShowPeriod tells how many rows the lake has of some days.
func ShowPeriod(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("column", "required|string|max:191"), input.F("from", "required|date_format:Y-m-d"), input.F("to", "required|date_format:Y-m-d")); err != nil {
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
	period, err := lakes.Days(r, table, data.String("column"), data.String("from"), data.String("to"))
	if err != nil {
		return web.Fail(err)
	}
	rows, err := lakes.RowsIn(r, table, period)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(map[string]int64{"rows": rows})
}

// GoBack shows a table again as a run left it.
func GoBack(r *web.Request) *web.Response {
	return decide(r, func(table *models.LakeTable, run *models.LakeRun) error { return lakes.GoBack(r, table, run) })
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
