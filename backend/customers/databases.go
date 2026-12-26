package customers

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/tenant"
)

// Reading is the context to read a connection where each customer has its own database. What is of
// a customer reads the one of that customer, whoever looks at it. The rest reads the one of who
// looks: the places are the collections that something is in, the one that counts most first.
func Reading(ctx context.Context, source *models.DataSource, places ...*int64) (context.Context, error) {
	// A visitor has the one that was written in what they came with.
	if source == nil || !source.PerCustomer || !tenant.IsStaff(ctx) && !tenant.External(ctx) {
		return ctx, nil
	}
	for _, place := range places {
		customer, err := Of(ctx, place)
		if err != nil {
			return ctx, err
		}
		if customer != nil {
			return tenant.WithDatabaseOf(ctx, customer.ID), nil
		}
	}

	return ctx, nil
}

// Reader is the customer that somebody chose to read as, or to open something to. Something of a
// customer is for that one. It is nil when neither says any.
func Reader(ctx context.Context, ulid string, place *int64) (*models.Customer, error) {
	owner, err := Of(ctx, place)
	if err != nil || ulid == "" {
		return owner, err
	}
	chosen, err := Visible(ctx).WhereEq("ulid", ulid).WhereNull("archived_at").First(ctx)
	if db.IsNotFound(err) {
		return nil, refuse(Field, "exists", "There is no such customer.")
	}
	if err != nil {
		return nil, err
	}
	if owner != nil && owner.ID != chosen.ID {
		return nil, refuse(Field, "other_customer", "This is of another customer.")
	}

	return &chosen, nil
}

// Stands tells whether what was opened to a customer still is for it: it is not archived, and the
// dashboard did not go to another one.
func Stands(ctx context.Context, customer, place *int64) (bool, error) {
	if customer == nil {
		return true, nil
	}
	owner, err := Of(ctx, place)
	if err != nil || owner != nil && owner.ID != *customer {
		return false, err
	}

	return tenant.Query[models.Customer](ctx).WhereEq("id", *customer).WhereNull("archived_at").Exists(ctx)
}

// ByID is a customer that something remembers, or nil for none.
func ByID(ctx context.Context, id *int64) (*models.Customer, error) {
	if id == nil {
		return nil, nil
	}
	found, err := tenant.Query[models.Customer](ctx).WhereEq("id", *id).First(ctx)

	return &found, err
}

// Known leaves in a list what is for nobody, or for a customer that the member may know of.
func Known[M any](ctx context.Context, rows *model.Builder[M]) *model.Builder[M] {
	return rows.WhereGroup(func(rows *model.Builder[M]) *model.Builder[M] {
		return rows.WhereNull("customer_id").OrWhereGroup(func(rows *model.Builder[M]) *model.Builder[M] {
			return rows.WhereIn("customer_id", Visible(ctx).Select("id"))
		})
	})
}
