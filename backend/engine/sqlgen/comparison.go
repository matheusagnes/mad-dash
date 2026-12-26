package sqlgen

import (
	"cmp"
	"maps"
	"slices"

	"app/engine/guard"
	"app/engine/model"
	"app/engine/params"
	"app/engine/period"
	"app/engine/sqltext"
)

// Comparison is the value of a parameter that is a condition on a column. It is always true
// when it has no filter.
type Comparison struct {
	Column string
	Kind   model.FieldType
	Filter *model.Filter
	// Zoned: the days begin in the time zone of the organization.
	Zoned bool
}

func (c Comparison) given() bool { return c.Filter != nil }

func conditionOn(param model.Param, v any, today period.Day) (Comparison, string) {
	condition := Comparison{Column: param.Column, Kind: param.Type, Zoned: param.Time}
	// The errors are about the parameter, because its column is not for everybody.
	filter := model.Filter{Field: param.Name, Op: cmp.Or(param.Op, "=")}
	switch {
	case param.Type == model.DateRange:
		condition.Kind = model.Datetime
		from, to, problem := paramRange(v, today)
		switch {
		case problem != "" || from == nil && to == nil:
			return condition, problem
		case to == nil:
			filter.Op, filter.Value = ">=", from
		case from == nil:
			filter.Op, filter.Value = "<=", to
		default:
			filter.Op, filter.Value = "between", []any{from, to}
		}
	case param.Multiple:
		list, problem := paramList(param.Type, v, today)
		if list == nil {
			return condition, problem
		}
		filter.Op = map[string]string{"=": "in", "!=": "not_in"}[filter.Op]
		filter.Value = list
	default:
		value, problem := paramValue(param.Type, v, today)
		if value == nil {
			return condition, problem
		}
		filter.Value = value
		if text, ok := v.(string); ok && param.Type == model.Date {
			// "= last-1-month" is all of the month, and not only its first day.
			filter.Value = text
			var err error
			if filter, err = dated(filter, today); err != nil {
				return condition, "must be a day"
			}
		}
	}
	if param.Type == model.Date {
		// So that a day is all of it in a column that has hours too.
		condition.Kind = model.Datetime
	}
	condition.Filter = &filter

	return condition, ""
}

// Statement is the SQL that somebody wrote, without the optional pieces that wait for a value
// that nobody gave.
func Statement(sql, engine string, values map[string]any) (string, error) {
	return params.Pieces(sql, engine, func(name string) bool {
		if condition, ok := values[name].(Comparison); ok {
			return condition.given()
		}

		return values[name] != nil
	})
}

// Bind gives the SQL that somebody wrote with ? for the values of its parameters, as
// ResolveParams gives them. None of them becomes part of the text, and what is left only
// reads.
func Bind(sql, engine string, values map[string]any, options Options) (string, []any, error) {
	sql, err := Statement(sql, engine, values)
	if err != nil {
		return "", nil, err
	}
	if err := guard.Validate(sql, engine); err != nil {
		return "", nil, err
	}
	written := maps.Clone(values)
	d, err := dialectOf(engine)
	if err != nil {
		return "", nil, err
	}
	var cited []fragment
	for _, name := range slices.Sorted(maps.Keys(values)) {
		switch value := values[name].(type) {
		case Comparison:
			if written[name], err = value.write(engine, options); err != nil {
				return "", nil, err
			}
		case Table:
			written[name] = params.Condition{SQL: d.quote(string(value))}
		case Cited:
			one, err := value.write(name, engine, options)
			if err != nil {
				return "", nil, err
			}
			cited, written[name] = append(cited, one), params.Condition{SQL: d.quote(citedPrefix + name)}
		}
	}
	bound, args, err := params.Bind(sql, engine, written)
	if err != nil {
		return "", nil, err
	}
	if len(cited) > 0 {
		before := joinAll(cited, ", ")
		if bound, err = sqltext.WithNamed(bound, engine, before.sql); err != nil {
			return "", nil, err
		}
		args = append(slices.Clone(before.args), args...)
	}

	return bound, args, guard.Validate(bound, engine)
}

func (c Comparison) write(engine string, options Options) (params.Condition, error) {
	if !c.given() {
		return params.Condition{SQL: "(1 = 1)"}, nil
	}
	d, err := dialectOf(engine)
	if err != nil {
		return params.Condition{}, err
	}
	if !c.Zoned {
		options.Timezone = ""
	}
	w := writer{options: options, dialect: d}
	out, err := w.compare(raw(c.Column), c.Kind, *c.Filter)

	return params.Condition{SQL: out.sql, Args: out.args}, err
}
