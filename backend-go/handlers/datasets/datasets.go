// Package datasets manages the semantic models and answers questions about them.
package datasets

import (
	"context"
	"encoding/json/jsontext"

	"go.laravel.com/date"
	"go.laravel.com/web"

	"app/api"
	"app/content"
	"app/input"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/semantic"
	"app/services"
	"app/tenant"
)

type summary struct {
	ULID        string         `json:"ulid"`
	Name        string         `json:"name"`
	Slug        string         `json:"slug"`
	Description *string        `json:"description"`
	Definition  jsontext.Value `json:"definition"`
	Version     int64          `json:"version"`
	Status      string         `json:"status"`
	content.Marks
	Permissions     models.Abilities              `json:"permissions"`
	DataSource      *content.Source               `json:"dataSource"`
	Collection      *content.Collection           `json:"collection"`
	Verification    *content.Badge                `json:"verification"`
	Materialization models.MaterializationSummary `json:"materialization"`
	UpdatedAt       *string                       `json:"updatedAt"`
}

func Index(r *web.Request) *web.Response {
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	page, err := content.List(r, may, models.DatasetKind, content.LastChanged[models.Dataset])
	if err != nil {
		return web.Fail(err)
	}
	shown, err := summaries(r, may, page.Items()...)
	if err != nil {
		return web.Fail(err)
	}

	return api.Page(page, shown)
}

func Show(r *web.Request) *web.Response {
	dataset, may, err := find(r)
	if err != nil {
		return web.Fail(err)
	}

	return show(r, may, dataset, api.OK)
}

func Store(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("name", "required|string|max:255"),
		input.F("description", "sometimes|nullable|string|max:2000"),
		input.F("dataSourceUlid", "required|string|max:26"),
		input.F("definition", "required|array"),
	)
	if err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	source, err := sourceOf(r, may, data.String("dataSourceUlid"))
	if err != nil {
		return web.Fail(err)
	}

	dataset := models.Dataset{Name: data.String("name"), Description: data.StringOrNil("description"), DataSourceID: source.ID}
	definition, _ := data.Get("definition")
	if err := semantic.Define(&dataset, definition, source.Engine); err != nil {
		return web.Fail(err)
	}
	if err := semantic.Create(r, &dataset); err != nil {
		return web.Fail(err)
	}

	return show(r, may, &dataset, api.Created)
}

func Update(r *web.Request) *web.Response {
	dataset, may, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := may.MustEditContent(place(dataset)); err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("name", "sometimes|string|max:255"),
		input.F("description", "sometimes|nullable|string|max:2000"),
		input.F("definition", "sometimes|array"),
		input.F("collectionUlid", "sometimes|nullable|string|max:26"),
	)
	if err != nil {
		return web.Fail(err)
	}

	edited := *dataset
	if data.Has("name") {
		edited.Name = data.String("name")
	}
	if data.Has("description") {
		edited.Description = data.StringOrNil("description")
	}
	if data.Has("collectionUlid") {
		edited.CollectionID = nil
		if ulid := data.String("collectionUlid"); ulid != "" {
			collection, err := may.Collection(r, ulid)
			if err != nil {
				return web.Fail(err)
			}
			edited.CollectionID = &collection.ID
		}
	}
	if definition, ok := data.Get("definition"); ok {
		source, err := readable(r, dataset)
		if err != nil {
			return web.Fail(err)
		}
		if err := semantic.Define(&edited, definition, source.Engine); err != nil {
			return web.Fail(err)
		}
	}
	if err := semantic.Save(r, dataset, &edited); err != nil {
		return web.Fail(err)
	}

	return show(r, may, dataset, api.OK)
}

// Destroy moves a model to the trash. The charts that use it say that it is missing.
func Destroy(r *web.Request) *web.Response {
	dataset, _, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := semantic.Delete(r, dataset); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func find(r *web.Request) (*models.Dataset, *permissions.Permissions, error) {
	may, err := permissions.Of(r)
	if err != nil {
		return nil, nil, err
	}
	dataset, err := content.Find[models.Dataset](r, may, r.PathValue("ulid"))

	return dataset, may, err
}

func sourceOf(ctx context.Context, may *permissions.Permissions, ulid string) (*models.DataSource, error) {
	source, err := permissions.Except(tenant.Query[models.DataSource](ctx), may, models.DataSourceSubject, "id").
		WhereEq("ulid", ulid).First(ctx)

	return &source, err
}

func place(dataset *models.Dataset) permissions.Place {
	return permissions.Place{Collection: dataset.CollectionID, Source: &dataset.DataSourceID}
}

func show(r *web.Request, may *permissions.Permissions, dataset *models.Dataset, answer func(any) *web.Response) *web.Response {
	shown, err := summaries(r, may, *dataset)
	if err != nil {
		return web.Fail(err)
	}

	return answer(shown[0])
}

func summaries(ctx context.Context, may *permissions.Permissions, datasets ...models.Dataset) ([]summary, error) {
	items := make([]content.Item, len(datasets))
	for i := range datasets {
		items[i] = content.Item{ID: datasets[i].ID, Place: place(&datasets[i]), Verification: datasets[i].Verification}
	}
	details, err := content.Describe(ctx, may, models.DatasetKind, items...)
	if err != nil {
		return nil, err
	}
	restricted := false
	if !tenant.Role(ctx).Includes(models.Admin) {
		if restricted, err = rowaccess.Enforced(ctx); err != nil {
			return nil, err
		}
	}

	shown := make([]summary, len(datasets))
	for i, dataset := range datasets {
		copied, err := dataset.Copy()
		if err != nil {
			return nil, err
		}
		shown[i] = summary{
			ULID: dataset.ULID, Name: dataset.Name, Slug: dataset.Slug, Description: dataset.Description,
			Definition: jsontext.Value(dataset.Definition), Version: dataset.Version, Status: dataset.Status,
			Marks: details[i].Marks, Permissions: details[i].Permissions, DataSource: details[i].DataSource,
			Collection: details[i].Collection, Verification: details[i].Verification,
			Materialization: copied.Summary(date.Now(ctx), services.From(ctx).Settings.CopyAge, restricted),
			UpdatedAt:       api.Time(&dataset.UpdatedAt),
		}
	}

	return shown, nil
}
