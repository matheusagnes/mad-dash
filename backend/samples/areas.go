package samples

import (
	"context"
	"maps"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/engine/kit"
	"app/models"
	"app/permissions"
	"app/sources"
	"app/tenant"
)

// Area is a table of the example business, and the columns that a kit needs of it.
type Area struct {
	Table                                   string
	Date, Value, Group, Status, StatusValue string
	Currency                                string
}

// Areas are by the names of the kits.
var Areas = map[string]Area{
	kit.Sales:       {Table: "orders", Date: "order_date", Value: "total", Group: "seller", Status: "status", StatusValue: "paid", Currency: "BRL"},
	kit.Invoicing:   {Table: "invoices", Date: "issue_date", Value: "amount", Group: "customer", Status: "status", StatusValue: "issued", Currency: "BRL"},
	kit.Receivables: {Table: "receivables", Date: "due_date", Value: "balance", Group: "customer", Currency: "BRL"},
	kit.Payables:    {Table: "bills", Date: "due_date", Value: "balance", Group: "supplier", Currency: "BRL"},
	kit.Cash:        {Table: "movements", Date: "movement_date", Value: "amount", Group: "category", Currency: "BRL"},
	kit.Operations:  {Table: "jobs", Date: "job_date", Value: "hours", Group: "team", Status: "status", StatusValue: "done"},
	kit.Tickets:     {Table: "tickets", Date: "opened_on", Value: "hours_to_solve", Group: "topic"},
	kit.People:      {Table: "people", Date: "hired_on", Value: "salary", Group: "department", Status: "status", StatusValue: "active", Currency: "BRL"},
}

// InstallArea gives the example of a kit, as people left it, or makes it with build when there is none.
func InstallArea(ctx context.Context, databases *sources.Databases, may *permissions.Permissions, name, locale string, build func(context.Context, *models.DataSource) (*models.Dashboard, error)) (*models.Dashboard, error) {
	var board *models.Dashboard
	var written *string
	err := db.Transaction(ctx, func(ctx context.Context) (err error) {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		organization, err := model.Query[models.Organization]().WhereEq("id", tenant.Organization(ctx).ID).First(ctx)
		if err != nil {
			return err
		}
		ids, err := registeredIn(&organization)
		if err != nil {
			return err
		}
		source, undo, err := open(ctx, databases, may, ids, locale)
		if err != nil {
			return err
		}
		defer func() {
			if err != nil {
				undo()
			}
		}()
		if source.ID == ids.Source {
			board, err = one(tenant.Query[models.Dashboard](ctx).WhereEq("id", ids.Areas[name]).First(ctx))
			if err != nil || board != nil && may.SeeContent(permissions.Place{Collection: board.CollectionID}) {
				return err
			}
		}
		if board, err = build(ctx, source); err != nil {
			return err
		}
		ids.Source, ids.Areas = source.ID, maps.Clone(ids.Areas)
		if ids.Areas == nil {
			ids.Areas = map[string]int64{}
		}
		ids.Areas[name] = board.ID
		written, err = register(ctx, &organization, ids)

		return err
	})
	if err != nil {
		return nil, err
	}
	if written != nil {
		tenant.Organization(ctx).Settings = written
	}

	return board, nil
}
