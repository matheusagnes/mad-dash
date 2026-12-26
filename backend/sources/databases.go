package sources

import (
	"context"
	"errors"
	"net/http"

	"go.laravel.com/db"

	"app/api"
	"app/models"
	"app/tenant"
)

// ReadsOwn tells whether whoever reads gets the database of a customer in place of this one.
// Then nothing that was made of this one, like the copy of a model, is for them.
func ReadsOwn(ctx context.Context, source *models.DataSource) bool {
	return source.PerCustomer && (tenant.DatabaseOf(ctx) != 0 || !tenant.IsStaff(ctx))
}

// Answering is the connection that answers in place of this one, which is itself while customers
// have no databases of their own. The rules, the names and the SQL are of this one, and
// everything that comes from there is of the other: the answers that are kept, the history,
// the limits. Only somebody of the organization gets the rows of this one: whoever has no
// database gets an error, and not the rows of others.
func Answering(ctx context.Context, source *models.DataSource) (*models.DataSource, error) {
	if !ReadsOwn(ctx, source) {
		return source, nil
	}
	none := api.Fail(http.StatusUnprocessableEntity, api.CustomerWithoutDatabase, "There is no data for this customer here yet.")
	customer := tenant.DatabaseOf(ctx)
	if customer == 0 {
		return nil, none
	}
	organization := tenant.Organization(ctx).ID
	// The other has to be of this customer still, whatever was chosen before.
	target, err := tenant.Query[models.DataSource](ctx).WhereEq("customer_id", customer).WhereEq("engine", source.Engine).
		WhereEq("per_customer", false).
		WhereIn("id", db.Table("customer_databases").WhereEq("organization_id", organization).
			WhereEq("data_source_id", source.ID).WhereEq("customer_id", customer).Select("target_id")).
		WhereIn("customer_id", db.Table("customers").WhereEq("organization_id", organization).WhereNull("archived_at").Select("id")).
		First(ctx)
	switch {
	case db.IsNotFound(err):
		return nil, none
	case err != nil:
		return nil, err
	case target.RowSecurityEnabled:
		// Its rules are about who reads it by itself, and nobody applied them here.
		return nil, errors.Join(errors.New("sources: the database of a customer has rules of its own"), none)
	}

	return &target, nil
}
