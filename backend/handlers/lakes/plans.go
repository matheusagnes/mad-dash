package lakes

import (
	"slices"

	"go.laravel.com/date"
	"go.laravel.com/web"

	"app/api"
	"app/input"
	"app/lakes"
	"app/models"
	"app/permissions"
)

// Propose keeps a plan to copy a table, or to change how one is copied. Only a person approves it.
func Propose(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	// What is left out stays as it is, or as it would be if nobody chose.
	data, err = data.Validate(r, slices.Concat([]input.Field{
		input.F("tableUlid", "sometimes|nullable|string"),
		input.F("dataSourceUlid", "required_without:tableUlid|nullable|string"),
		input.F("sourceTable", "required_without:tableUlid|nullable|string|max:191"),
	}, fields("sometimes"))...)
	if err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	var table *models.LakeTable
	var source *models.DataSource
	name, wish := data.String("sourceTable"), &lakes.Wish{Label: data.String("sourceTable"), Mode: models.LakeWhole}
	if ulid := data.String("tableUlid"); ulid != "" {
		if table, source, err = change(r, may, ulid); err != nil {
			return web.Fail(err)
		}
		name, wish = table.SourceTable, lakes.WishOf(table)
	} else if source, err = lakes.Source(r, may, data.String("dataSourceUlid")); err != nil {
		return web.Fail(err)
	}
	if err := fill(wish, data); err != nil {
		return web.Fail(err)
	}
	// They go with the ones that there are: a plan takes none away.
	wish.More, wish.Checks = checks(data), nil
	if table != nil {
		wish.Checks = table.Checks.V
	}
	plan, err := lakes.Propose(r, source, name, table, wish)
	if err != nil {
		return web.Fail(err)
	}

	return planned(r, plan, true)
}

func Plans(r *web.Request) *web.Response {
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	query, err := lakes.Plans(r, may)
	if err != nil {
		return web.Fail(err)
	}
	found, err := query.OrderByDesc("id").Limit(50).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	shown, err := plans(r, found)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown)
}

func plans(r *web.Request, found []models.LakePlan) ([]models.LakePlanSummary, error) {
	people, sources, tables, err := lakes.PlansAround(r, found)
	if err != nil {
		return nil, err
	}
	name := func(names map[int64]string, id *int64) *string {
		if id == nil {
			return nil
		}
		if name, ok := names[*id]; ok {
			return &name
		}

		return nil
	}
	shown := make([]models.LakePlanSummary, len(found))
	for i := range found {
		source := sources[found[i].DataSourceID]
		shown[i] = found[i].Summary(&source, name(tables, found[i].LakeTableID), name(people, found[i].ProposedBy), name(people, found[i].DecidedBy), date.Now(r))
	}

	return shown, nil
}

func planned(r *web.Request, plan *models.LakePlan, created bool) *web.Response {
	shown, err := plans(r, []models.LakePlan{*plan})
	if err != nil {
		return web.Fail(err)
	}
	if created {
		return api.Created(shown[0])
	}

	return api.OK(shown[0])
}

func withPlan(r *web.Request, do func(*models.LakePlan, *models.DataSource) error) *web.Response {
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	plan, source, err := lakes.FindPlan(r, may, r.PathValue("ulid"))
	if err != nil {
		return web.Fail(err)
	}
	if err := do(plan, source); err != nil {
		return web.Fail(err)
	}

	return planned(r, plan, false)
}

func ShowPlan(r *web.Request) *web.Response {
	return withPlan(r, func(*models.LakePlan, *models.DataSource) error { return nil })
}

// Approve is for a person in the studio: its route takes no key, and no tool calls it.
func Approve(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("seal", "required|string|max:64")); err != nil {
		return web.Fail(err)
	}

	return withPlan(r, func(plan *models.LakePlan, source *models.DataSource) error {
		return lakes.Approve(r, plan, source, data.String("seal"))
	})
}

func Refuse(r *web.Request) *web.Response {
	return withPlan(r, func(plan *models.LakePlan, _ *models.DataSource) error { return lakes.Refuse(r, plan) })
}
