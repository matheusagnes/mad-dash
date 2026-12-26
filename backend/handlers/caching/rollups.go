package caching

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"go.laravel.com/date"
	"go.laravel.com/web"

	"app/api"
	"app/boards"
	"app/engine/rollup"
	"app/engine/schedule"
	"app/input"
	"app/models"
	"app/prepared"
	"app/rowaccess"
	"app/semantic"
	"app/services"
	"app/tenant"
)

// Rollups lists the ones of a model, with what each one answers, and suggests others.
func Rollups(r *web.Request) *web.Response {
	dataset, _, err := find[models.Dataset](r)
	if err != nil {
		return web.Fail(err)
	}
	type meta struct {
		Suggestions []rollup.Suggestion `json:"suggestions"`
		Restricted  bool                `json:"detailsRestricted,omitzero"`
	}
	if may, err := rowaccess.MayUseCopies(r); err != nil {
		return web.Fail(err)
	} else if !may {
		return api.WithMeta([]any{}, meta{Restricted: true})
	}
	if _, err := semantic.Open(dataset); err != nil {
		tenant.Unreadable(r, "model", dataset.ID, err)

		return web.Fail(semantic.ErrUnreadable)
	}
	rollups, err := prepared.Rollups(r, dataset)
	if err != nil {
		return web.Fail(err)
	}
	advice, err := advise(r, dataset, rollups)
	if err != nil {
		return web.Fail(err)
	}

	type item struct {
		models.DatasetRollupSummary
		Usage *rollup.Verdict `json:"usage"`
	}
	items := make([]item, len(rollups))
	for i := range rollups {
		items[i].DatasetRollupSummary = summary(r, &rollups[i])
		if verdict, ok := advice.Verdicts[rollups[i].ULID]; ok {
			items[i].Usage = &verdict
		}
	}

	return api.WithMeta(items, meta{Suggestions: advice.Suggestions})
}

// advise says nothing of a model that has to be corrected first.
func advise(r *web.Request, dataset *models.Dataset, rollups []models.DatasetRollup) (*rollup.Advice, error) {
	opened, err := prepared.Open(r, dataset)
	if err == nil {
		var charts []rollup.Chart
		if charts, err = boards.Charts(r, dataset); err != nil {
			return nil, err
		}
		var advice *rollup.Advice
		if advice, err = opened.Advise(r, rollups, charts); err == nil {
			return advice, nil
		}
	}
	if web.StatusOf(err) < http.StatusInternalServerError {
		return &rollup.Advice{}, nil
	}

	return nil, err
}

func summary(r *web.Request, stored *models.DatasetRollup) models.DatasetRollupSummary {
	return stored.Summary(date.Now(r), services.From(r).Settings.Copies.Age)
}

func StoreRollup(r *web.Request) *web.Response {
	opened, err := openedModel(r)
	if err != nil {
		return web.Fail(err)
	}
	name, definition, when, err := rollupOf(r)
	if err != nil {
		return web.Fail(err)
	}
	added, err := opened.AddRollup(r, name, definition, when)
	if err != nil {
		return web.Fail(err)
	}

	return api.Created(summary(r, added))
}

func UpdateRollup(r *web.Request) *web.Response {
	opened, stored, err := findRollup(r)
	if err != nil {
		return web.Fail(err)
	}
	name, definition, when, err := rollupOf(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := opened.ChangeRollup(r, stored, name, definition, when); err != nil {
		return web.Fail(err)
	}

	return api.OK(summary(r, stored))
}

func DestroyRollup(r *web.Request) *web.Response {
	dataset, err := editableModel(r)
	if err != nil {
		return web.Fail(err)
	}
	stored, err := rollupIn(r, dataset)
	if err != nil {
		return web.Fail(err)
	}
	if err := prepared.DeleteRollup(r, stored); err != nil {
		return web.Fail(err)
	}

	return api.OK(map[string]bool{"deleted": true})
}

// MakeRollup makes the table now, while the editor waits.
func MakeRollup(r *web.Request) *web.Response {
	opened, stored, err := findRollup(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := opened.Rollup(r, stored); err != nil {
		return web.Fail(err)
	}

	return api.OK(summary(r, stored))
}

func openedModel(r *web.Request) (*prepared.Model, error) {
	dataset, err := editableModel(r)
	if err != nil {
		return nil, err
	}

	return prepared.Open(r, dataset)
}

func findRollup(r *web.Request) (*prepared.Model, *models.DatasetRollup, error) {
	dataset, err := editableModel(r)
	if err != nil {
		return nil, nil, err
	}
	stored, err := rollupIn(r, dataset)
	if err != nil {
		return nil, nil, err
	}
	opened, err := prepared.Open(r, dataset)

	return opened, stored, err
}

func rollupIn(r *web.Request, dataset *models.Dataset) (*models.DatasetRollup, error) {
	stored, err := tenant.Query[models.DatasetRollup](r).WhereEq("dataset_id", dataset.ID).WhereEq("ulid", r.PathValue("rollup")).First(r)

	return &stored, err
}

func rollupOf(r *web.Request) (name string, definition rollup.Definition, when schedule.Schedule, err error) {
	data, err := input.Read(r)
	if err != nil {
		return
	}
	if name = strings.TrimSpace(data.String("name")); name == "" || utf8.RuneCountInString(name) > 120 {
		err = api.Fail(http.StatusUnprocessableEntity, api.RollupInvalid,
			"A pre-aggregation needs a name (up to 120 characters).", map[string]string{"field": "name"})

		return
	}
	written, _ := data.Get("definition")
	if definition, err = rollup.Parse(written); err != nil {
		return
	}
	written, _ = data.Get("schedule")
	if when, err = schedule.Parse(written); err != nil {
		err = scheduled(err, api.RollupInvalid)
	}

	return
}
