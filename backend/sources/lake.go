package sources

import (
	"context"
	"time"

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
			table.Columns = append(table.Columns, transport.Field{Name: field.Name, Type: field.Type, IsPrimary: one.HasKey(field.Name), AllowNull: true})
		}
		schema.Tables[i] = table
	}

	return schema, nil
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
