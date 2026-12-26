package rowaccess

import (
	"context"
	"slices"

	"go.laravel.com/db"

	"app/engine/sqlgen"
	"app/engine/transport"
	"app/models"
	"app/permissions"
	"app/tenant"
)

type goingKey struct{}

// GoingTo returns the context of something that leaves the organization in a dashboard of a
// customer, or of none. What was copied to the lake from another customer is not in it, whoever
// shows it: the lake is one data source, so whose its tables are is only known here.
func GoingTo(ctx context.Context, customer *models.Customer) context.Context {
	var id int64
	if customer != nil {
		id = customer.ID
	}

	return context.WithValue(ctx, goingKey{}, id)
}

// others are the tables of the lake that are not for the member: the ones that came from a data
// source that they may not know of, or whose rows have rules, which a copy does not. A visitor
// sees what somebody who may decided to show, so only the second is about them, and whose
// customer it is.
func others(ctx context.Context) ([]string, error) {
	all := tenant.Role(ctx).Includes(models.Admin)
	customer, leaves := ctx.Value(goingKey{}).(int64)
	if all && !leaves {
		return nil, nil
	}
	tables, err := db.Select[struct {
		Name         string
		DataSourceID int64
		CustomerID   *int64
		Ruled        bool
	}](ctx, `SELECT t.name, t.data_source_id, s.customer_id, s.row_security_enabled AS ruled
		FROM lake_tables t JOIN data_sources s ON s.id = t.data_source_id
		WHERE t.organization_id = ?`, tenant.Organization(ctx).ID)
	if err != nil || len(tables) == 0 {
		return nil, err
	}
	var may *permissions.Permissions
	if !all && tenant.UserID(ctx) != 0 {
		if may, err = permissions.Of(ctx); err != nil {
			return nil, err
		}
	}
	var names []string
	for _, table := range tables {
		if leaves && table.CustomerID != nil && *table.CustomerID != customer ||
			!all && (table.Ruled || may != nil && !may.See(models.DataSourceSubject, table.DataSourceID)) {
			names = append(names, table.Name)
		}
	}

	return names, nil
}

// ofLake is others for a data source, which has none when it is not the lake.
func ofLake(ctx context.Context, source *models.DataSource) ([]string, error) {
	if source.Engine != transport.Lake {
		return nil, nil
	}

	return others(ctx)
}

// LakeOfOthers is the lake, when it has tables that are not for the member, and nil otherwise.
func LakeOfOthers(ctx context.Context) (*models.DataSource, error) {
	hidden, err := others(ctx)
	if err != nil || len(hidden) == 0 {
		return nil, err
	}
	lake, err := tenant.Query[models.DataSource](ctx).WhereEq("engine", models.LakeEngine).First(ctx)
	if db.IsNotFound(err) {
		return nil, nil
	}

	return &lake, err
}

// lakeRows opens the tables of the lake that are for the member.
func lakeRows(ctx context.Context, hidden []string) ([]sqlgen.TableRows, error) {
	names, err := tenant.Query[models.LakeTable](ctx).OrderBy("name").Pluck[string](ctx, "name")
	if err != nil {
		return nil, err
	}
	var rows []sqlgen.TableRows
	for _, name := range names {
		if !slices.Contains(hidden, name) {
			rows = append(rows, sqlgen.TableRows{Name: name, All: true})
		}
	}

	return rows, nil
}
