package semantic

import (
	"context"

	enginemodel "app/engine/model"
	"app/engine/sqlgen"
	"app/models"
	"app/rowaccess"
	"app/tenant"
)

// Known is what somebody may know of the definition of a model, and whether that is all of
// it. A model made of SQL shows its tables and columns in the SQL, so whoever has rules
// learns nothing of it.
func Known(m *sqlgen.Model, rows *sqlgen.RowScope) (definition enginemodel.Definition, whole bool) {
	definition = m.Definition()
	nothing := enginemodel.Definition{Tables: []enginemodel.Table{}, Joins: []enginemodel.Join{}, Fields: []enginemodel.Field{}, Metrics: []enginemodel.Metric{}}
	if rows == sqlgen.EveryRow {
		return definition, true
	}
	if definition.IsSQL() {
		return nothing, false
	}
	if !m.Conceals(rows) {
		return definition, true
	}
	known := nothing
	hidden := map[string]bool{}
	for _, name := range m.Hidden(rows) {
		hidden[name] = true
	}
	for _, field := range definition.Fields {
		if !hidden[field.Name] {
			known.Fields = append(known.Fields, field)
		}
	}
	for _, metric := range definition.Metrics {
		if !hidden[metric.Name] {
			known.Metrics = append(known.Metrics, metric)
		}
	}

	return known, false
}

// MustKnowAll refuses to who has something of the model hidden from them, so that nobody
// changes what they cannot see, or learns of it by writing it themselves.
func MustKnowAll(ctx context.Context, source *models.DataSource, datasets ...*models.Dataset) error {
	rows, err := rowaccess.Scope(ctx, source)
	if err != nil || rows == sqlgen.EveryRow {
		return err
	}
	for _, dataset := range datasets {
		m, err := Open(dataset)
		if err != nil {
			return err
		}
		if definition := m.Definition(); definition.IsSQL() || m.Conceals(rows) {
			return rowaccess.Refused("row_scope_hidden_parts")
		}
	}

	return nil
}

// Scopes is what the member may know of the data source of each model, by its id.
func Scopes(ctx context.Context, datasets ...models.Dataset) (map[int64]*sqlgen.RowScope, error) {
	ids := make([]int64, len(datasets))
	for i := range datasets {
		ids[i] = datasets[i].DataSourceID
	}
	sources, err := tenant.WithTrash[models.DataSource](ctx).WhereIn("id", ids).Get(ctx)
	if err != nil {
		return nil, err
	}

	return rowaccess.Known(ctx, sources...)
}
