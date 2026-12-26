package sources

import (
	"context"
	"slices"
	"time"

	"app/engine/lake"
	"app/engine/transport"
	"app/models"
	"app/tenant"
)

// lakeTables are the ones that the lake of the organization has published.
func lakeTables(ctx context.Context) ([]models.LakeTable, error) {
	return tenant.Query[models.LakeTable](ctx).WhereNotNull("published_at").WhereNotNull("fields").OrderBy("name").Get(ctx)
}

// lakeSchema is written down when a table is published, so nothing has to ask the engine.
func lakeSchema(ctx context.Context) (*transport.Schema, error) {
	published, err := lakeTables(ctx)
	if err != nil {
		return nil, err
	}
	schema := &transport.Schema{Engine: transport.Lake, Tables: make([]transport.Table, len(published))}
	for i, one := range published {
		table := transport.Table{Name: one.Name, Type: "table", RowCount: one.Rows, Columns: []transport.Field{}, Indexes: []transport.Index{}}
		for _, field := range one.Fields.V {
			if ForAModel(ctx) && isPersonal(&one, field) {
				continue
			}
			table.Columns = append(table.Columns, transport.Field{Name: field.Name, Type: field.Type, IsPrimary: one.HasKey(field.Name), AllowNull: true})
		}
		schema.Tables[i] = table
	}

	return schema, nil
}

type reader struct{}

// WithoutPersonal is for what a language model asks: in the lake, a column with the personal data
// of people as it is does not exist for it, whatever the person who it works for may read.
func WithoutPersonal(ctx context.Context) context.Context {
	return context.WithValue(ctx, reader{}, true)
}

// ForAModel tells whether the context is one of WithoutPersonal.
func ForAModel(ctx context.Context) bool { return ctx.Value(reader{}) != nil }

// isPersonal looks at what was published and at what was chosen since, which may know better.
func isPersonal(table *models.LakeTable, field lake.Field) bool {
	return field.Open != "" || slices.ContainsFunc(table.Columns.V, func(column lake.Column) bool {
		return column.Name == field.Name && column.Personal != "" && column.Treatment == lake.Keep
	})
}

func personalOf(ctx context.Context) ([]transport.Hidden, error) {
	if !ForAModel(ctx) {
		return nil, nil
	}
	published, err := lakeTables(ctx)
	hidden := []transport.Hidden{}
	for i := range published {
		for _, field := range published[i].Fields.V {
			if isPersonal(&published[i], field) {
				hidden = append(hidden, transport.Hidden{Table: published[i].Name, Column: field.Name})
			}
		}
	}

	return hidden, err
}

// lakeVersion changes with each publication, and when a person is erased.
type lakeVersion struct {
	At   time.Time
	Rows *int64
}

// lakeVersions say when an answer from before is not one for now.
func lakeVersions(ctx context.Context, source *models.DataSource) (map[string]lakeVersion, error) {
	if source.Engine != transport.Lake {
		return nil, nil
	}
	published, err := lakeTables(ctx)
	if err != nil {
		return nil, err
	}
	versions := map[string]lakeVersion{}
	for _, one := range published {
		versions[one.Name] = lakeVersion{*one.PublishedAt, one.Rows}
	}

	return versions, nil
}
