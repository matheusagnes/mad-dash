package catalog

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/engine/sqlgen"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/tenant"
)

// Known is what the catalog has of a data source.
type Known struct {
	Tables int        // the ones that are not hidden
	At     *time.Time // when it was read, nil for never
}

func Summaries(ctx context.Context, sources ...models.DataSource) (map[int64]Known, error) {
	ids := make([]int64, len(sources))
	for i := range sources {
		ids[i] = sources[i].ID
	}
	schemas, err := model.Query[models.DataSourceSchema]().WhereIn("data_source_id", ids).Get(ctx)
	if err != nil {
		return nil, err
	}
	found := map[int64]Known{}
	for _, schema := range schemas {
		found[schema.DataSourceID] = Known{At: schema.IntrospectedAt}
	}
	shown, err := rowaccess.Known(ctx, sources...)
	if err != nil {
		return nil, err
	}
	for i := range sources {
		if shown[sources[i].ID] == sqlgen.EveryRow {
			continue
		}
		some, err := Search(ctx, map[int64]*sqlgen.RowScope{sources[i].ID: shown[sources[i].ID]}, "")
		if err != nil {
			return nil, err
		}
		tables, err := some.Count(ctx)
		if err != nil {
			return nil, err
		}
		found[sources[i].ID] = Known{int(tables), found[sources[i].ID].At}
		ids = slices.DeleteFunc(ids, func(id int64) bool { return id == sources[i].ID })
	}
	counts, err := visible(ctx, tenant.Query[models.BrowseTable](ctx)).WhereIn("data_source_id", ids).
		GroupBy("data_source_id").Select("data_source_id").SelectRaw("COUNT(*) AS tables").
		Get[struct {
		DataSourceID int64
		Tables       int
	}](ctx)
	if err != nil {
		return nil, err
	}
	for _, count := range counts {
		found[count.DataSourceID] = Known{count.Tables, found[count.DataSourceID].At}
	}

	return found, nil
}

// visible leaves out the tables that an administrator hid from everybody, or from who only reads.
func visible(ctx context.Context, tables *model.Builder[models.BrowseTable]) *model.Builder[models.BrowseTable] {
	hidden := db.Table("table_metadata").WhereEq("table_metadata.organization_id", tenant.Organization(ctx).ID)
	if tenant.Role(ctx).Includes(models.Editor) {
		hidden = hidden.WhereEq("table_metadata.is_hidden", true)
	} else {
		hidden = hidden.WhereGroup(func(q *db.Query) *db.Query {
			return q.WhereEq("table_metadata.is_hidden", true).OrWhereEq("table_metadata.is_internal", true)
		})
	}

	return tables.WhereNotExists(hidden.
		WhereColumn("table_metadata.data_source_id", "=", "browse_tables.data_source_id").
		WhereColumn("table_metadata.table_name", "=", "browse_tables.table_name"))
}

const shortestTerm = 2

// Search finds tables by their names and the ones of their columns. The best matches come
// first. A term that is too short gives them all. Shown is what the member may know of each
// source: a word that only a hidden column has finds nothing.
func Search(ctx context.Context, shown map[int64]*sqlgen.RowScope, term string) (*model.Builder[models.BrowseTable], error) {
	term = strings.ToLower(strings.TrimSpace(term))
	searches := utf8.RuneCountInString(term) >= shortestTerm
	var open, limited, found []int64
	for id, scope := range shown {
		if scope == sqlgen.EveryRow {
			open = append(open, id)
		} else {
			limited = append(limited, id)
		}
	}
	if len(limited) > 0 {
		tables, err := tenant.Query[models.BrowseTable](ctx).WhereIn("data_source_id", limited).Get(ctx)
		if err != nil {
			return nil, err
		}
		for i := range tables {
			scope := shown[tables[i].DataSourceID]
			if !scope.Shows(tables[i].TableTitle) {
				continue
			}
			if err := Narrow(&tables[i], scope); err != nil {
				return nil, err
			}
			if !searches || strings.Contains(tables[i].SearchText, term) {
				found = append(found, tables[i].ID)
			}
		}
	}
	query := visible(ctx, tenant.Query[models.BrowseTable](ctx)).
		WhereGroup(func(q *model.Builder[models.BrowseTable]) *model.Builder[models.BrowseTable] {
			q = q.WhereIn("data_source_id", open)
			if searches {
				q = q.WhereContains("search_text", term)
			}

			return q.OrWhereGroup(func(q *model.Builder[models.BrowseTable]) *model.Builder[models.BrowseTable] {
				return q.WhereIn("id", found)
			})
		})
	if searches {
		query = query.OrderByRaw(`CASE
			WHEN substr(lower(table_name), 1, ?) = ? THEN 0
			WHEN replace(lower(table_name), ?, '') <> lower(table_name) THEN 1
			ELSE 2 END`, utf8.RuneCountInString(term), term, term)
	}

	return query.OrderBy("table_name").OrderBy("id"), nil
}

// Narrow leaves in a table the columns that somebody may know of.
func Narrow(table *models.BrowseTable, scope *sqlgen.RowScope) error {
	if scope == sqlgen.EveryRow {
		return nil
	}
	if err := table.Keep(func(column string) bool { return scope.ShowsColumn(table.TableTitle, column) }); err != nil {
		return err
	}
	columns, err := table.Columns()
	names := []string{table.TableTitle}
	for _, column := range columns {
		names = append(names, column.Name)
	}
	table.SearchText = strings.ToLower(strings.Join(names, " "))

	return err
}

// Narrow leaves what was said of the tables and columns that somebody may know of.
func (m *Metadata) Narrow(scope *sqlgen.RowScope) {
	if scope == sqlgen.EveryRow {
		return
	}
	maps.DeleteFunc(m.Tables, func(name string, _ *models.TableMetadata) bool { return !scope.Shows(name) })
	for name, table := range m.Tables {
		if table.LabelColumn != nil && !scope.ShowsColumn(name, *table.LabelColumn) {
			table.LabelColumn = nil
		}
	}
	maps.DeleteFunc(m.Columns, func(name string, _ map[string]*models.ColumnMetadata) bool { return !scope.Shows(name) })
	for table, columns := range m.Columns {
		maps.DeleteFunc(columns, func(name string, _ *models.ColumnMetadata) bool { return !scope.ShowsColumn(table, name) })
		for _, column := range columns {
			for _, to := range []*string{column.FKKeyColumn, column.FKLabelColumn} {
				if column.FKTable != nil && (!scope.Shows(*column.FKTable) || to != nil && !scope.ShowsColumn(*column.FKTable, *to)) {
					column.FKTable, column.FKKeyColumn, column.FKLabelColumn = nil, nil, nil
				}
			}
		}
	}
}

// InLibrary leaves only the tables that the organization chose to show first.
func InLibrary(ctx context.Context, tables *model.Builder[models.BrowseTable]) *model.Builder[models.BrowseTable] {
	return tables.WhereExists(db.Table("table_metadata").
		WhereEq("table_metadata.organization_id", tenant.Organization(ctx).ID).
		WhereEq("table_metadata.in_library", true).
		WhereColumn("table_metadata.data_source_id", "=", "browse_tables.data_source_id").
		WhereColumn("table_metadata.table_name", "=", "browse_tables.table_name"))
}

// ForReaders leaves out what was said of the tables that are only for who edits content, unless
// the member does.
func (m *Metadata) ForReaders(ctx context.Context) {
	if tenant.Role(ctx).Includes(models.Editor) {
		return
	}
	maps.DeleteFunc(m.Tables, func(name string, table *models.TableMetadata) bool {
		if table.Internal {
			delete(m.Columns, name)
		}

		return table.Internal
	})
}

// Matching gives the first columns of the table that a search found, by the names they are
// shown with.
func (m *Metadata) Matching(table *models.BrowseTable, term string) ([]string, error) {
	const most = 5
	matched := []string{}
	if term = strings.ToLower(strings.TrimSpace(term)); utf8.RuneCountInString(term) < shortestTerm {
		return matched, nil
	}
	columns, err := table.Columns()
	if err != nil {
		return nil, err
	}
	for _, column := range columns {
		said := m.Column(table.TableTitle, column.Name)
		if !said.Hidden && strings.Contains(strings.ToLower(column.Name), term) && len(matched) < most {
			matched = append(matched, said.Label())
		}
	}

	return matched, nil
}

// Find gives a table of a source that the member may know of, and what was said of the
// tables there.
func Find(ctx context.Context, may *permissions.Permissions, source, name string) (*models.DataSource, *models.BrowseTable, *Metadata, error) {
	in, err := Sources(ctx, may).WhereEq("ulid", source).First(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	table, err := Tables(ctx, &in).WhereEq("table_name", name).First(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	uncounted, err := rowaccess.Uncounted(ctx, in)
	if err != nil {
		return nil, nil, nil, err
	}
	if uncounted[in.ID] {
		table.RowEstimate = nil
	}
	shown, err := rowaccess.Scope(ctx, &in)
	if err != nil {
		return nil, nil, nil, err
	}
	if !shown.Shows(name) {
		return nil, nil, nil, api.NotFound()
	}
	if err := Narrow(&table, shown); err != nil {
		return nil, nil, nil, err
	}
	known, err := Of(ctx, in.ID)
	if err != nil {
		return nil, nil, nil, err
	}
	known[in.ID].Narrow(shown)
	if known[in.ID].Table(name).Internal && !tenant.Role(ctx).Includes(models.Editor) {
		return nil, nil, nil, api.NotFound()
	}

	return &in, &table, known[in.ID], nil
}
