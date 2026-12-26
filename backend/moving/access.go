package moving

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"app/models"
	"app/rowaccess"
	"app/semantic"
	"app/tenant"
)

// How a table is read in the other connection by whoever has rules.
const (
	// ClosedTable is one that has no rule there, so that nobody but administrators reads it.
	ClosedTable = "closed"
	MoreRows    = "more_rows"
	MoreColumns = "more_columns"
)

// Access is a table that is not read by the same people, or not in the same way.
type Access struct {
	Table   string   `json:"table"`
	Change  string   `json:"change"`
	Columns []string `json:"columns"`
}

// opens tells whether somebody may read more than before. Nobody agrees to that by moving the
// content: they change the rules of the other connection first.
func (p *Plan) opens() bool {
	return slices.ContainsFunc(p.Access, func(one Access) bool { return one.Change != ClosedTable })
}

type tableName struct{ schema, name string }

func (t tableName) String() string {
	if t.schema == "" {
		return t.name
	}

	return t.schema + "." + t.name
}

// everyTable has the ones of the models and the ones that cards read by themselves. Whoever has
// rules reads no other: they cannot open what is written in SQL.
func (w *work) everyTable() []tableName {
	names := slices.Clone(w.read)
	for i := range w.datasets {
		m, err := semantic.Open(&w.datasets[i])
		if err != nil {
			continue // which is said among the problems
		}
		for _, table := range m.Definition().Tables {
			if name := (tableName{table.Schema, table.Name}); !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	slices.SortFunc(names, func(a, b tableName) int { return cmp.Compare(a.String(), b.String()) })

	return names
}

// compareRules says, table by table, who reads more and who reads less.
func (w *work) compareRules(ctx context.Context) error {
	if !w.to.RowSecurityEnabled {
		return nil // and so has the other one: prepare refuses anything else
	}
	rules := func(source *models.DataSource) (map[tableName]*rowaccess.Rule, error) {
		all, err := rowaccess.Rules(ctx, source, nil)
		of := map[tableName]*rowaccess.Rule{}
		for i := range all {
			name := tableName{"", all[i].Name}
			if all[i].Schema != nil {
				name.schema = *all[i].Schema
			}
			of[name] = &all[i]
		}

		return of, err
	}
	before, err := rules(w.from)
	if err != nil {
		return err
	}
	now, err := rules(w.to)
	if err != nil {
		return err
	}
	for _, table := range w.everyTable() {
		was, is := before[table], now[table]
		switch {
		case is == nil && (was != nil || !w.from.RowSecurityEnabled):
			w.access(table, ClosedTable, nil)
		case is == nil || !w.from.RowSecurityEnabled:
			// Closed in both, or everybody read all of it.
		default:
			rows, columns := is.Opens(was)
			if rows {
				w.access(table, MoreRows, nil)
			}
			known := w.columns(table.schema, table.name)
			columns = slices.DeleteFunc(columns, func(column string) bool { return !known[strings.ToLower(column)] })
			if len(columns) > 0 {
				w.access(table, MoreColumns, columns)
			}
		}
	}

	return nil
}

func (w *work) access(table tableName, change string, columns []string) {
	w.plan.Access = append(w.plan.Access, Access{table.String(), change, append([]string{}, columns...)})
}

// compareCatalog finds what somebody hid in the names of one connection and not in the other.
func (w *work) compareCatalog(ctx context.Context) error {
	hidden := func(source *models.DataSource) (tables map[string]bool, columns map[string][]string, err error) {
		tables, columns = map[string]bool{}, map[string][]string{}
		named, err := tenant.Query[models.TableMetadata](ctx).WhereEq("data_source_id", source.ID).WhereEq("is_hidden", true).Get(ctx)
		if err != nil {
			return nil, nil, err
		}
		for i := range named {
			tables[strings.ToLower(named[i].Table)] = true
		}
		all, err := tenant.Query[models.ColumnMetadata](ctx).WhereEq("data_source_id", source.ID).WhereEq("is_hidden", true).OrderBy("column_name").Get(ctx)
		for i := range all {
			table := strings.ToLower(all[i].Table)
			columns[table] = append(columns[table], all[i].Column)
		}

		return tables, columns, err
	}
	tables, columns, err := hidden(w.from)
	if err != nil {
		return err
	}
	tablesNow, columnsNow, err := hidden(w.to)
	if err != nil {
		return err
	}
	for _, table := range w.everyTable() {
		name, known := strings.ToLower(table.String()), w.columns(table.schema, table.name)
		if known == nil || tablesNow[name] {
			continue
		}
		var shown []string
		for _, column := range columns[name] {
			still := slices.ContainsFunc(columnsNow[name], func(other string) bool { return strings.EqualFold(other, column) })
			if known[strings.ToLower(column)] && !still {
				shown = append(shown, column)
			}
		}
		if tables[name] || shown != nil {
			w.add(TableKind, "", table.String(), ShowsHidden, shown)
		}
	}

	return nil
}
