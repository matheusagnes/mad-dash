// Package datasets manages the semantic models and answers questions about them.
package datasets

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"

	"go.laravel.com/date"
	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/boards"
	"app/content"
	"app/handlers/lineage"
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
	Unreadable      bool                          `json:"unreadable,omitzero"` // with no definition
	Withheld        bool                          `json:"withheld,omitzero"`   // part of the definition is hidden from the member
	Permissions     models.Abilities              `json:"permissions"`
	DataSource      *content.Source               `json:"dataSource"`
	Collection      *content.Collection           `json:"collection"`
	Owner           *content.Person               `json:"owner"`
	Verification    *content.Badge                `json:"verification"`
	Materialization models.MaterializationSummary `json:"materialization"`
	SearchField     *string                       `json:"searchField"` // whose values the search of the studio finds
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
	source, err := content.Find[models.DataSource](r, may, data.String("dataSourceUlid"))
	if err != nil {
		return web.Fail(err)
	}

	dataset := models.Dataset{Name: data.String("name"), Description: data.StringOrNil("description"), DataSourceID: source.ID}
	definition, _ := data.Get("definition")
	if err := semantic.Define(&dataset, definition, source.Engine); err != nil {
		return web.Fail(err)
	}
	if err := semantic.MustKnowAll(r, source, &dataset); err != nil {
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
	if err := may.MustEditContent(boards.PlaceOf(dataset)); err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, append(content.MoveFields,
		input.F("name", "sometimes|string|max:255"),
		input.F("description", "sometimes|nullable|string|max:2000"),
		input.F("definition", "sometimes|array"),
		input.F("ownerUlid", "sometimes|nullable|string|max:26"),
		input.F("searchField", "sometimes|nullable|string|max:64"),
		input.F("anyway", "sometimes|boolean"),
	)...)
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
	move, err := content.Moved(r, may, data, models.DatasetKind, dataset.ID, dataset.CollectionID)
	if err != nil {
		return web.Fail(err)
	}
	edited.CollectionID = move.To
	if edited.OwnerID, err = tenant.Owner(r, data, dataset.OwnerID); err != nil {
		return web.Fail(err)
	}
	if definition, ok := data.Get("definition"); ok {
		source, err := readable(r, dataset)
		if err != nil {
			return web.Fail(err)
		}
		if err := semantic.Define(&edited, definition, source.Engine); err != nil {
			return web.Fail(err)
		}
		if err := semantic.MustKnowAll(r, source, dataset, &edited); err != nil {
			return web.Fail(err)
		}
		// The studio wants to be asked first. Whoever says nothing knows what they do.
		if data.Has("anyway") && !data.Bool("anyway") {
			next, err := semantic.Open(&edited)
			if err != nil {
				return web.Fail(err)
			}
			if err := lineage.MustKeep(r, may, dataset, next.Definition()); err != nil {
				return web.Fail(err)
			}
		}
	}
	if data.Has("searchField") {
		if edited.SearchField = data.StringOrNil("searchField"); edited.SearchField != nil {
			if err := mustBeText(r, &edited); err != nil {
				return web.Fail(err)
			}
		}
	}
	err = move.Write(r, audit.OfDataset(dataset), func(ctx context.Context) error { return semantic.Save(ctx, dataset, &edited) })
	if err != nil {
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

func show(r *web.Request, may *permissions.Permissions, dataset *models.Dataset, answer func(any) *web.Response) *web.Response {
	shown, err := summaries(r, may, *dataset)
	if err != nil {
		return web.Fail(err)
	}

	if shown[0].Unreadable {
		return web.Fail(semantic.ErrUnreadable)
	}

	return answer(shown[0])
}

func summaries(ctx context.Context, may *permissions.Permissions, datasets ...models.Dataset) ([]summary, error) {
	items := make([]content.Item, len(datasets))
	for i := range datasets {
		items[i] = content.Item{ID: datasets[i].ID, Place: boards.PlaceOf(&datasets[i]), Verification: datasets[i].Verification, Owner: datasets[i].OwnerID}
	}
	details, err := content.Describe(ctx, may, models.DatasetKind, items...)
	if err != nil {
		return nil, err
	}
	copies, err := rowaccess.MayUseCopies(ctx)
	if err != nil {
		return nil, err
	}

	scopes, err := semantic.Scopes(ctx, datasets...)
	if err != nil {
		return nil, err
	}

	shown := make([]summary, len(datasets))
	for i, dataset := range datasets {
		copied, err := dataset.Copy()
		if err != nil {
			tenant.Unreadable(ctx, "materialization", dataset.ID, err)
			copied = models.Materialization{Mode: "off", Status: "error"}
		}
		shown[i] = summary{
			ULID: dataset.ULID, Name: dataset.Name, Slug: dataset.Slug, Description: dataset.Description,
			Definition: jsontext.Value(dataset.Definition), Version: dataset.Version, Status: dataset.Status,
			Marks: details[i].Marks, Permissions: details[i].Permissions, DataSource: details[i].DataSource,
			Collection: details[i].Collection, Owner: details[i].Owner, Verification: details[i].Verification,
			Materialization: copied.Summary(date.Now(ctx), services.From(ctx).Settings.Copies.Age, !copies),
			UpdatedAt:       api.Time(&dataset.UpdatedAt),
		}
		m, err := semantic.Open(&dataset)
		if err != nil {
			tenant.Unreadable(ctx, "model", dataset.ID, err)
			shown[i].Definition, shown[i].Unreadable = nil, true

			continue
		}
		scope := scopes[dataset.DataSourceID]
		if searched(m, scope, &dataset) != nil {
			shown[i].SearchField = dataset.SearchField
		}
		known, whole := semantic.Known(m, scope)
		if tenant.InPage(ctx) {
			known, whole = semantic.Names(known), false
		}
		if !whole {
			shown[i].Withheld = true
			if shown[i].Definition, err = json.Marshal(known); err != nil {
				return nil, err
			}
		}
	}

	return shown, nil
}
