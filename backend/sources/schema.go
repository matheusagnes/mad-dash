package sources

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/engine/sqlgen"
	"app/engine/transport"
	"app/models"
	"app/rowaccess"
	"app/tenant"
)

// Described is what is known of the tables of a source, and since when.
type Described struct {
	*transport.Schema
	At     time.Time
	Cached bool
}

// Schema remembers the tables of a source for a while. Refresh reads them again. Whoever
// may only read some rows learns neither how many there are nor of what the rules hide.
func (d *Databases) Schema(ctx context.Context, source *models.DataSource, refresh bool) (*Described, error) {
	rows, err := rowaccess.Scope(ctx, source)
	if err != nil {
		return nil, err
	}
	if source.Engine == transport.Lake {
		schema, err := lakeSchema(ctx)
		if err != nil {
			return nil, err
		}

		return &Described{Schema: shown(schema, rows), At: date.Now(ctx)}, nil
	}
	if !refresh {
		known, err := d.remembered(ctx, source)
		if err != nil {
			return nil, err
		}
		if known != nil {
			known.Schema = shown(known.Schema, rows)

			return known, nil
		}
	}

	described, err := d.describe(ctx, source, rows == sqlgen.EveryRow)
	if err == nil {
		described.Schema = shown(described.Schema, rows)
	}

	return described, err
}

// Whole is the schema with what the rules hide too. It is for a question that somebody else
// saved: whoever reads it is told that a permission is missing, and never one of these names.
func (d *Databases) Whole(ctx context.Context, source *models.DataSource) (*Described, error) {
	known, err := d.remembered(ctx, source)
	if err != nil || known != nil {
		return known, err
	}

	return d.describe(ctx, source, false)
}

// shown leaves out the tables and the columns that the member may not know of.
func shown(schema *transport.Schema, rows *sqlgen.RowScope) *transport.Schema {
	if rows == sqlgen.EveryRow {
		return schema
	}
	known := &transport.Schema{Engine: schema.Engine, Tables: []transport.Table{}}
	for _, table := range schema.Tables {
		if !rows.Shows(table.Name) {
			continue
		}
		hidden := func(column string) bool { return !rows.ShowsColumn(table.Name, column) }
		table.RowCount = nil
		table.Columns = slices.DeleteFunc(slices.Clone(table.Columns), func(c transport.Field) bool { return hidden(c.Name) })
		for i := range table.Columns {
			if to := table.Columns[i].References; to != nil && !rows.ShowsColumn(to.Table, to.Column) {
				table.Columns[i].References = nil
			}
		}
		table.Indexes = slices.DeleteFunc(slices.Clone(table.Indexes), func(i transport.Index) bool { return slices.ContainsFunc(i.Columns, hidden) })
		known.Tables = append(known.Tables, table)
	}

	return known
}

// Remember reads the tables of a source again, for whoever asks later. Nobody sees them
// now, so how many rows there are is remembered too: Schema decides who learns it.
func (d *Databases) Remember(ctx context.Context, source *models.DataSource) error {
	_, err := d.describe(ctx, source, true)

	return err
}

// Known is what is remembered of the tables, or nil. It asks nothing of the source.
func (d *Databases) Known(ctx context.Context, source *models.DataSource) (*Described, error) {
	return d.remembered(ctx, source)
}

func (d *Databases) remembered(ctx context.Context, source *models.DataSource) (*Described, error) {
	stored, err := model.Query[models.DataSourceSchema]().WhereEq("data_source_id", source.ID).First(ctx)
	if db.IsNotFound(err) || err == nil && (stored.IntrospectedAt == nil || d.tooOld(ctx, source, *stored.IntrospectedAt)) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	known := &Described{Schema: &transport.Schema{}, At: *stored.IntrospectedAt, Cached: true}
	if err := json.Unmarshal([]byte(stored.SchemaJSON), known.Schema); err != nil {
		return nil, nil // read it again
	}

	return known, nil
}

// tooOld: whoever chose when the tables are read does not want them read at another hour
// because somebody opened a page.
func (d *Databases) tooOld(ctx context.Context, source *models.DataSource, at time.Time) bool {
	now := date.Now(ctx)
	chosen := source.SyncRhythm != nil && source.SyncAt != nil && source.SyncAt.After(now)

	return !(chosen && d.settings.SchemaAge > 0) && now.Sub(at) >= d.settings.SchemaAge
}

// Introspect reads the tables of a source as they are now, and remembers nothing.
func (d *Databases) Introspect(ctx context.Context, source *models.DataSource, counts bool) (*transport.Schema, error) {
	if source.Engine == transport.Lake {
		return lakeSchema(ctx)
	}
	to, err := d.connection(ctx, source)
	if err != nil {
		return nil, err
	}
	started := time.Now()
	schema, err := d.pools.Schema(ctx, to, counts)
	run := models.QueryRun{SQL: "(introspect)"}
	if err == nil {
		run.RowCount, run.ExecMS = new(len(schema.Tables)), new(time.Since(started).Milliseconds())
	}
	d.record(ctx, source, run, Origin{Name: "introspect"}, err)
	if err != nil {
		return nil, d.explain(ctx, err)
	}

	return kept(schema, source.Filter()), nil
}

// kept leaves out the tables that whoever connected the source did not want to see.
func kept(schema *transport.Schema, filter models.TableFilter) *transport.Schema {
	schema.Tables = slices.DeleteFunc(schema.Tables, func(table transport.Table) bool { return !filter.Keeps(table.Name) })
	for _, table := range schema.Tables {
		for i := range table.Columns {
			if to := table.Columns[i].References; to != nil && !filter.Keeps(to.Table) {
				table.Columns[i].References = nil
			}
		}
	}

	return schema
}

// Outdate makes the tables of a source be read again before anybody sees them.
func Outdate(ctx context.Context, source *models.DataSource) error {
	_, err := model.Query[models.DataSourceSchema]().WhereEq("data_source_id", source.ID).Update(ctx, db.Values{"introspected_at": nil})

	return err
}

// DefaultSchema is the one of a table written without a schema, or empty when the
// database does not tell.
func (d *Databases) DefaultSchema(ctx context.Context, source *models.DataSource) (string, error) {
	question := ""
	switch source.Engine {
	case transport.SQLite, transport.Lake, transport.MongoDB:
		return "main", nil
	case transport.BigQuery:
		return text(source.Database), nil
	case transport.Snowflake:
		return cmp.Or(option(source, "schema"), "PUBLIC"), nil
	case transport.Athena:
		return strings.ToLower(text(source.Database)), nil
	case transport.Spark:
		return strings.ToLower(cmp.Or(text(source.Database), "default")), nil
	case transport.Trino, transport.Databricks:
		return strings.ToLower(cmp.Or(option(source, "schema"), "default")), nil
	case transport.Druid:
		return "druid", nil
	case transport.Sybase: // whose tables a name without an owner finds
		return "dbo", nil
	case transport.Postgres, transport.Redshift, transport.MotherDuck, transport.Vertica:
		question = "SELECT current_schema()"
	case transport.MySQL:
		question = "SELECT DATABASE()"
	case transport.SQLServer:
		question = "SELECT SCHEMA_NAME()"
	case transport.ClickHouse:
		question = "SELECT currentDatabase()"
	case transport.Oracle:
		question = "SELECT SYS_CONTEXT('USERENV', 'CURRENT_SCHEMA') FROM dual"
	case transport.Firebird: // it has no schemas
		return "", nil
	}
	found, err := d.run(ctx, source, question, nil, Origin{Name: "introspect"})
	if err != nil {
		return "", d.explain(ctx, err)
	}
	name, _ := found.Rows[0][0].(string)

	return name, nil
}

func (d *Databases) describe(ctx context.Context, source *models.DataSource, counts bool) (*Described, error) {
	schema, err := d.Introspect(ctx, source, counts)
	if err != nil {
		return nil, err
	}

	now := date.Now(ctx)
	text, err := json.Marshal(schema)
	if err != nil {
		return nil, err
	}
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if _, _, err := model.UpdateOrCreate[models.DataSourceSchema](ctx,
			db.Values{"data_source_id": source.ID},
			db.Values{"schema_json": string(text), "tables_count": len(schema.Tables), "introspected_at": now},
		); err != nil {
			return err
		}

		return catalog(ctx, source, schema, now)
	})

	return &Described{Schema: schema, At: now}, err
}

// catalog replaces what "Explore data" searches, and marks the names and descriptions
// given to tables and columns that are gone. They come back with them.
func catalog(ctx context.Context, source *models.DataSource, schema *transport.Schema, now time.Time) error {
	const most = 500 // columns, in a table

	database := text(source.Database)
	if source.Engine == transport.SQLite {
		database = filepath.Base(database)
	}
	tables := make([]models.BrowseTable, 0, len(schema.Tables))
	exists := map[[2]string]bool{}
	for _, table := range schema.Tables {
		name := first(table.Name, 191)
		if name == "" || exists[[2]string{name}] {
			continue
		}
		exists[[2]string{name}] = true
		columns, search := []models.TableColumn{}, []string{table.Name}
		for _, c := range table.Columns {
			exists[[2]string{name, c.Name}] = true
			if len(columns) < most {
				columns, search = append(columns, models.TableColumn{
					Name: c.Name, Type: c.Type, IsPrimary: c.IsPrimary, IsForeign: c.IsForeign, AllowNull: c.AllowNull, ReadAs: c.ReadAs,
				}), append(search, c.Name)
			}
		}
		described, err := json.Marshal(columns)
		if err != nil {
			return err
		}
		row := models.BrowseTable{
			OrganizationID: tenant.Organization(ctx).ID, DataSourceID: source.ID, TableTitle: name, TableType: table.Type,
			RowEstimate: table.RowCount, ColumnsCount: len(columns), ColumnsJSON: string(described),
			SearchText: strings.ToLower(strings.Join(search, " ")), SyncedAt: &now,
		}
		if database != "" {
			row.SchemaName = new(first(database, 191))
		}
		tables = append(tables, row)
	}

	if _, err := tenant.Query[models.BrowseTable](ctx).WhereEq("data_source_id", source.ID).Delete(ctx); err != nil {
		return err
	}
	if len(tables) > 0 {
		if err := model.InsertMany(ctx, tables); err != nil {
			return err
		}
	}

	return markOrphans(ctx, source, exists, now)
}

func markOrphans(ctx context.Context, source *models.DataSource, exists map[[2]string]bool, now time.Time) error {
	for table, columns := range map[string]string{
		"table_metadata": "table_name, '' AS column_name", "column_metadata": "table_name, column_name",
	} {
		rows, err := db.Select[struct {
			ID                    int64
			TableName, ColumnName string
			OrphanedAt            *time.Time
		}](ctx, "SELECT id, orphaned_at, "+columns+" FROM "+table+" WHERE organization_id = ? AND data_source_id = ?",
			tenant.Organization(ctx).ID, source.ID)
		if err != nil {
			return err
		}
		var gone, back []int64
		for _, row := range rows {
			switch here := exists[[2]string{row.TableName, row.ColumnName}]; {
			case !here && row.OrphanedAt == nil:
				gone = append(gone, row.ID)
			case here && row.OrphanedAt != nil:
				back = append(back, row.ID)
			}
		}
		for at, ids := range map[*time.Time][]int64{&now: gone, nil: back} {
			if len(ids) == 0 {
				continue
			}
			if _, err := db.Table(table).WhereEq("organization_id", tenant.Organization(ctx).ID).WhereIn("id", ids).
				Update(ctx, db.Values{"orphaned_at": at, "updated_at": now}); err != nil {
				return err
			}
		}
	}

	return nil
}

// first cuts text to a number of characters.
func first(text string, characters int) string {
	if runes := []rune(text); len(runes) > characters {
		return string(runes[:characters])
	}

	return text
}
