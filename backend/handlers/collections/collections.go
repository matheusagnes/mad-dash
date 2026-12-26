// Package collections manages the folders of dashboards, widgets and models.
package collections

import (
	"context"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/content"
	"app/customers"
	"app/input"
	"app/models"
	"app/permissions"
	"app/tenant"
)

type summary struct {
	ULID        string           `json:"ulid"`
	Permissions models.Abilities `json:"permissions"`
	Name        string           `json:"name"`
	Slug        string           `json:"slug"`
	Description *string          `json:"description"`
	Color       *string          `json:"color"`
	Restricted  bool             `json:"restricted"`
	Customer    *customers.Name  `json:"customer,omitzero"`
	Counts      counts           `json:"counts"`
	CreatedAt   *string          `json:"createdAt"`
	UpdatedAt   *string          `json:"updatedAt"`
	content.Marks
}

type counts struct {
	Dashboards int64 `json:"dashboards"`
	Widgets    int64 `json:"widgets"`
	Datasets   int64 `json:"datasets"`
}

func Index(r *web.Request) *web.Response {
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	found, err := content.Query[models.Collection](r, may).OrderBy("name").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	shown, err := summaries(r, may, found...)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown)
}

func Show(r *web.Request) *web.Response {
	collection, may, err := find(r)
	if err != nil {
		return web.Fail(err)
	}

	return show(r, may, collection, api.OK)
}

func Store(r *web.Request) *web.Response {
	data, err := read(r, "required")
	if err != nil {
		return web.Fail(err)
	}
	collection := models.Collection{
		Name: data.String("name"), Description: data.StringOrNil("description"), Color: data.StringOrNil("color"),
		CreatedBy: tenant.Author(r),
	}
	customer, err := customers.Chosen(r, data, nil, true)
	if err != nil {
		return web.Fail(err)
	}
	err = tenant.CreateWithSlug(r, "collections", collection.Name, "collection", func(ctx context.Context, slug string) error {
		collection.Slug, collection.ID = slug, 0
		collection.CustomerID, collection.Restricted = customer, customer != nil
		if err := tenant.Create(ctx, &collection); err != nil {
			return err
		}

		return customers.Moved(ctx, models.CollectionSubject, collection.ID, audit.OfCollection(&collection), nil, customer, db.Values{})
	})
	if err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}

	return show(r, may, &collection, api.Created)
}

func Update(r *web.Request) *web.Response {
	collection, may, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := may.MustEdit(models.CollectionSubject, collection.ID); err != nil {
		return web.Fail(err)
	}
	data, err := read(r, "sometimes")
	if err != nil {
		return web.Fail(err)
	}

	changes := db.Values{}
	for _, field := range []string{"name", "description", "color"} {
		if value, ok := data.Get(field); ok {
			changes[field] = value
		}
	}
	customer, err := customers.Chosen(r, data, collection.CustomerID, false)
	if err != nil {
		return web.Fail(err)
	}
	err = db.Transaction(r, func(ctx context.Context) error {
		if err := customers.Moved(ctx, models.CollectionSubject, collection.ID, audit.OfCollection(collection), collection.CustomerID, customer, changes); err != nil {
			return err
		}

		return model.Update(ctx, collection, changes)
	})
	if err != nil {
		return web.Fail(err)
	}
	if may, err = permissions.Of(r); err != nil {
		return web.Fail(err)
	}

	return show(r, may, collection, api.OK)
}

// Destroy leaves what is in the folder out of any, unless it is restricted: then it would
// open to everybody. It stays where it is, and only administrators see it, until one of
// them files it somewhere else or restores the folder.
func Destroy(r *web.Request) *web.Response {
	collection, _, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	err = db.Transaction(r, func(ctx context.Context) error {
		if !collection.Restricted {
			for _, table := range []string{"dashboards", "widgets", "datasets"} {
				_, err := db.Table(table).WhereEq("organization_id", tenant.Organization(ctx).ID).
					WhereEq("collection_id", collection.ID).Update(ctx, db.Values{"collection_id": nil})
				if err != nil {
					return err
				}
			}
		}
		if err := permissions.Forget(ctx, models.CollectionSubject, collection.ID); err != nil {
			return err
		}

		return model.Update(ctx, collection, db.Values{"deleted_at": date.Now(ctx), "deleted_by": tenant.Author(ctx)})
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func read(r *web.Request, name string) (input.Data, error) {
	data, err := input.Read(r)
	if err != nil {
		return data, err
	}

	return data.Validate(r,
		input.F("name", name+"|string|max:120"),
		input.F("description", "sometimes|nullable|string|max:2000"),
		input.F("color", "sometimes|nullable|string", input.In(models.Colors...)),
		input.F(customers.Field, "sometimes|nullable|string|max:26"),
	)
}

func find(r *web.Request) (*models.Collection, *permissions.Permissions, error) {
	may, err := permissions.Of(r)
	if err != nil {
		return nil, nil, err
	}
	collection, err := content.Find[models.Collection](r, may, r.PathValue("ulid"))

	return collection, may, err
}

func show(ctx context.Context, may *permissions.Permissions, collection *models.Collection, answer func(any) *web.Response) *web.Response {
	shown, err := summaries(ctx, may, *collection)
	if err != nil {
		return web.Fail(err)
	}

	return answer(shown[0])
}

func summaries(ctx context.Context, may *permissions.Permissions, collections ...models.Collection) ([]summary, error) {
	items := make([]content.Item, len(collections))
	ids := make([]int64, len(collections))
	for i := range collections {
		items[i].ID, ids[i] = collections[i].ID, collections[i].ID
	}
	details, err := content.Describe(ctx, may, models.CollectionKind, items...)
	if err != nil {
		return nil, err
	}
	dashboards, err := count[models.Dashboard](ctx, may, ids)
	if err != nil {
		return nil, err
	}
	widgets, err := count[models.Widget](ctx, may, ids)
	if err != nil {
		return nil, err
	}
	datasets, err := count[models.Dataset](ctx, may, ids)
	if err != nil {
		return nil, err
	}

	of := make([]*int64, len(collections))
	for i := range collections {
		of[i] = collections[i].CustomerID
	}
	names, err := customers.Names(ctx, of)
	if err != nil {
		return nil, err
	}

	shown := make([]summary, len(collections))
	for i := range collections {
		c := &collections[i]
		shown[i] = summary{
			ULID: c.ULID, Permissions: may.Abilities(models.CollectionSubject, c.ID),
			Name: c.Name, Slug: c.Slug, Description: c.Description, Color: c.Color, Restricted: c.Restricted,
			Counts:    counts{dashboards[c.ID], widgets[c.ID], datasets[c.ID]},
			CreatedAt: api.Time(&c.CreatedAt), UpdatedAt: api.Time(&c.UpdatedAt),
			Marks: details[i].Marks,
		}
		if c.CustomerID != nil {
			shown[i].Customer = names[*c.CustomerID]
		}
	}

	return shown, nil
}

// count is how many of a kind each collection has, of the ones the member may know of.
func count[M any](ctx context.Context, may *permissions.Permissions, collections []int64) (map[int64]int64, error) {
	if len(collections) == 0 {
		return nil, nil
	}
	in, err := content.Query[M](ctx, may).WhereIn("collection_id", collections).Pluck[int64](ctx, "collection_id")
	counted := map[int64]int64{}
	for _, collection := range in {
		counted[collection]++
	}

	return counted, err
}
