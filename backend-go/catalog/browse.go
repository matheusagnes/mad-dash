package catalog

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"go.laravel.com/db"
	"go.laravel.com/model"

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

// visible leaves out the tables that an administrator hid.
func visible(ctx context.Context, tables *model.Builder[models.BrowseTable]) *model.Builder[models.BrowseTable] {
	return tables.WhereNotExists(db.Table("table_metadata").
		WhereEq("table_metadata.organization_id", tenant.Organization(ctx).ID).
		WhereEq("table_metadata.is_hidden", true).
		WhereColumn("table_metadata.data_source_id", "=", "browse_tables.data_source_id").
		WhereColumn("table_metadata.table_name", "=", "browse_tables.table_name"))
}

const shortestTerm = 2

// Search finds tables by their names and the ones of their columns. The best matches come
// first. A term that is too short gives them all.
func Search(ctx context.Context, sources []int64, term string) *model.Builder[models.BrowseTable] {
	query := visible(ctx, tenant.Query[models.BrowseTable](ctx)).WhereIn("data_source_id", sources)
	if term = strings.ToLower(strings.TrimSpace(term)); utf8.RuneCountInString(term) >= shortestTerm {
		query = query.WhereContains("search_text", term).OrderByRaw(`CASE
			WHEN substr(lower(table_name), 1, ?) = ? THEN 0
			WHEN replace(lower(table_name), ?, '') <> lower(table_name) THEN 1
			ELSE 2 END`, utf8.RuneCountInString(term), term, term)
	}

	return query.OrderBy("table_name").OrderBy("id")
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
	known, err := Of(ctx, in.ID)
	if err != nil {
		return nil, nil, nil, err
	}

	return &in, &table, known[in.ID], nil
}
