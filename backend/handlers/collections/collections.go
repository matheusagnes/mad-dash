// Package collections manages the folders of dashboards, widgets and models.
package collections

import (
	"context"
	"net/http"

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
	// ParentULID is the folder that it is in, when who asks may know of that one.
	ParentULID *string `json:"parentUlid"`
	Official   bool    `json:"official"`
	// Person is whose folder it is, for the ones that are of somebody.
	Person    *person         `json:"person,omitzero"`
	Customer  *customers.Name `json:"customer,omitzero"`
	Counts    counts          `json:"counts"`
	CreatedAt *string         `json:"createdAt"`
	UpdatedAt *string         `json:"updatedAt"`
	content.Marks
}

type person struct {
	ULID string `json:"ulid"`
	Name string `json:"name"`
	You  bool   `json:"you"`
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
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	collection := models.Collection{
		Name: data.String("name"), Description: data.StringOrNil("description"), Color: data.StringOrNil("color"),
		Official: data.Bool("official"), CreatedBy: tenant.Author(r),
	}
	if err := mustDeclare(r, data, false); err != nil {
		return web.Fail(err)
	}
	var around *models.Collection
	if ulid := data.String("parentUlid"); ulid != "" {
		if around, err = may.Collection(r, ulid); err != nil {
			return web.Fail(err)
		}
		collection.ParentID = &around.ID
	}
	if collection.CustomerID, err = customers.ChosenIn(r, data, around, nil, true); err != nil {
		return web.Fail(err)
	}
	if err := create(r, &collection); err != nil {
		return web.Fail(err)
	}
	// What the member may do in it depends on the folder that it is in.
	if may, err = permissions.Of(r); err != nil {
		return web.Fail(err)
	}

	return show(r, may, &collection, api.Created)
}

func create(ctx context.Context, collection *models.Collection) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		if collection.ParentID != nil {
			if err := permissions.MustFit(ctx, 0, *collection.ParentID); err != nil {
				return err
			}
		}
		customer := collection.CustomerID
		collection.Restricted = collection.Restricted || customer != nil

		return tenant.CreateWithSlug(ctx, "collections", collection.Name, "collection", func(ctx context.Context, slug string) error {
			collection.Slug, collection.ID = slug, 0
			if err := tenant.Create(ctx, collection); err != nil {
				return err
			}

			return customers.Moved(ctx, models.CollectionSubject, collection.ID, audit.OfCollection(collection), nil, customer, db.Values{})
		})
	})
}

// StoreMine gives the folder of who asks, and makes it the first time.
func StoreMine(r *web.Request) *web.Response {
	user := r.User[models.User]()
	collection, err := tenant.WithTrash[models.Collection](r).WhereEq("person_id", user.ID).First(r)
	if db.IsNotFound(err) {
		collection = models.Collection{Name: user.Name, PersonID: &user.ID, Restricted: true, CreatedBy: tenant.Author(r)}
		err = create(r, &collection)
	}
	if err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}

	return show(r, may, &collection, api.OK)
}

// mustDeclare leaves to administrators to say what the organization goes by.
func mustDeclare(ctx context.Context, data input.Data, now bool) error {
	if !data.Has("official") || data.Bool("official") == now || tenant.Role(ctx).Includes(models.Admin) {
		return nil
	}

	return api.Fail(http.StatusForbidden, api.AuthForbidden, "Only an administrator says which folders are official.",
		map[string]string{"requiredRole": string(models.Admin)})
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

	if err := mustDeclare(r, data, collection.Official); err != nil {
		return web.Fail(err)
	}
	changes := db.Values{}
	for _, field := range []string{"name", "description", "color", "official"} {
		if value, ok := data.Get(field); ok {
			changes[field] = value
		}
	}
	err = db.Transaction(r, func(ctx context.Context) error {
		if data.Has("parentUlid") {
			if err := moveFolder(ctx, may, collection, data.String("parentUlid"), data.Bool("confirmAccess")); err != nil {
				return err
			}
		}
		if data.Has(customers.Field) {
			if err := ofCustomer(ctx, collection, data); err != nil {
				return err
			}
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

// moveFolder puts a folder, with all that is in it, inside of another one, or of none. It runs
// in a transaction.
func moveFolder(ctx context.Context, may *permissions.Permissions, collection *models.Collection, parent string, confirmed bool) error {
	if collection.PersonID != nil {
		return ofSomebody()
	}
	if err := tenant.Lock(ctx); err != nil {
		return err
	}
	move, err := content.Into(ctx, may, parent, models.CollectionKind, collection.ID, collection.ParentID)
	if err != nil {
		return err
	}
	customer := collection.CustomerID // it is still theirs when it is in no other
	if move.To != nil {
		if err := permissions.MustFit(ctx, collection.ID, *move.To); err != nil {
			return err
		}
		around, err := tenant.Query[models.Collection](ctx).WhereEq("id", *move.To).First(ctx)
		if err != nil {
			return err
		}
		customer = around.CustomerID
	}
	if err := content.MustConfirm(move.Opens, confirmed); err != nil {
		return err
	}

	return move.Write(ctx, audit.OfCollection(collection), func(ctx context.Context) error {
		if err := customers.Rehome(ctx, collection, customer); err != nil {
			return err
		}

		return model.Update(ctx, collection, db.Values{"parent_id": move.To})
	})
}

// ofCustomer changes whose a folder is, and the ones in it. It runs in a transaction.
func ofCustomer(ctx context.Context, collection *models.Collection, data input.Data) error {
	if collection.PersonID != nil {
		return ofSomebody()
	}
	if err := tenant.Lock(ctx); err != nil {
		return err
	}
	var around *models.Collection
	if collection.ParentID != nil {
		found, err := tenant.WithTrash[models.Collection](ctx).WhereEq("id", *collection.ParentID).First(ctx)
		if err != nil {
			return err
		}
		around = &found
	}
	customer, err := customers.ChosenIn(ctx, data, around, collection.CustomerID, false)
	if err != nil {
		return err
	}

	return customers.Rehome(ctx, collection, customer)
}

func ofSomebody() error {
	return api.Fail(http.StatusConflict, api.VersionConflict, "The folder of a person stays where it is.", map[string]string{"reason": "personal_folder"})
}

func Destroy(r *web.Request) *web.Response {
	collection, _, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := destroy(r, collection); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// destroy leaves what is in the folder in the one around it, or in none, unless it is
// restricted: then it would open to more people. It stays where it is, and only administrators
// see it, until one of them files it somewhere else or restores the folder.
func destroy(ctx context.Context, collection *models.Collection) error {
	if collection.PersonID != nil {
		return ofSomebody()
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		if !collection.Restricted {
			for table, column := range map[string]string{
				"dashboards": "collection_id", "widgets": "collection_id", "datasets": "collection_id", "collections": "parent_id",
			} {
				_, err := db.Table(table).WhereEq("organization_id", tenant.Organization(ctx).ID).
					WhereEq(column, collection.ID).Update(ctx, db.Values{column: collection.ParentID})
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
		input.F("parentUlid", "sometimes|nullable|string|max:26"),
		input.F("official", "sometimes|boolean"),
		input.F("confirmAccess", "sometimes|boolean"),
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
	parents, people, err := around(ctx, may, collections)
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
			Marks: details[i].Marks, Official: c.Official,
		}
		if c.ParentID != nil {
			shown[i].ParentULID = parents[*c.ParentID]
		}
		if c.PersonID != nil {
			shown[i].Person = people[*c.PersonID]
		}
		if c.CustomerID != nil {
			shown[i].Customer = names[*c.CustomerID]
		}
	}

	return shown, nil
}

// around finds the folders that the collections are in, and the people that some are of.
func around(ctx context.Context, may *permissions.Permissions, collections []models.Collection) (map[int64]*string, map[int64]*person, error) {
	var folders, users []int64
	for i := range collections {
		if parent := collections[i].ParentID; parent != nil {
			folders = append(folders, *parent)
		}
		if of := collections[i].PersonID; of != nil {
			users = append(users, *of)
		}
	}
	parents, people := map[int64]*string{}, map[int64]*person{}
	if folders != nil {
		found, err := content.Query[models.Collection](ctx, may).WhereIn("id", folders).Get(ctx)
		if err != nil {
			return nil, nil, err
		}
		for i := range found {
			parents[found[i].ID] = &found[i].ULID
		}
	}
	if users != nil {
		found, err := model.Query[models.User]().WhereIn("id", users).Get(ctx)
		if err != nil {
			return nil, nil, err
		}
		for i := range found {
			people[found[i].ID] = &person{found[i].ULID, found[i].Name, found[i].ID == tenant.UserID(ctx)}
		}
	}

	return parents, people, nil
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
