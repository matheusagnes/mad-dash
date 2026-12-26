package datasources

import (
	"context"

	"go.laravel.com/web"

	"app/api"
	"app/customers"
	"app/engine/ordered"
	"app/input"
	"app/models"
	"app/tenant"
)

// databases says which one each customer reads in place of a connection.
type databases struct {
	PerCustomer bool       `json:"perCustomer"`
	Databases   []database `json:"databases"`
}

type database struct {
	Customer customers.Name `json:"customer"`
	// DataSource is null while the customer has none, and then its people get no data.
	DataSource *customers.Name `json:"dataSource"`
	// Choices are the connections of the customer that may answer.
	Choices []customers.Name `json:"choices"`
}

func Databases(r *web.Request) *web.Response {
	source, _, err := find(r)
	if err != nil {
		return web.Fail(err)
	}

	return showDatabases(r, source)
}

func showDatabases(ctx context.Context, source *models.DataSource) *web.Response {
	chosen, err := customers.Databases(ctx, source)
	if err != nil {
		return web.Fail(err)
	}
	all, err := tenant.Query[models.Customer](ctx).WhereNull("archived_at").OrderBy("name").Get(ctx)
	if err != nil {
		return web.Fail(err)
	}
	theirs, err := tenant.Query[models.DataSource](ctx).WhereNotNull("customer_id").OrderBy("name").Get(ctx)
	if err != nil {
		return web.Fail(err)
	}
	shown := databases{source.PerCustomer, make([]database, len(all))}
	for i, customer := range all {
		one := database{Customer: customers.Name{ULID: customer.ULID, Name: customer.Name}, Choices: []customers.Name{}}
		for j := range theirs {
			if target := &theirs[j]; *target.CustomerID == customer.ID && customers.Fits(ctx, source, target) {
				one.Choices = append(one.Choices, customers.Name{ULID: target.ULID, Name: target.Name})
			}
		}
		if target := chosen[customer.ID]; target != nil {
			one.DataSource = &customers.Name{ULID: target.ULID, Name: target.Name}
		}
		shown.Databases[i] = one
	}

	return api.OK(shown)
}

func UpdateDatabases(r *web.Request) *web.Response {
	source, _, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("perCustomer", "required|boolean"),
		input.F("databases", "sometimes|array|list|max:2000"),
		input.F("databases.*", "required|array:customerUlid,dataSourceUlid"),
		input.F("databases.*.customerUlid", "required|string|size:26|distinct"),
		input.F("databases.*.dataSourceUlid", "required|string|size:26"),
		input.F(customers.ConfirmField, "sometimes|boolean"),
	)
	if err != nil {
		return web.Fail(err)
	}
	chosen := map[*models.Customer]*models.DataSource{}
	sent, _ := data.Get("databases")
	pairs, _ := ordered.Simplify(sent).([]any)
	for _, pair := range pairs {
		one := input.NewData(pair)
		customer, err := tenant.Query[models.Customer](r).WhereEq("ulid", one.String("customerUlid")).First(r)
		if err != nil {
			return web.Fail(err)
		}
		target, err := tenant.Query[models.DataSource](r).WhereEq("ulid", one.String("dataSourceUlid")).First(r)
		if err != nil {
			return web.Fail(err)
		}
		chosen[&customer] = &target
	}
	if err := customers.Assign(r, source, data.Bool("perCustomer"), chosen, data.Bool(customers.ConfirmField)); err != nil {
		return web.Fail(err)
	}

	return showDatabases(r, source)
}
