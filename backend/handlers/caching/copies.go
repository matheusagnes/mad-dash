package caching

import (
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/web"

	"app/api"
	"app/engine/schedule"
	"app/input"
	"app/models"
	"app/permissions"
	"app/prepared"
	"app/rowaccess"
	"app/services"
)

// ShowCopy tells how the model keeps a copy of its rows.
func ShowCopy(r *web.Request) *web.Response {
	dataset, _, err := find[models.Dataset](r)
	if err != nil {
		return web.Fail(err)
	}
	may, err := rowaccess.MayUseCopies(r)
	if err != nil {
		return web.Fail(err)
	}

	return answer(copyOf(r, dataset, !may))
}

func copyOf(r *web.Request, dataset *models.Dataset, restricted bool) (models.MaterializationSummary, error) {
	copied, err := dataset.Copy()

	return copied.Summary(date.Now(r), services.From(r).Settings.Copies.Age, restricted), err
}

// UpdateCopy chooses whether the model has a copy, and when it is made.
func UpdateCopy(r *web.Request) *web.Response {
	dataset, err := editableModel(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	var when *schedule.Schedule
	switch mode, _ := data.Get("mode"); mode {
	case "off":
	case "table":
		written, _ := data.Get("schedule")
		chosen, err := schedule.Parse(written)
		if err != nil {
			return web.Fail(scheduled(err, api.ValidationFailed))
		}
		when = &chosen
	default:
		return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed,
			"Materialization mode must be one of: off, table.", map[string]string{"field": "mode"}))
	}
	if err := prepared.Configure(r, dataset, when); err != nil {
		return web.Fail(err)
	}

	return answer(copyOf(r, dataset, false))
}

// MakeCopy makes the copy now, while the editor waits.
func MakeCopy(r *web.Request) *web.Response {
	dataset, err := editableModel(r)
	if err != nil {
		return web.Fail(err)
	}
	copied, err := dataset.Copy()
	if err != nil {
		return web.Fail(err)
	}
	if copied.Mode != "table" {
		shown, err := copyOf(r, dataset, false)
		if err != nil {
			return web.Fail(err)
		}

		return api.WithMeta(shown, map[string]string{"skipped": "materialization_off"})
	}
	opened, err := prepared.Open(r, dataset)
	if err != nil {
		return web.Fail(err)
	}
	if err := opened.Copy(r); err != nil {
		return web.Fail(err)
	}

	return answer(copyOf(r, dataset, false))
}

func editableModel(r *web.Request) (*models.Dataset, error) {
	dataset, may, err := find[models.Dataset](r)
	if err != nil {
		return nil, err
	}
	if err := may.MustEditContent(permissions.Place{Collection: dataset.CollectionID, Source: &dataset.DataSourceID}); err != nil {
		return nil, err
	}

	return dataset, prepared.MustManage(r)
}
