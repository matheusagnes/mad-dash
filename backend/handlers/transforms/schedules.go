package transforms

import (
	"errors"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/api"
	"app/engine/lake"
	"app/engine/schedule"
	"app/input"
	"app/models"
	"app/permissions"
	"app/tenant"
	"app/transforms"
)

// Schedules are when the tables are made by themselves.
func Schedules(r *web.Request) *web.Response {
	_, err := home(r)
	if db.IsNotFound(err) {
		return api.OK([]models.TransformScheduleSummary{}) // nothing was copied to the lake yet
	}
	if err != nil {
		return web.Fail(err)
	}
	all, err := transforms.Schedules(r)
	if err != nil {
		return web.Fail(err)
	}
	shown, err := schedules(r, all...)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown)
}

func home(r *web.Request) (*models.DataSource, error) {
	may, err := permissions.Of(r)
	if err != nil {
		return nil, err
	}

	return transforms.Home(r, may)
}

func schedules(r *web.Request, all ...models.TransformSchedule) ([]models.TransformScheduleSummary, error) {
	tables, err := tenant.Query[models.Transform](r).OrderBy("label").Get(r)
	if err != nil {
		return nil, err
	}
	lasts, err := transforms.Lasts(r, all)
	if err != nil {
		return nil, err
	}
	shown := make([]models.TransformScheduleSummary, len(all))
	for i := range all {
		one := &all[i]
		shown[i] = models.TransformScheduleSummary{
			ULID: one.ULID, Name: one.Name, Tags: one.Tags.V, NextAt: api.Time(one.NextAt), Tables: []models.TransformFrom{}, Last: lasts[one.ID],
		}
		if one.Rhythm != nil {
			shown[i].Rhythm = &one.Rhythm.V
		}
		for j := range tables {
			if one.Takes(&tables[j]) {
				shown[i].Tables = append(shown[i].Tables, models.TransformFrom{ULID: tables[j].ULID, Label: tables[j].Label})
			}
		}
	}

	return shown, nil
}

func StoreSchedule(r *web.Request) *web.Response { return keep(r, &models.TransformSchedule{}) }

func UpdateSchedule(r *web.Request) *web.Response {
	found, err := transforms.Schedule(r, r.PathValue("ulid"))
	if err != nil {
		return web.Fail(err)
	}

	return keep(r, found)
}

func keep(r *web.Request, one *models.TransformSchedule) *web.Response {
	if _, err := home(r); err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("name", "required|string|max:120"),
		input.F("tags", "sometimes|list|max:20"),
		input.F("tags.*", "required|string|max:40"),
		input.F("schedule", "sometimes|nullable|array"),
	)
	if err != nil {
		return web.Fail(err)
	}
	var rhythm *lake.Rhythm
	if chosen, _ := data.Get("schedule"); chosen != nil {
		read, err := lake.ParseRhythm(chosen)
		if wrong, ok := errors.AsType[*schedule.Invalid](err); ok {
			return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.TransformInvalid, wrong.Message, map[string]string{"field": wrong.In("schedule"), "reason": "schedule"}))
		}
		if err != nil {
			return web.Fail(err)
		}
		rhythm = &read
	}
	added := one.ID == 0
	if err := transforms.Keep(r, one, data.String("name"), data.Strings("tags"), rhythm); err != nil {
		return web.Fail(err)
	}
	shown, err := schedules(r, *one)
	if err != nil {
		return web.Fail(err)
	}
	if added {
		return api.Created(shown[0])
	}

	return api.OK(shown[0])
}

func DestroySchedule(r *web.Request) *web.Response {
	if _, err := home(r); err != nil {
		return web.Fail(err)
	}
	found, err := transforms.Schedule(r, r.PathValue("ulid"))
	if err != nil {
		return web.Fail(err)
	}
	if err := transforms.Forget(r, found); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// StartSchedule makes the tables of a schedule now.
func StartSchedule(r *web.Request) *web.Response {
	if _, err := home(r); err != nil {
		return web.Fail(err)
	}
	found, err := transforms.Schedule(r, r.PathValue("ulid"))
	if err != nil {
		return web.Fail(err)
	}
	if err := transforms.StartRound(r, found, tenant.Author(r), r.User[models.User]().Service); err != nil {
		return web.Fail(err)
	}
	shown, err := schedules(r, *found)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown[0])
}
