package semantic

import (
	"context"
	"slices"

	enginemodel "app/engine/model"
	"app/engine/sqlgen"
	"app/models"
	"app/rowaccess"
	"app/tenant"
	"app/versions"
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
	segments := m.HiddenSegments(rows)
	for _, segment := range definition.Segments {
		if !slices.Contains(segments, segment.Name) {
			known.Segments = append(known.Segments, segment)
		}
	}

	return known, false
}

// Names is what a question needs to know of a model, without how it is made: no SQL, no tables, no
// columns of the database, and no conditions.
func Names(definition enginemodel.Definition) enginemodel.Definition {
	named := enginemodel.Definition{
		Tables: []enginemodel.Table{}, Joins: []enginemodel.Join{}, Params: definition.Params,
		Fields: slices.Clone(definition.Fields), Metrics: slices.Clone(definition.Metrics), Segments: slices.Clone(definition.Segments),
	}
	for i := range named.Fields {
		named.Fields[i].Table, named.Fields[i].Column, named.Fields[i].Expression = "", "", ""
	}
	for i := range named.Metrics {
		named.Metrics[i].Filter = []enginemodel.Filter{}
	}
	for i := range named.Segments {
		named.Segments[i].Filter = []enginemodel.Filter{}
	}

	return named
}

// MustKnowAll refuses to who has something of the model hidden from them, so that nobody
// changes what they cannot see, or learns of it by writing it themselves.
func MustKnowAll(ctx context.Context, source *models.DataSource, datasets ...*models.Dataset) error {
	rows, err := rowaccess.Scope(ctx, source)
	if err != nil || rows == sqlgen.EveryRow {
		return err
	}
	for _, dataset := range datasets {
		closed, err := conceals(rows, dataset)
		if err != nil {
			return err
		}
		if closed {
			return rowaccess.Refused("row_scope_hidden_parts")
		}
	}

	return nil
}

func conceals(rows *sqlgen.RowScope, dataset *models.Dataset) (bool, error) {
	m, err := Open(dataset)
	if err != nil {
		return true, err
	}
	definition := m.Definition()

	return definition.IsSQL() || m.Conceals(rows), nil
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

// Past is what somebody may know of all the versions of a model.
type Past struct {
	Whole  bool     // there is nothing that they may not know
	Closed bool     // it was ever made of SQL, or cannot be read: nobody can tell what is hidden
	Hidden []string // the names of fields, metrics and segments that they may not know
}

func PastOf(ctx context.Context, dataset *models.Dataset, rows *sqlgen.RowScope) (*Past, error) {
	past := &Past{Whole: true}
	if rows == sqlgen.EveryRow {
		return past, nil
	}
	kept, err := versions.Of(ctx, models.DatasetKind, dataset.ID).Get(ctx)
	if err != nil {
		return nil, err
	}
	bodies := []string{dataset.Definition}
	for i := range kept {
		bodies = append(bodies, kept[i].Body)
	}
	for _, body := range bodies {
		m, err := Open(&models.Dataset{Definition: body})
		if err != nil {
			return &Past{Closed: true}, nil
		}
		if definition := m.Definition(); definition.IsSQL() {
			return &Past{Closed: true}, nil
		}
		past.Whole = past.Whole && !m.Conceals(rows)
		past.Hidden = append(append(past.Hidden, m.Hidden(rows)...), m.HiddenSegments(rows)...)
	}

	return past, nil
}
