package rowaccess

import (
	"context"
	"encoding/json/v2"
	"slices"
	"strconv"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/attributes"
	"app/engine/ordered"
	"app/engine/sqlgen"
	"app/models"
	"app/tenant"
)

// Rule is what an administrator decided about one table. Everybody it reaches has a row of
// the table when the column of the rule has one of their values.
type Rule struct {
	Schema *string
	Name   string
	Mode   string // all, chosen (the whole table for who is in the grants) or filter
	Column *string
	Type   string // of the column, as the database calls it
	// Attribute of the members whose values open rows, besides the ones in the grants.
	Attribute *string
	Grants    []Grant
	Hidden    []Hidden
	Known     []string // the columns that there were when the hidden ones were chosen
}

// Grant opens rows to a member or to a group.
type Grant struct {
	User, Group *int64
	Every       bool // row
	Values      []any
}

// Hidden is a column kept from some groups, or from everybody but them.
type Hidden struct {
	Column   string
	Everyone bool
	Groups   []int64
}

// Reader is who the rules are applied to.
type Reader struct {
	User       int64
	Groups     []int64
	Attributes attributes.Values
}

// For is what somebody reads of the table, and false when that is not even one column.
// Whatever is missing, like an attribute that they do not have, opens nothing.
func (r *Rule) For(reader *Reader, engine string) (sqlgen.TableRows, bool) {
	rows := sqlgen.TableRows{Name: r.Name, All: r.Mode == "all", Columns: r.columns(reader)}
	if r.Schema != nil {
		rows.Schema = *r.Schema
	}
	if rows.Columns != nil && len(rows.Columns) == 0 {
		return rows, false
	}
	if rows.All {
		return rows, true
	}
	for _, grant := range r.Grants {
		if (grant.User == nil || *grant.User != reader.User) && (grant.Group == nil || !slices.Contains(reader.Groups, *grant.Group)) {
			continue
		}
		if grant.Every {
			rows.All, rows.Values = true, nil

			return rows, true
		}
		rows.Values = Union(rows.Values, grant.Values)
	}
	if r.Mode == "chosen" { // nobody opened it to them, so it is not there
		return rows, false
	}
	rows.Column = *r.Column
	if r.Attribute != nil {
		rows.Values = Union(rows.Values, Typed(reader.Attributes[*r.Attribute], r.Type, engine))
	}

	return rows, true
}

func (r *Rule) columns(reader *Reader) []string {
	hidden := func(column string) bool {
		return slices.ContainsFunc(r.Hidden, func(h Hidden) bool {
			among := slices.ContainsFunc(h.Groups, func(group int64) bool { return slices.Contains(reader.Groups, group) })

			return h.Column == column && among != h.Everyone
		})
	}
	if !slices.ContainsFunc(r.Hidden, func(h Hidden) bool { return hidden(h.Column) }) {
		return nil
	}

	return slices.DeleteFunc(slices.Clone(r.Known), hidden)
}

// Opens tells what this rule may let somebody read that the one before did not: more rows, or
// columns that it kept from them. Nil before is a table that nobody could read. It looks at the
// rules and not at who there is now, so what it cannot compare counts as more.
func (r *Rule) Opens(before *Rule) (rows bool, columns []string) {
	if before == nil {
		return true, nil
	}
	for _, kept := range before.Hidden {
		if !slices.ContainsFunc(r.Hidden, func(now Hidden) bool { return strings.EqualFold(now.Column, kept.Column) && now.covers(kept) }) {
			columns = append(columns, kept.Column)
		}
	}

	return r.opensRows(before), columns
}

func (r *Rule) opensRows(before *Rule) bool {
	switch {
	case before.Mode == "all":
		return false
	case r.Mode == "all", !strings.EqualFold(*r.Column, *before.Column),
		r.Attribute != nil && (before.Attribute == nil || *r.Attribute != *before.Attribute):
		return true
	}

	return slices.ContainsFunc(r.Grants, func(now Grant) bool {
		return !slices.ContainsFunc(before.Grants, func(was Grant) bool {
			same := now.User != nil && was.User != nil && *now.User == *was.User || now.Group != nil && was.Group != nil && *now.Group == *was.Group

			return same && (was.Every || !now.Every && len(Union(was.Values, now.Values)) == len(Union(was.Values)))
		})
	})
}

// covers tells whether everybody that the other one keeps from the column is kept by this one.
func (h Hidden) covers(other Hidden) bool {
	in := func(groups []int64) func(int64) bool {
		return func(group int64) bool { return slices.Contains(groups, group) }
	}
	switch {
	case h.Everyone && other.Everyone:
		return !slices.ContainsFunc(h.Groups, func(group int64) bool { return !in(other.Groups)(group) })
	case h.Everyone:
		return !slices.ContainsFunc(h.Groups, in(other.Groups))
	case other.Everyone:
		return false
	}

	return !slices.ContainsFunc(other.Groups, func(group int64) bool { return !in(h.Groups)(group) })
}

// Typed gives the values of an attribute as a column keeps them. The ones that it cannot
// have are left out.
func Typed(written []string, native, engine string) []any {
	of, name := kindOf(native)
	typed := []any{}
	for _, text := range written {
		var value any = text
		switch of {
		case integer:
			if n, err := strconv.ParseInt(text, 10, 64); err == nil {
				value = n
			}
		case boolean:
			if yes, err := strconv.ParseBool(text); err == nil {
				value = yes
			}
		case unsupported:
			continue
		}
		if fits(value, of, name, engine) {
			typed = append(typed, value)
		}
	}

	return typed
}

// reader is the member who asks.
func reader(ctx context.Context) (*Reader, error) {
	who := &Reader{User: tenant.UserID(ctx)}
	groups, err := tenant.Query[models.AccessGroup](ctx).
		WhereIn("id", db.Table("access_group_members").WhereEq("organization_id", tenant.Organization(ctx).ID).WhereEq("user_id", who.User).Select("access_group_id")).Get(ctx)
	if err != nil {
		return nil, err
	}
	for _, group := range groups {
		who.Groups = append(who.Groups, group.ID)
	}
	who.Attributes, err = attributes.Of(ctx, who.User)

	return who, err
}

// Rules are the ones of a source, in the order they were written. Without a reader they
// come with every grant, and with one, with the grants that reach them.
func Rules(ctx context.Context, source *models.DataSource, of *Reader) ([]Rule, error) {
	stored, err := tenant.Query[models.DataSourceRowRule](ctx).WhereEq("data_source_id", source.ID).OrderBy("id").Get(ctx)
	if err != nil || len(stored) == 0 {
		return nil, err
	}
	rules := make([]Rule, len(stored))
	ids, at := make([]int64, len(stored)), map[int64]*Rule{}
	for i, rule := range stored {
		rules[i] = Rule{Name: rule.Table, Mode: rule.Mode, Column: rule.ColumnName, Attribute: rule.AttributeName}
		ids[i], at[rule.ID] = rule.ID, &rules[i]
		if rule.SchemaName != "" {
			rules[i].Schema = &rule.SchemaName
		}
		if rule.ColumnType != nil {
			rules[i].Type = *rule.ColumnType
		}
		if rule.KnownColumns != nil {
			if err := json.Unmarshal([]byte(*rule.KnownColumns), &rules[i].Known); err != nil {
				return nil, Refused("row_scope_invalid_policy")
			}
		}
	}

	query := tenant.Query[models.DataSourceRowGrant](ctx).WhereIn("row_rule_id", ids).OrderBy("id")
	if of != nil {
		groups := db.Table("access_group_members").WhereEq("organization_id", tenant.Organization(ctx).ID).WhereEq("user_id", of.User).Select("access_group_id")
		query = query.WhereGroup(func(q *model.Builder[models.DataSourceRowGrant]) *model.Builder[models.DataSourceRowGrant] {
			return q.WhereEq("user_id", of.User).OrWhereGroup(func(q *model.Builder[models.DataSourceRowGrant]) *model.Builder[models.DataSourceRowGrant] {
				return q.WhereIn("access_group_id", groups)
			})
		})
	}
	grants, err := query.Get(ctx)
	if err != nil {
		return nil, err
	}
	for _, grant := range grants {
		decoded, err := ordered.Decode([]byte(grant.AllowedValues))
		values, ok := decoded.([]any)
		if err != nil || !ok {
			return nil, Refused("row_scope_invalid_policy")
		}
		rule := at[grant.RowRuleID]
		rule.Grants = append(rule.Grants, Grant{grant.UserID, grant.AccessGroupID, grant.EveryRow, values})
	}

	hidden, err := db.Select[struct {
		ID, RowRuleID int64
		ColumnName    string
		Everyone      bool
		AccessGroupID *int64
	}](ctx, `SELECT c.id, c.row_rule_id, c.column_name, c.everyone, g.access_group_id
		FROM data_source_hidden_columns c JOIN data_source_row_rules r ON r.id = c.row_rule_id
		LEFT JOIN data_source_hidden_column_groups g ON g.hidden_column_id = c.id
		WHERE c.organization_id = ? AND r.data_source_id = ? ORDER BY c.id, g.access_group_id`, tenant.Organization(ctx).ID, source.ID)
	last := int64(0)
	for _, row := range hidden {
		rule := at[row.RowRuleID]
		if rule == nil {
			return nil, Refused("row_scope_invalid_policy") // it changed since the first query
		}
		if row.ID != last {
			last = row.ID
			rule.Hidden = append(rule.Hidden, Hidden{Column: row.ColumnName, Everyone: row.Everyone})
		}
		if row.AccessGroupID != nil {
			column := &rule.Hidden[len(rule.Hidden)-1]
			column.Groups = append(column.Groups, *row.AccessGroupID)
		}
	}

	return rules, err
}
