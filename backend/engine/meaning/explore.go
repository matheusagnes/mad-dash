package meaning

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"app/engine/model"
)

// Explore is a model of a single table, to look at it before somebody writes one. Columns
// whose name cannot be a field are left out.
func Explore(name string, columns []Column) model.Definition {
	const alias = "t"
	d := model.Definition{Primary: alias, Tables: []model.Table{{Alias: alias, Name: name}}, Metrics: []model.Metric{}}
	var taken, loose []string
	for _, column := range columns {
		if !model.IsIdentifier(column.Name) {
			continue
		}
		field := model.Field{Name: column.Name, Label: spoken(column.Name), Type: column.Type(), Table: alias, Column: column.Name}
		if column.ReadAs != nil {
			field.Read = column.ReadAs.Read
		}
		d.Fields = append(d.Fields, field)
		taken = append(taken, column.Name)
		if column.NotAdditive {
			loose = append(loose, column.Name)
		}
	}

	for _, name := range []string{"rows", "row_count", "md_row_count"} {
		if !slices.Contains(taken, name) {
			d.Metrics = append(d.Metrics, model.Metric{Name: name, Label: "Rows", Agg: model.Count, Field: model.AllRows})
			taken = append(taken, name)

			break
		}
	}
	for _, field := range d.Fields {
		if field.Type != model.Number {
			continue
		}
		for _, agg := range []model.Aggregation{model.Sum, model.Avg, model.Min, model.Max} {
			name := string(agg) + "_" + field.Name
			if slices.Contains(taken, name) || !model.IsIdentifier(name) || (agg == model.Sum || agg == model.Avg) && slices.Contains(loose, field.Name) {
				continue
			}
			taken = append(taken, name)
			d.Metrics = append(d.Metrics, model.Metric{
				Name: name, Label: capital(string(agg), unicode.ToUpper) + " " + capital(field.Label, unicode.ToLower), Agg: agg, Field: field.Name,
			})
		}
	}

	return d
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
