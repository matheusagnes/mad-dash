package transforms

import (
	"slices"

	"go.laravel.com/date"
	"go.laravel.com/web"

	"app/api"
	"app/engine/flow"
	"app/input"
	"app/models"
	"app/permissions"
	"app/transforms"
)

// Propose keeps a plan to make a table, or to change one. Only a person approves it.
func Propose(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, slices.Concat([]input.Field{
		input.F("transformUlid", "sometimes|nullable|string|max:26"),
		input.F("dataSourceUlid", "required_without:transformUlid|nullable|string|max:26"),
		input.F("name", "required_without:transformUlid|nullable|string|max:63"),
		input.F("label", "required_without:transformUlid|nullable|string|max:120"),
		input.F("mode", "required_without:transformUlid|nullable|string", input.In(models.TransformWhole, models.TransformChanged)),
		input.F("sql", "sometimes|nullable|string|max:65535"),
		input.F("flow", "sometimes|nullable|array"),
	}, fields())...)
	if err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	var table *models.Transform
	var source *models.DataSource
	wish := &transforms.Wish{Name: data.String("name")}
	if ulid := data.String("transformUlid"); ulid != "" {
		if table, source, err = transforms.Find(r, may, ulid); err != nil {
			return web.Fail(err)
		}
		if wish, err = transforms.WishOf(r, may, table); err != nil {
			return web.Fail(err)
		}
	} else if source, err = transforms.Source(r, may, data.String("dataSourceUlid")); err != nil {
		return web.Fail(err)
	}
	if err := fill(wish, data); err != nil {
		return web.Fail(problemOf(err))
	}
	plan, err := transforms.Propose(r, source, table, wish)
	if err != nil {
		return web.Fail(err)
	}

	return planned(r, plan, true)
}

// fill puts in a wish what somebody said of it. What was left out stays as it is.
func fill(wish *transforms.Wish, data input.Data) error {
	sql := data.StringOrNil("sql")
	if drawn, _ := data.Get("flow"); drawn != nil && sql == nil {
		blocks, err := blocksOf(data)
		if err != nil {
			return err
		}
		written, err := flow.Write(blocks)
		if err != nil {
			return err
		}
		sql = &written
	}
	if sql != nil {
		wish.SQL, wish.Dataset, wish.Question = sql, nil, nil
	} else if wish.SQL == nil && wish.Dataset == nil {
		return &flow.Problem{Reason: "result", Message: "Say what the table is made of, in sql or in flow."}
	}
	for name, text := range map[string]*string{"label": &wish.Label, "mode": &wish.Mode} {
		if said := data.StringOrNil(name); said != nil {
			*text = *said
		}
	}
	for name, text := range map[string]**string{"description": &wish.Description, "changedColumn": &wish.ChangedColumn} {
		if _, there := data.Get(name); there {
			*text = data.StringOrNil(name)
		}
	}
	if overlap := data.IntOrNil("overlap"); overlap != nil {
		wish.Overlap = *overlap
	}
	for name, list := range map[string]*[]string{"key": &wish.Key, "tags": &wish.Tags} {
		if _, there := data.Get(name); there {
			*list = data.Strings(name)
		}
	}
	wish.Checks = checks(data) // more of them: none goes away in a plan

	return nil
}

// Plans are the ones of the tables that the member could make.
func Plans(r *web.Request) *web.Response {
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	found, err := transforms.Plans(r, may)
	if err != nil {
		return web.Fail(err)
	}
	shown, err := plans(r, found)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown)
}

func plans(r *web.Request, found []models.TransformPlan) ([]models.TransformPlanSummary, error) {
	people, tables, err := transforms.PlansAround(r, found)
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
	shown := make([]models.TransformPlanSummary, len(found))
	for i := range found {
		shown[i] = found[i].Summary(name(tables, found[i].TransformID), name(people, found[i].ProposedBy), name(people, found[i].DecidedBy), date.Now(r))
	}

	return shown, nil
}

func planned(r *web.Request, plan *models.TransformPlan, created bool) *web.Response {
	shown, err := plans(r, []models.TransformPlan{*plan})
	if err != nil {
		return web.Fail(err)
	}
	if created {
		return api.Created(shown[0])
	}

	return api.OK(shown[0])
}

// withPlan does something with a plan, and shows what became of it.
func withPlan(r *web.Request, do func(*permissions.Permissions, *models.TransformPlan, *models.DataSource) error) *web.Response {
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	plan, source, err := transforms.FindPlan(r, may, r.PathValue("ulid"))
	if err != nil {
		return web.Fail(err)
	}
	if do != nil {
		if err := do(may, plan, source); err != nil {
			return web.Fail(err)
		}
		if plan, _, err = transforms.FindPlan(r, may, plan.ULID); err != nil {
			return web.Fail(err)
		}
	}

	return planned(r, plan, false)
}

func ShowPlan(r *web.Request) *web.Response { return withPlan(r, nil) }

// Approve is for a person in the studio: its route takes no key, and no tool calls it.
func Approve(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("seal", "required|string|max:64")); err != nil {
		return web.Fail(err)
	}

	return withPlan(r, func(may *permissions.Permissions, plan *models.TransformPlan, source *models.DataSource) error {
		return transforms.Approve(r, may, plan, source, data.String("seal"))
	})
}

func Refuse(r *web.Request) *web.Response {
	return withPlan(r, func(_ *permissions.Permissions, plan *models.TransformPlan, _ *models.DataSource) error {
		return transforms.Refuse(r, plan)
	})
}
