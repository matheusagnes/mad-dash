package rowaccess

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"go.laravel.com/db"

	"app/engine/lake"
	"app/engine/sqlgen"
	"app/engine/transport"
	"app/models"
	"app/permissions"
	"app/tenant"
)

type goingKey struct{}

// GoingTo returns the context of something that leaves the organization in a dashboard of a
// customer, or of none. What was copied to the lake from another customer is not in it, whoever
// shows it: the lake is one data source, so whose its tables are is only known here.
func GoingTo(ctx context.Context, customer *models.Customer) context.Context {
	var id int64
	if customer != nil {
		id = customer.ID
	}

	return context.WithValue(ctx, goingKey{}, id)
}

// others are the tables of the lake that are not all for the member. The hidden ones came from a data
// source that they may not know of or that nobody reviewed, or were made of any of those, unless an
// administrator opened them. Of the ruled ones they read what the rules of the data source leave them.
// A visitor sees what somebody who may decided to show, so only whose customer it is and the rules are
// about them, and a rule is about nobody who is not a member.
func others(ctx context.Context) (hidden []string, ruled []sqlgen.TableRows, err error) {
	all := tenant.Role(ctx).Includes(models.Admin)
	customer, leaves := ctx.Value(goingKey{}).(int64)
	if all && !leaves {
		return nil, nil, nil
	}
	tables, err := tenant.Query[models.LakeTable](ctx).Get(ctx)
	if err != nil || len(tables) == 0 {
		return nil, nil, err
	}
	sources, err := tenant.WithTrash[models.DataSource](ctx).Get(ctx)
	if err != nil {
		return nil, nil, err
	}
	byID := map[int64]*models.DataSource{}
	for i := range sources {
		byID[sources[i].ID] = &sources[i]
	}
	var may *permissions.Permissions
	isMember, enforced := !all && tenant.UserID(ctx) != 0, false
	if isMember {
		if may, err = permissions.Of(ctx); err != nil {
			return nil, nil, err
		}
	}
	if !all {
		if enforced, err = Enforced(ctx); err != nil {
			return nil, nil, err
		}
	}
	follows := &following{rules: map[int64][]Rule{}}
	for i := range tables {
		table := &tables[i]
		isHidden, hasRules := table.Generated && table.Origins == nil, false // nobody knows yet what is in it
		for _, origin := range table.From() {
			source := byID[origin]
			if source == nil || leaves && source.CustomerID != nil && *source.CustomerID != customer {
				isHidden = true

				break
			}
			if all || table.OpenTo(source) {
				continue
			}
			if may != nil && !may.See(models.DataSourceSubject, origin) {
				isHidden = true
			}
			if enforced {
				isClosed, err := closed(ctx, source)
				if err != nil {
					return nil, nil, err
				}
				isHidden = isHidden || isClosed
			}
			hasRules = hasRules || source.RowSecurityEnabled
		}
		if hasRules && !isHidden {
			rows, isAny := sqlgen.TableRows{}, false
			// The rows of a generated table are not the ones that the rules are about.
			if isMember && !table.Generated {
				if rows, isAny, err = follows.of(ctx, table, byID[table.DataSourceID]); err != nil {
					return nil, nil, err
				}
			}
			if isAny {
				ruled = append(ruled, rows)
			}
			isHidden = !isAny
		}
		if isHidden {
			hidden = append(hidden, table.Name)
		}
	}

	return hidden, ruled, nil
}

// following finds what the rules of the data sources leave of their copies.
type following struct {
	who   *Reader
	rules map[int64][]Rule
}

func (f *following) of(ctx context.Context, table *models.LakeTable, source *models.DataSource) (sqlgen.TableRows, bool, error) {
	var err error
	if f.who == nil {
		if f.who, err = reader(ctx); err != nil {
			return sqlgen.TableRows{}, false, err
		}
	}
	rules, isKnown := f.rules[source.ID]
	if !isKnown {
		if rules, err = Rules(ctx, source, f.who); err != nil {
			return sqlgen.TableRows{}, false, err
		}
		f.rules[source.ID] = rules
	}
	at := slices.IndexFunc(rules, func(rule Rule) bool { return rule.Name == table.SourceTable })
	if at < 0 {
		return sqlgen.TableRows{}, false, nil
	}
	rows, isAny := rules[at].For(f.who, source.Engine)
	if !isAny {
		return rows, false, nil
	}
	rows, isAny = copied(table, rows)

	return rows, isAny, nil
}

// copied is what somebody reads of a table, said of its copy. It is nothing when the column that decides
// the rows is not in the copy as it is.
func copied(table *models.LakeTable, rows sqlgen.TableRows) (sqlgen.TableRows, bool) {
	if table.Fields == nil {
		return rows, false
	}
	made := sqlgen.TableRows{Name: table.Name, All: rows.All}
	if rows.Columns != nil {
		for _, column := range table.Columns.V {
			if column.Treatment != lake.LeaveOut && slices.Contains(rows.Columns, column.Source()) {
				made.Columns = append(made.Columns, column.Name)
			}
		}
		if len(made.Columns) == 0 {
			return made, false
		}
	}
	if rows.All {
		return made, true
	}
	at := slices.IndexFunc(table.Columns.V, func(column lake.Column) bool {
		return column.Source() == rows.Column && column.Treatment == lake.Keep && !column.Gone
	})
	if at < 0 {
		return made, false
	}
	made.Column = table.Columns.V[at].Name
	at = slices.IndexFunc(table.Fields.V, func(field lake.Field) bool { return field.Name == made.Column })
	if at < 0 {
		return made, false
	}
	made.Values = stored(rows.Values, table.Fields.V[at].Type)

	return made, true
}

// stored are the values as a column of the lake has them. One that it would have to round opens nothing.
func stored(values []any, kind string) []any {
	kept := []any{}
	for _, value := range values {
		text := fmt.Sprint(value)
		switch {
		case kind == lake.Text || kind == lake.Date:
			value = text
		case kind == lake.Boolean:
			yes, err := strconv.ParseBool(text)
			if err != nil {
				continue
			}
			value = yes
		case value == true || value == false:
			value = map[bool]int64{true: 1}[value.(bool)]
		default:
			if number, isNumber := value.(float64); isNumber {
				text = strconv.FormatFloat(number, 'f', -1, 64)
			}
			if whole, err := strconv.ParseInt(text, 10, 64); err == nil {
				value = whole
			} else if number, err := strconv.ParseFloat(text, 64); err == nil && len(strings.Trim(text, "-0.")) <= 15 {
				value = number
			} else {
				continue
			}
		}
		kept = append(kept, value)
	}

	return kept
}

// ofLake is others for a data source, which has none when it is not the lake.
func ofLake(ctx context.Context, source *models.DataSource) (hidden []string, ruled []sqlgen.TableRows, err error) {
	if source.Engine != transport.Lake {
		return nil, nil, nil
	}

	return others(ctx)
}

// LakeOfOthers is the lake, when it has tables that are not all for the member, and nil otherwise.
func LakeOfOthers(ctx context.Context) (*models.DataSource, error) {
	hidden, ruled, err := others(ctx)
	if err != nil || len(hidden)+len(ruled) == 0 {
		return nil, err
	}
	home, err := tenant.Query[models.DataSource](ctx).WhereEq("engine", models.LakeEngine).First(ctx)
	if db.IsNotFound(err) {
		return nil, nil
	}

	return &home, err
}

// lakeRows opens the tables of the lake that are for the member.
func lakeRows(ctx context.Context, hidden []string, ruled []sqlgen.TableRows) ([]sqlgen.TableRows, error) {
	names, err := tenant.Query[models.LakeTable](ctx).OrderBy("name").Pluck[string](ctx, "name")
	if err != nil {
		return nil, err
	}
	rows := slices.Clone(ruled)
	for _, name := range names {
		if !slices.Contains(hidden, name) && !slices.ContainsFunc(ruled, func(one sqlgen.TableRows) bool { return one.Name == name }) {
			rows = append(rows, sqlgen.TableRows{Name: name, All: true})
		}
	}

	return rows, nil
}

// both is what two rules about one table let somebody read, when one query can say it.
func both(a, b sqlgen.TableRows) (sqlgen.TableRows, bool) {
	if a.All {
		a, b = b, a
	}
	made := a
	switch {
	case b.All:
	case a.Column != b.Column:
		return made, false
	default:
		made.Values = slices.DeleteFunc(slices.Clone(a.Values), func(value any) bool { return !slices.Contains(b.Values, value) })
	}
	switch {
	case a.Columns == nil:
		made.Columns = b.Columns
	case b.Columns != nil:
		made.Columns = slices.DeleteFunc(slices.Clone(a.Columns), func(name string) bool { return !slices.Contains(b.Columns, name) })
	}

	return made, made.Columns == nil || len(made.Columns) > 0
}
