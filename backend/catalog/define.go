package catalog

import (
	"cmp"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"app/api"
	"app/engine/failure"
	"app/engine/meaning"
	"app/engine/model"
	"app/models"
)

// Words are for the names of the metrics that a generated model gets.
type Words struct{ RowCount, Sum, Avg, Of string }

var English = Words{"Rows", "Sum", "Avg", "of"}

// Or takes the words of others where these are empty.
func (w Words) Or(others Words) Words {
	return Words{cmp.Or(w.RowCount, others.RowCount), cmp.Or(w.Sum, others.Sum), cmp.Or(w.Avg, others.Avg), cmp.Or(w.Of, others.Of)}
}

const (
	alias        = "t"
	mostFields   = 200
	mostMetrics  = 21
	longestField = 64
)

// Define writes a model with every column of the table that can be used and is not hidden,
// and the metrics its numbers allow. Seen has the ranges of the columns, when they are
// known. Currency is the one of the installation, or empty.
func (m *Metadata) Define(table *models.BrowseTable, seen map[string]meaning.Range, words Words, currency string) (*model.Definition, error) {
	name := table.TableTitle
	if !IsTableName(name) {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "This table name cannot be referenced by a semantic model.",
			failure.Details("reason", "table_not_supported", "table", name))
	}
	columns, err := table.Columns()
	if err != nil {
		return nil, err
	}
	// A table with all of its columns hidden still makes a model, with all of them.
	hides := slices.ContainsFunc(columns, func(c models.TableColumn) bool { return !m.Column(name, c.Name).Hidden })
	currency = cmp.Or(m.currency(), currency)

	definition := &model.Definition{Primary: alias, Tables: []model.Table{{Alias: alias, Name: name}}, Joins: []model.Join{}}
	if schema, name, qualified := strings.Cut(name, "."); qualified {
		definition.Tables[0].Schema, definition.Tables[0].Name = schema, name
	}
	numbers := map[string]meaning.Column{}
	taken := map[string]bool{}
	for _, column := range columns {
		said, guessed := m.Column(name, column.Name), m.Meaning(name, &column)
		if hides && said.Hidden || !model.IsIdentifier(column.Name) || taken[column.Name] || len(definition.Fields) == mostFields {
			continue
		}
		field := model.Field{Name: column.Name, Label: humanize(column.Name), Type: guessed.Type(), Table: alias, Column: column.Name}
		if said.DisplayName != nil {
			field.Label = *said.DisplayName
		}
		if said.Description != nil {
			field.Description = *said.Description
		}
		if guessed.ReadAs != nil {
			field.Read = guessed.ReadAs.Read
		}
		if said.SemanticType != nil {
			// The type of the column may have changed since somebody said it.
			for _, fits := range model.Meanings(field.Type) {
				if fits == *said.SemanticType {
					field.SemanticType, field.FormatOptions = fits, said.Options()
				}
			}
		} else if field.Read == "" {
			var known *meaning.Range
			if limits, ok := seen[column.Name]; ok {
				known = &limits
			}
			field.SemanticType = guessed.Semantic(known)
			if field.SemanticType == "currency" && currency != "" {
				field.FormatOptions = &model.FormatOptions{Currency: currency}
			}
		}
		definition.Fields = append(definition.Fields, field)
		taken[field.Name] = true
		if field.Type == model.Number && !guessed.Identifies() && !said.NotAdditive {
			numbers[field.Name] = guessed
		}
	}
	if len(definition.Fields) == 0 {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "No column of this table can be used as a model field.",
			failure.Details("reason", "no_usable_columns", "table", name))
	}

	definition.Metrics = []model.Metric{{Name: free("total_rows", taken), Label: words.RowCount, Agg: model.Count, Field: model.AllRows}}
	for _, field := range definition.Fields {
		number, ok := numbers[field.Name]
		if !ok || len(definition.Metrics) == mostMetrics {
			continue
		}
		agg := number.Aggregation()
		if field.SemanticType == "percent" {
			agg = model.Avg
		}
		word := words.Sum
		if agg == model.Avg {
			word = words.Avg
		}
		definition.Metrics = append(definition.Metrics, model.Metric{
			Name:  free(string(agg)+"_"+field.Name, taken),
			Label: word + " " + words.Of + " " + strings.ToLower(field.Label), Agg: agg, Field: field.Name,
		})
	}

	return definition, nil
}

// currency is the one that somebody already chose for a column of the same data source.
func (m *Metadata) currency() string {
	oldest, found := int64(0), ""
	for _, columns := range m.Columns {
		for _, column := range columns {
			options := column.Options()
			if options != nil && options.Currency != "" && (oldest == 0 || column.ID < oldest) {
				oldest, found = column.ID, options.Currency
			}
		}
	}

	return found
}

// free gives a name that fits and that nothing in the model has, and takes it.
func free(name string, taken map[string]bool) string {
	chosen := name[:min(len(name), longestField)]
	for i := 2; taken[chosen]; i++ {
		suffix := fmt.Sprintf("_%d", i)
		chosen = name[:min(len(name), longestField-len(suffix))] + suffix
	}
	taken[chosen] = true

	return chosen
}

var gaps = regexp.MustCompile(`[_\s]+`)

func humanize(name string) string {
	words := []rune(strings.TrimSpace(gaps.ReplaceAllString(name, " ")))
	if len(words) == 0 {
		return name
	}
	words[0] = unicode.ToUpper(words[0])

	return string(words)
}
