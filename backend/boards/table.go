package boards

import (
	"context"
	"net/http"

	"go.laravel.com/db"

	"app/api"
	"app/engine/meaning"
	"app/models"
	"app/semantic"
	"app/services"
	"app/tenant"
)

// OfTable is a model of one table of a data source, which is not stored.
func OfTable(ctx context.Context, source *models.DataSource, name string) (*models.Dataset, error) {
	schema, err := services.From(ctx).Databases.Schema(ctx, source, false)
	if err != nil {
		return nil, err
	}
	refuse := func(message, reason string) error {
		return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, `Table "`+name+`" `+message, struct {
			Field  string `json:"field"`
			Reason string `json:"reason"`
			Table  string `json:"table"`
		}{"table", reason, name})
	}
	for _, table := range schema.Tables {
		if table.Name != name {
			continue
		}
		var columns []meaning.Column
		for _, column := range table.Columns {
			columns = append(columns, meaning.Column{Name: column.Name, Native: column.Type})
		}
		definition := meaning.Explore(name, columns)
		if len(definition.Fields) == 0 {
			return nil, refuse("has no column that can be explored.", "table_not_explorable")
		}

		return semantic.Unsaved(source, name, definition)
	}

	return nil, refuse("does not exist in this connection.", "table_not_found")
}

// PerCustomer tells whether some of the widgets read a connection where each customer has its own
// database.
func PerCustomer(ctx context.Context, widgets []string) (bool, error) {
	organization := tenant.Organization(ctx).ID

	return tenant.Query[models.DataSource](ctx).WhereEq("per_customer", true).
		WhereIn("id", db.Table("widgets").WhereEq("organization_id", organization).WhereIn("ulid", widgets).Select("data_source_id")).Exists(ctx)
}
