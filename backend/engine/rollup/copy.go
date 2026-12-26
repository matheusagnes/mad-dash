package rollup

import (
	"fmt"
	"slices"
	"time"

	"app/engine/model"
	"app/engine/sqlgen"
)

// Copy has the rows of a model, with one column for each field. Of a datetime it only
// keeps the day, which is what charts group and filter by.
type Copy struct{ table }

func NewCopy(source Source) (*Copy, error) {
	common, err := source.table(nil)
	if err != nil {
		return nil, err
	}
	c := &Copy{common}
	for i, field := range source.Model.Definition().Fields {
		c.columns = append(c.columns, Column{fmt.Sprintf("d%d", i), stored(field.Type), field.Name})
	}
	query, err := c.Fill(1, time.Unix(0, 0))
	if err != nil {
		return nil, err
	}
	c.joined = query.Joined

	return c, nil
}

func stored(kind model.FieldType) model.FieldType {
	if kind == model.Datetime {
		return model.Date
	}

	return kind
}

// With is the same copy, for questions that use more metrics.
func (c *Copy) With(metrics ...model.Metric) (*Copy, error) {
	m, err := c.Model.With(metrics...)
	if err != nil {
		return nil, err
	}
	more := *c
	more.Model = m

	return &more, nil
}

// Fill writes the query for the rows of the copy. It asks for one more than rows.
func (c *Copy) Fill(rows int, now time.Time) (*sqlgen.Query, error) {
	return sqlgen.Rows(c.Model, c.Engine, sqlgen.Options{
		MaxRows: rows, Rows: sqlgen.EveryRow, Timezone: c.Timezone, Week: c.Week, Now: now, Params: c.params,
	})
}

// Ask writes a question over the copy, or says why it has to go to the source. The options
// are the ones for the source. The error is of the question, and the source gives the same.
func (c *Copy) Ask(stored Stored, question sqlgen.Question, options sqlgen.Options) (*sqlgen.Query, Reason, error) {
	question.Filters = c.Model.Conditions(question.Filters)
	asked, reason, err := c.ask(stored, question, options)
	if err != nil || reason != "" {
		return nil, reason, err
	}
	if reason := c.refuses(question); reason != "" {
		return nil, reason, nil
	}
	if len(asked.Deduplicated) > 0 || !c.sameRows(asked, false) {
		return nil, RowsDiffer, nil
	}

	definition := c.Model.Definition()
	fields := make([]model.Field, len(definition.Fields))
	for i, field := range definition.Fields {
		fields[i] = model.Field{Name: field.Name, Type: c.columns[i].Type, Column: c.columns[i].Name}
	}
	metrics := slices.Clone(definition.Metrics)
	for i := range metrics {
		metrics[i].Filter = c.Model.Conditions(metrics[i].Filter)
	}
	out, err := answer(stored.Table, fields, metrics, question, asked, options)

	return out, "", err
}

func (c *Copy) refuses(question sqlgen.Question) Reason {
	m := c.Model
	for _, dimension := range question.Dimensions {
		field := m.Field(dimension.Field)
		if field.Type == model.Datetime && dimension.Bucket == "" {
			return TimeDimensionRaw
		}
		if textual(field) && !sameTexts(c.Engine) {
			return TextComparison
		}
	}

	var metrics []*model.Metric
	for _, name := range question.Metrics {
		if m.IsSensitive(name) {
			return MetricRounded
		}
		metrics = append(metrics, m.Parts(name)...)
	}
	filters := question.Filters
	for _, filter := range question.Filters {
		if metric := m.Metric(filter.Field); metric != nil {
			// The sum of a hundred times 0.1 is not 10 in a float64, and is in a decimal.
			if metric.Agg == model.Sum || metric.Agg == model.Avg || metric.Expression != "" {
				return MetricFilter
			}
			metrics = append(metrics, metric)
		}
	}
	for _, metric := range metrics {
		filters = append(filters[:len(filters):len(filters)], metric.Filter...)
		if metric.Agg == model.Count {
			continue
		}
		field := m.Field(metric.Field)
		if field.Type == model.Datetime {
			return TimeDimensionRaw
		}
		if field.Type == model.Number || field.Type == model.Boolean {
			continue
		}
		switch metric.Agg {
		case model.Sum, model.Avg: // of what is not a number, each database makes its own
			if c.Engine != sqlgen.SQLite {
				return TextComparison
			}
		case model.CountDistinct:
			if textual(field) && !sameTexts(c.Engine) {
				return TextComparison
			}
		default:
			if textual(field) && !sortedTexts(c.Engine) {
				return TextComparison
			}
		}
	}
	for _, filter := range filters {
		switch field := m.Field(filter.Field); {
		case field == nil:
		case field.Type == model.String && !textFilter(filter, c.Engine):
			return TextComparison
		case field.Type == model.Datetime && !dayFilter(filter, "day", 0):
			return FilterTimeUnaligned
		}
	}

	return textOrder(m, question, c.Engine)
}

// textOrder refuses to sort by a text where its order is not the one of the bytes.
func textOrder(m *sqlgen.Model, question sqlgen.Question, engine string) Reason {
	for _, order := range question.OrderBy {
		field := m.Field(order.Ref)
		if metric := m.Metric(order.Ref); metric != nil && (metric.Agg == model.Min || metric.Agg == model.Max) {
			field = m.Field(metric.Field)
		}
		if textual(field) && !sortedTexts(engine) {
			return TextComparison
		}
	}

	return ""
}
