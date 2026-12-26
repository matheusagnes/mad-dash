package customers

import (
	"context"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/audit"
	"app/input"
	"app/models"
	"app/permissions"
	"app/tenant"
)

// ChosenIn is Chosen for a folder. One that is in another is of the customer of that one, and
// is not told to be of anybody else.
func ChosenIn(ctx context.Context, data input.Data, around *models.Collection, from *int64, isNew bool) (*int64, error) {
	if around == nil {
		return Chosen(ctx, data, from, isNew)
	}
	if !data.Has(Field) {
		return around.CustomerID, nil
	}
	said, err := Chosen(ctx, data, from, isNew)
	if err != nil {
		return nil, err
	}
	if !same(said, around.CustomerID) {
		return nil, refuse(Field, "nested", "This is of the customer of the collection around it.")
	}

	return said, nil
}

// CreateFolder stores a new folder, with a slug of its name when it has none. The one that it is
// in has said whose it is.
func CreateFolder(ctx context.Context, folder *models.Collection) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		if folder.ParentID != nil {
			if err := permissions.MustFit(ctx, 0, *folder.ParentID); err != nil {
				return err
			}
		}
		customer := folder.CustomerID
		folder.Restricted = folder.Restricted || customer != nil
		save := func(ctx context.Context, slug string) error {
			folder.Slug, folder.ID = slug, 0
			if err := tenant.Create(ctx, folder); err != nil {
				return err
			}

			return Moved(ctx, models.CollectionSubject, folder.ID, audit.OfCollection(folder), nil, customer, db.Values{})
		}
		if folder.Slug != "" {
			return save(ctx, folder.Slug)
		}

		return tenant.CreateWithSlug(ctx, "collections", folder.Name, "collection", save)
	})
}

// Rehome gives a folder, with all the ones in it, to a customer or to none. It runs in a
// transaction. Only administrators take something from one to another.
func Rehome(ctx context.Context, folder *models.Collection, to *int64) error {
	if same(folder.CustomerID, to) {
		return nil
	}
	if !tenant.Role(ctx).Includes(models.Admin) {
		return api.Fail(http.StatusForbidden, api.AuthForbidden, "Only an administrator changes whose a collection is.",
			map[string]string{"requiredRole": string(models.Admin)})
	}
	folders, err := permissions.Folders(ctx)
	if err != nil {
		return err
	}
	// The ones in the trash too, or they would come back as of the other customer.
	found, err := tenant.WithTrash[models.Collection](ctx).WhereIn("id", permissions.Within(folders, folder.ID)).OrderBy("id").Get(ctx)
	if err != nil {
		return err
	}
	for i := range found {
		inner := &found[i]
		if inner.ID == folder.ID {
			inner = folder
		}
		values := db.Values{}
		if err := Moved(ctx, models.CollectionSubject, inner.ID, audit.OfCollection(inner), inner.CustomerID, to, values); err != nil {
			return err
		}
		if len(values) == 0 {
			continue
		}
		if err := model.Update(ctx, inner, values); err != nil {
			return err
		}
	}

	return nil
}

func same(a, b *int64) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

// Shown is what groups of customers would read whole, of the connections of a card or of the
// cards in a folder.
func Shown(ctx context.Context, kind models.Kind, id int64, groups []int64) ([]Whole, error) {
	cards := tenant.Query[models.Widget](ctx)
	switch kind {
	case models.WidgetKind:
		cards = cards.WhereEq("id", id)
	case models.DashboardKind: // the others that it shows stay where they are
		cards = cards.WhereEq("dashboard_id", id)
	case models.CollectionKind:
		folders, err := permissions.Folders(ctx)
		if err != nil {
			return nil, err
		}
		cards = cards.WhereIn("collection_id", permissions.Within(folders, id))
	default:
		return nil, nil
	}
	readings, err := Readings(ctx, groups)
	if err != nil || len(readings) == 0 {
		return nil, err
	}

	return opened(ctx, tenant.Query[models.DataSource](ctx).WhereIn("id", cards.Select("data_source_id")), readings)
}

// opened is what the groups would read whole of the connections that are of nobody.
func opened(ctx context.Context, query *model.Builder[models.DataSource], readings []Reading) ([]Whole, error) {
	sources, err := query.WhereNull("customer_id").OrderBy("name").Get(ctx)
	if err != nil {
		return nil, err
	}
	var opened []Whole
	for i := range sources {
		now, err := RowsOf(ctx, &sources[i])
		if err != nil {
			return nil, err
		}
		opened = append(opened, now.Opened(nil, readings)...)
	}

	return opened, nil
}
