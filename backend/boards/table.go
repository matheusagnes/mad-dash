package boards

import (
	"cmp"
	"context"
	"net/http"
	"slices"

	"go.laravel.com/db"

	"app/api"
	"app/catalog"
	"app/engine/meaning"
	"app/engine/transport"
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
	dataset, found, err := TableIn(ctx, schema.Schema, source, name)
	switch {
	case err != nil:
		return nil, err
	case !found:
		return nil, refuse("does not exist in this connection.", "table_not_found")
	case dataset == nil:
		return nil, refuse("has no column that can be explored.", "table_not_explorable")
	}

	return dataset, nil
}

// TableIn is a model of one table of a schema, which is not stored. It is nil for a table without
// a column that can be a field.
func TableIn(ctx context.Context, schema *transport.Schema, source *models.DataSource, name string) (dataset *models.Dataset, found bool, err error) {
	at := slices.IndexFunc(schema.Tables, func(table transport.Table) bool { return table.Name == name })
	if at < 0 {
		return nil, false, nil
	}
	metadata, err := catalog.Of(ctx, source.ID)
	if err != nil {
		return nil, true, err
	}
	var columns []meaning.Column
	for _, column := range schema.Tables[at].Columns {
		said := metadata[source.ID].Column(name, column.Name)
		columns = append(columns, meaning.Column{
			Name: column.Name, Native: column.Type, NotAdditive: said.NotAdditive, ReadAs: cmp.Or(said.ReadAs(), column.ReadAs),
		})
	}
	definition := meaning.Explore(name, columns)
	if len(definition.Fields) == 0 {
		return nil, true, nil
	}
	dataset, err = semantic.Unsaved(source, name, definition)

	return dataset, true, err
}

// PerCustomer tells whether some of the widgets read a connection where each customer has its own
// database.
func PerCustomer(ctx context.Context, widgets []string) (bool, error) {
	organization := tenant.Organization(ctx).ID

	return tenant.Query[models.DataSource](ctx).WhereEq("per_customer", true).
		WhereIn("id", db.Table("widgets").WhereEq("organization_id", organization).WhereIn("ulid", widgets).Select("data_source_id")).Exists(ctx)
}
