package model

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// TableColumn is a column as the database describes it.
type TableColumn struct{ Name, Type string }

// OfTable is a model of a single table, to explore it before somebody writes one. Columns
// whose name cannot be a field are left out.
func OfTable(name string, columns []TableColumn) Definition {
	const alias = "t"
	d := Definition{Primary: alias, Tables: []Table{{Alias: alias, Name: name}}, Metrics: []Metric{}}
	var taken []string
	for _, column := range columns {
		if !identifier.MatchString(column.Name) {
			continue
		}
		d.Fields = append(d.Fields, Field{
			Name: column.Name, Label: spoken(column.Name), Type: typeOf(column.Type), Table: alias, Column: column.Name,
		})
		taken = append(taken, column.Name)
	}

	for _, name := range []string{"rows", "row_count", "md_row_count"} {
		if !slices.Contains(taken, name) {
			d.Metrics = append(d.Metrics, Metric{Name: name, Label: "Rows", Agg: Count, Field: "*"})
			taken = append(taken, name)

			break
		}
	}
	for _, field := range d.Fields {
		if field.Type != Number {
			continue
		}
		for _, agg := range []Aggregation{Sum, Avg, Min, Max} {
			name := string(agg) + "_" + field.Name
			if slices.Contains(taken, name) || !identifier.MatchString(name) {
				continue
			}
			taken = append(taken, name)
			d.Metrics = append(d.Metrics, Metric{
				Name: name, Label: capital(string(agg), unicode.ToUpper) + " " + capital(field.Label, unicode.ToLower), Agg: agg, Field: field.Name,
			})
		}
	}

	return d
}

var numbers = regexp.MustCompile(`\b(u?int\d*|integer|(tiny|small|medium|big|huge|byte)int|(small|big)?serial\d?|(big)?decimal\d*|dec|(big)?numeric|number|float\d*|double|real|(small)?money)\b`)

// typeOf reads the type a column has in any of the databases.
func typeOf(native string) FieldType {
	native = strings.ToLower(native)
	switch {
	case strings.HasPrefix(native, "array"), strings.HasSuffix(native, "[]"):
		return String
	case strings.Contains(native, "bool"):
		return Boolean
	case numbers.MatchString(native):
		return Number
	case strings.Contains(native, "timestamp"), strings.Contains(native, "datetime"):
		return Datetime
	case strings.Contains(native, "date"):
		return Date
	}

	return String
}

// spoken is customer_id as Customer id.
func spoken(name string) string {
	words := strings.Join(strings.FieldsFunc(name, func(r rune) bool { return r == '_' }), " ")
	if words == "" {
		return name
	}

	return capital(words, unicode.ToUpper)
}

func capital(text string, change func(rune) rune) string {
	first, size := utf8.DecodeRuneInString(text)

	return string(change(first)) + text[size:]
}
