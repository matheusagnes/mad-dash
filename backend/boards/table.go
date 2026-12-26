package boards

import (
	"context"
	"net/http"

	"app/api"
	"app/catalog"
	"app/engine/meaning"
	"app/models"
	"app/semantic"
	"app/services"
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
	metadata, err := catalog.Of(ctx, source.ID)
	if err != nil {
		return nil, err
	}
	for _, table := range schema.Tables {
		if table.Name != name {
			continue
		}
		var columns []meaning.Column
		for _, column := range table.Columns {
			columns = append(columns, meaning.Column{
				Name: column.Name, Native: column.Type, NotAdditive: metadata[source.ID].Column(name, column.Name).NotAdditive,
			})
		}
		definition := meaning.Explore(name, columns)
		if len(definition.Fields) == 0 {
			return nil, refuse("has no column that can be explored.", "table_not_explorable")
		}

		return semantic.Unsaved(source, name, definition)
	}

	return nil, refuse("does not exist in this connection.", "table_not_found")
}
