// Package rollup answers questions from tables made beforehand: a copy of the rows of a
// model, or a rollup, which has its metrics already added up by some of its fields. Either
// one gives the answer of the source or refuses, and then the question goes to the source.
//
// The tables are in SQLite. Nothing here runs a query.
package rollup

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"fmt"
	"iter"
	"maps"
	"strings"
	"time"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/sqlgen"
)

// Source is what a table is made from.
type Source struct {
	Model *sqlgen.Model
	// Connection tells one database from another. It is whatever the application uses.
	Connection string
	Engine     string
	// Timezone is where the days of the organization begin, or empty.
	Timezone string
	// Today is for the defaults of parameters that move with the calendar.
	Today time.Time
}

// Stored is a table that was written: its name, and the Fingerprint of what wrote it.
type Stored struct{ Table, Fingerprint string }

// Column is one of the table to write. Its name is ours, never one of the model.
type Column struct {
	Name string
	Type model.FieldType
	Of   string // the field or metric it is for
}

// Reason is why a table does not answer a question.
type Reason string

const (
	// RowScope: the table has every row, and the person may not read them all.
	RowScope Reason = "row_scope"
	// DefinitionChanged: the model, the connection or the time zone is not the same.
	DefinitionChanged Reason = "definition_changed"
	Params            Reason = "params"

	TimeDimensionRaw       Reason = "time_dimension_raw"
	DimensionMissing       Reason = "dimension_missing"
	BucketOnPlainDimension Reason = "bucket_on_plain_dimension"
	BucketNotDerivable     Reason = "bucket_not_derivable"
	MetricMissing          Reason = "metric_missing"
	MetricNotAdditive      Reason = "metric_not_additive"
	MetricFilter           Reason = "metric_filter"
	FilterTimeUnaligned    Reason = "filter_time_unaligned"
	FilterNotCovered       Reason = "filter_not_covered"
	RollupFilterNotApplied Reason = "rollup_filter_not_applied"
	OrderByDerived         Reason = "order_by_derived"

	// RowsDiffer: the table was made with a join the question does not have, and the join
	// leaves rows out or repeats them.
	RowsDiffer Reason = "rows_differ"
	// TextComparison: the source may order texts, or take two of them for the same, in a
	// way that SQLite does not.
	TextComparison Reason = "text_comparison"
	// EmptyTotal: in ClickHouse the sum of no rows is zero, and not null.
	EmptyTotal Reason = "empty_total"
)

// table is what a copy and a rollup have in common.
type table struct {
	Source
	params      map[string]any
	fingerprint string
	columns     []Column
	joined      []sqlgen.Joined
}

func (s Source) table(definition *Definition) (table, error) {
	t := table{Source: s}
	d := s.Model.Definition()
	var required []any
	var names []string
	for _, param := range d.Params {
		if param.Required {
			required = append(required, param.Name)
			names = append(names, param.Name)
		}
	}
	if required != nil {
		return t, failure.New(failure.CopyNeedsParams,
			"A dataset with required parameters cannot be materialized: "+strings.Join(names, ", ")+".",
			failure.Details("params", required))
	}
	var err error
	if t.params, err = sqlgen.ResolveParams(s.Model, nil, s.Today); err != nil {
		return t, err
	}

	text, err := json.Marshal([]any{d, s.Connection, s.Engine, s.Timezone, definition, t.params}, json.Deterministic(true))
	sum := sha256.Sum256(text)
	t.fingerprint = hex.EncodeToString(sum[:])

	return t, err
}

// Fingerprint changes when anything that the rows depend on does, except the rows of the
// source.
func (t *table) Fingerprint() string { return t.fingerprint }
func (t *table) Columns() []Column   { return t.columns }

// ask checks what does not depend on the kind of table, and writes the question for the
// source: it tells which rows it is about, and how its columns are described.
func (t *table) ask(stored Stored, question sqlgen.Question, options sqlgen.Options) (*sqlgen.Query, Reason, error) {
	switch {
	case options.Rows != sqlgen.EveryRow:
		return nil, RowScope, nil
	case stored.Fingerprint != t.fingerprint || options.Timezone != t.Timezone:
		return nil, DefinitionChanged, nil
	case !maps.Equal(options.Params, t.params):
		return nil, Params, nil
	}
	query, err := sqlgen.Build(t.Model, question, t.Engine, options)
	if err == nil && t.Engine == sqlgen.ClickHouse && len(question.Dimensions) == 0 {
		return nil, EmptyTotal, nil
	}

	return query, "", err
}

// sameRows tells whether leaving out the joins that a question does not need changes its
// rows. alone: what those joins repeat was counted once.
func (t *table) sameRows(asked *sqlgen.Query, alone bool) bool {
	needed := map[string]bool{}
	for _, join := range asked.Joined {
		needed[join.Alias] = true
	}
	for _, join := range t.joined {
		if !needed[join.Alias] && (join.Inner || join.Many && !alone) {
			return false
		}
	}

	return true
}

// Answer is a question over the table. The rows of Query go through Finish.
type Answer struct {
	Query *sqlgen.Query
	// counts are the columns with a count, and weights the ones with the count of an
	// average, by the column with its sum.
	counts  []int
	weights map[int]int
}

const alias = "m"

// answer writes a question over the table, with the columns the question has at the source.
func answer(name string, fields []model.Field, metrics []model.Metric, question sqlgen.Question,
	asked *sqlgen.Query, options sqlgen.Options,
) (*Answer, error) {
	for i := range fields {
		fields[i].Label, fields[i].Table = fields[i].Name, alias
	}
	for i := range metrics {
		metrics[i].Label = metrics[i].Name
	}
	m, err := sqlgen.Prepare(model.Definition{
		Primary: alias, Tables: []model.Table{{Alias: alias, Name: name}}, Fields: fields, Metrics: metrics,
	})
	if err != nil {
		return nil, err
	}
	options.Params = nil
	query, err := sqlgen.Build(m, question, sqlgen.SQLite, options)
	if err != nil {
		return nil, err
	}
	query.Columns = asked.Columns

	return &Answer{Query: query}, nil
}

// Finish gives the rows the columns of the question. It changes the ones it receives.
func (a *Answer) Finish(rows [][]any) [][]any {
	for i, row := range rows {
		for column, weight := range a.weights {
			sum, isNumber := float(row[column])
			if count, _ := float(row[weight]); isNumber && count > 0 {
				row[column] = sum / count
			} else {
				row[column] = nil
			}
		}
		for _, column := range a.counts {
			if row[column] == nil {
				row[column] = int64(0) // counts of no rows add up to null
			}
		}
		rows[i] = row[:len(a.Query.Columns)]
	}

	return rows
}

func float(value any) (float64, bool) {
	switch value := value.(type) {
	case int64:
		return float64(value), true
	case float64:
		return value, true
	}

	return 0, false
}

// Cells prepares the rows of the source for the file. A value that is not of the type of
// its column would be compared or added in another way there, so it is an error.
func (t *table) Cells(rows iter.Seq2[[]any, error]) iter.Seq2[[]any, error] {
	return func(yield func([]any, error) bool) {
		for row, err := range rows {
			if err == nil && len(row) != len(t.columns) {
				err = fmt.Errorf("rollup: a row of %d cells for %d columns", len(row), len(t.columns))
			}
			cells := make([]any, len(row))
			for i := 0; i < len(row) && err == nil; i++ {
				column, ok := t.columns[i], false
				if cells[i], ok = cell(row[i], column.Type, t.Engine); !ok {
					err = failure.New(failure.CopyFailed,
						fmt.Sprintf("'%s' has a value that is not of its type (%s).", column.Of, column.Type),
						failure.Details("field", column.Of, "type", string(column.Type)))
				}
			}
			if err != nil {
				yield(nil, err)

				return
			}
			if !yield(cells, nil) {
				return
			}
		}
	}
}
