// Package catalog is what is known of the tables of the customers without asking their
// databases: the ones there are, as they were last read, and how to show them. Nothing
// here changes what a query answers.
package catalog

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"fmt"
	"slices"

	"go.laravel.com/model"

	"app/engine/meaning"
	"app/engine/transport"
	"app/models"
	"app/permissions"
	"app/tenant"
)

// Sources reads the data sources that the member may know of.
func Sources(ctx context.Context, may *permissions.Permissions) *model.Builder[models.DataSource] {
	return permissions.Except(tenant.Query[models.DataSource](ctx), may, models.DataSourceSubject, "id")
}

// Tables reads the ones of a source.
func Tables(ctx context.Context, source *models.DataSource) *model.Builder[models.BrowseTable] {
	return tenant.Query[models.BrowseTable](ctx).WhereEq("data_source_id", source.ID)
}

// Metadata is how to show the tables of a data source. The zero value changes nothing.
type Metadata struct {
	Tables  map[string]*models.TableMetadata
	Columns map[string]map[string]*models.ColumnMetadata // by table
	// Fingerprint is another one after any change.
	Fingerprint string
}

// Meaning is what a column is, by what somebody said of its values, or else by what they were found
// to be.
func (m *Metadata) Meaning(table string, column *models.TableColumn) meaning.Column {
	of := column.Meaning()
	of.ReadAs = cmp.Or(m.Column(table, column.Name).ReadAs(), of.ReadAs)

	return of
}

// Said is the schema with what somebody said of the values of its columns.
func (m *Metadata) Said(schema *transport.Schema) *transport.Schema {
	said := *schema
	said.Tables = slices.Clone(schema.Tables)
	for i := range said.Tables {
		table := &said.Tables[i]
		table.Columns = slices.Clone(table.Columns)
		for j := range table.Columns {
			column := &table.Columns[j]
			column.ReadAs = cmp.Or(m.Column(table.Name, column.Name).ReadAs(), column.ReadAs)
		}
	}

	return &said
}

// Of reads the metadata of the sources given, with two queries for all of them.
func Of(ctx context.Context, sources ...int64) (map[int64]*Metadata, error) {
	found := map[int64]*Metadata{}
	for _, id := range sources {
		found[id] = &Metadata{Tables: map[string]*models.TableMetadata{}, Columns: map[string]map[string]*models.ColumnMetadata{}}
	}
	tables, err := tenant.Query[models.TableMetadata](ctx).WhereIn("data_source_id", sources).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	columns, err := tenant.Query[models.ColumnMetadata](ctx).WhereIn("data_source_id", sources).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	contents := map[int64][]any{}
	for i := range tables {
		t := &tables[i]
		found[t.DataSourceID].Tables[t.Table] = t
		contents[t.DataSourceID] = append(contents[t.DataSourceID], t.Summary())
	}
	for i := range columns {
		c := &columns[i]
		in := found[c.DataSourceID].Columns
		if in[c.Table] == nil {
			in[c.Table] = map[string]*models.ColumnMetadata{}
		}
		in[c.Table][c.Column] = c
		contents[c.DataSourceID] = append(contents[c.DataSourceID], c.Summary())
	}
	for id, m := range found {
		m.Fingerprint = "none"
		if contents[id] != nil {
			text, err := json.Marshal(contents[id])
			if err != nil {
				return nil, fmt.Errorf("catalog: %w", err)
			}
			sum := sha256.Sum256(text)
			m.Fingerprint = hex.EncodeToString(sum[:])
		}
	}

	return found, nil
}

// Table is empty when nobody said anything about it.
func (m *Metadata) Table(name string) *models.TableMetadata {
	if known := m.Tables[name]; known != nil {
		return known
	}

	return &models.TableMetadata{Table: name}
}

func (m *Metadata) Column(table, name string) *models.ColumnMetadata {
	if known := m.Columns[table][name]; known != nil {
		return known
	}

	return &models.ColumnMetadata{Table: table, Column: name}
}

func (m *Metadata) HiddenTables() []string {
	hidden := []string{}
	for name, table := range m.Tables {
		if table.Hidden {
			hidden = append(hidden, name)
		}
	}

	return hidden
}

func (m *Metadata) HiddenColumns(table string) int {
	hidden := 0
	for _, column := range m.Columns[table] {
		if column.Hidden {
			hidden++
		}
	}

	return hidden
}
