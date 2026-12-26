package model

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"app/engine/failure"
	"app/engine/guard"
	"app/engine/ordered"
	"app/engine/params"
	"app/engine/sqltext"
)

// Param is a :name in the SQL of a model or of a widget.
type Param struct {
	Name     string    `json:"name"`
	Type     FieldType `json:"type"`
	Default  any       `json:"default"`
	Required bool      `json:"required"`
	// Multiple takes a list of values, as in city IN (:name).
	Multiple bool `json:"multiple,omitzero"`
	// Column makes of :name a whole condition on it, as in WHERE :name, which is true when there
	// is no value.
	Column string `json:"column,omitzero"`
	Op     string `json:"op,omitzero"` // of the condition, = when empty
	// Time says that the column has hours, in UTC. Its days begin at midnight in the zone of
	// the organization.
	Time bool `json:"time,omitzero"`
}

var paramOps = map[FieldType][]string{
	String:    {"=", "!=", "contains", "starts_with", "ends_with"},
	Number:    {"=", "!=", ">", ">=", "<", "<="},
	Date:      {"=", "!=", ">", ">=", "<", "<="},
	DateRange: {"="},
}

// A column may come after its table, schema and database. A quoted name is quoted in the way
// of the database that reads it.
const (
	bareName   = `[\pL_][\pL\pN_$]*`
	inQuotes   = "[^\"`\\[\\]\\\\:?'\\pC]{1,128}"
	columnName = "(?:" + bareName + `|"` + inQuotes + "\"|`" + inQuotes + "`|\\[" + inQuotes + `\])`
)

var columnPattern = regexp.MustCompile(`\A` + columnName + `(?:\.` + columnName + `){0,3}\z`)

// Problem says what is wrong with how a parameter is declared, and in which part of it.
func (p Param) Problem() (part, problem string) {
	list := cmp.Or(p.Op, "=") == "=" || p.Op == "!="
	switch {
	case p.Column == "" && p.Op != "":
		return "op", "needs a column to compare."
	case p.Column == "" && p.Time:
		return "time", "needs a column that has hours."
	case p.Column != "" && !columnPattern.MatchString(p.Column):
		return "column", `must be the name of a column, as in "o.created_at".`
	case p.Op != "" && !slices.Contains(paramOps[p.Type], p.Op):
		return "op", fmt.Sprintf("must be one of: %s.", strings.Join(paramOps[p.Type], ", "))
	case p.Time && p.Type != Date && p.Type != DateRange:
		return "time", "is only for dates."
	case p.Multiple && (p.Type == DateRange || !list):
		return "multiple", "is only for one of several values: with = or !=, and not for a range of dates."
	}

	return "", ""
}

// Names are the :names that the parameter fills in the SQL: its own, or one for each end of a
// range of dates.
func (p Param) Names() []string {
	if p.Type == DateRange && p.Column == "" {
		return []string{p.Name + "_from", p.Name + "_to"}
	}

	return []string{p.Name}
}

// Clashes tells whether a parameter would take a name from the ones in seen, and adds it.
func Clashes(seen map[string]bool, param Param) bool {
	names := append(param.Names(), param.Name)
	clashes := slices.ContainsFunc(names, func(name string) bool { return seen[name] })
	for _, name := range names {
		seen[name] = true
	}

	return clashes
}

// CheckSQL refuses a SELECT that does more than read, whatever optional pieces it is left
// with at the ends. Unmatched has the :names that are not the ones of the parameters.
func CheckSQL(sql, engine string, declared []Param) (unmatched *ordered.Map, err error) {
	for _, given := range []bool{false, true} {
		whole, err := params.Pieces(sql, engine, func(string) bool { return given })
		if err != nil {
			return nil, err
		}
		if err := guard.Validate(whole, engine); err != nil {
			return nil, err
		}
		if given {
			sql = whole
		}
	}
	used, err := params.Placeholders(sql, engine)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, param := range declared {
		names = append(names, param.Names()...)
		if param.Multiple && param.Column == "" {
			if err := checkList(sql, engine, param.Name); err != nil {
				return nil, err
			}
		}
	}

	return params.Unmatched(used, names), nil
}

// checkList refuses a list where only one value fits, because the query would work until
// somebody chooses the second one.
func checkList(sql, engine, name string) error {
	tokens, err := sqltext.Dialects(engine)[0].Tokens(sql)
	if err != nil {
		return err
	}
	for i, token := range tokens {
		if i == 0 || !token.Is(":") || i+1 == len(tokens) || tokens[i+1].Text != name || tokens[i+1].Offset != token.Offset+1 {
			continue
		}
		before, after := tokens[i-1], sqltext.Token{}
		if i+2 < len(tokens) {
			after = tokens[i+2]
		}
		if !before.Is("(") && !before.Is(",") || !after.Is(")") && !after.Is(",") {
			return failure.New(failure.SQLForbidden, fmt.Sprintf("The parameter :%s takes several values, so it goes between parentheses, as in IN (:%s).", name, name),
				failure.Details("reason", "list_parameter", "param", name))
		}
	}

	return nil
}
