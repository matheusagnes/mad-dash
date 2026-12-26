package ready

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"go.laravel.com/db"

	"app/api"
	"app/audit"
	"app/customers"
	"app/models"
	"app/permissions"
	"app/solutions"
	"app/tenant"
)

// Key is where the dashboard of the accounts of a service in a data source is remembered.
func Key(service, source string) string {
	return "ready-" + strings.ReplaceAll(service, "_", "-") + "-" + strings.ToLower(source)
}

// Make gives the dashboard of the accounts of a service, and makes it when there is none. One that is
// there stays as it is: somebody may have changed it.
func Make(ctx context.Context, may *permissions.Permissions, of *models.DataSource, service string, tables map[string]string, language, currency string, secret []byte) (*solutions.Opened, error) {
	document, err := Document(service, tables, language, currency)
	if err != nil {
		return nil, err
	}
	if document == nil {
		return nil, api.NotFound()
	}
	var made *solutions.Opened
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		key := Key(service, of.ULID)
		there, err := solutions.Made(ctx, may, key)
		if err != nil {
			return err
		}
		if len(there[key]) > 0 {
			made = &there[key][0]

			return nil
		}
		hidden, err := solutions.Stands(ctx, key)
		if err != nil {
			return err
		}
		if hidden {
			return api.Fail(http.StatusConflict, api.ConnectorDashboardHidden, "There is a dashboard of this service already. Ask who takes care of it for access.")
		}
		// Somebody deleted it, so it is made again and not brought back in pieces.
		if err := solutions.Forget(ctx, key); err != nil {
			return err
		}
		install := solutions.Install{Document: document, Mapping: map[string]any{source: of.ULID}, Key: key}
		if of.CustomerID != nil {
			if install.Collection, err = folder(ctx, may, *of.CustomerID); err != nil {
				return err
			}
		}
		plan, err := install.Plan(ctx, may, secret)
		if err != nil {
			return err
		}
		if !plan.CanApply {
			return fmt.Errorf("the dashboard of %s is wrong: %s", service, wrongIn(plan))
		}
		result, err := install.Apply(ctx, may, secret, plan.ReviewToken)
		if err == nil {
			made = &result.Dashboards[0]
		}

		return err
	})

	return made, err
}

func wrongIn(plan *solutions.Plan) string {
	var wrong []string
	for _, entry := range plan.Entries {
		if entry.Status == solutions.Conflict {
			wrong = append(wrong, entry.Key+" "+*entry.Reason)
		}
	}

	return strings.Join(wrong, ", ")
}

// folder is a collection of the customer, because the people of a customer see nothing that is in none.
func folder(ctx context.Context, may *permissions.Permissions, customer int64) (*int64, error) {
	collections, err := tenant.Query[models.Collection](ctx).WhereEq("customer_id", customer).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	for i := range collections {
		if may.Edit(models.CollectionSubject, collections[i].ID) {
			return &collections[i].ID, nil
		}
	}
	of, err := tenant.Query[models.Customer](ctx).WhereEq("id", customer).First(ctx)
	if err != nil {
		return nil, err
	}
	collection := models.Collection{Name: of.Name, CreatedBy: tenant.Author(ctx), CustomerID: &customer, Restricted: true}
	err = tenant.CreateWithSlug(ctx, "collections", collection.Name, "collection", func(ctx context.Context, slug string) error {
		collection.Slug = slug

		return tenant.Create(ctx, &collection)
	})
	if err != nil {
		return nil, err
	}

	return &collection.ID, customers.Moved(ctx, models.CollectionSubject, collection.ID, audit.OfCollection(&collection), nil, &customer, db.Values{})
}
