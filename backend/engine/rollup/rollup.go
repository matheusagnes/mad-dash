package rollup

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"app/engine/model"
	"app/engine/ordered"
	"app/engine/sqlgen"
)

// Rollup is a definition that can be made from its source. The columns of its table are
// the dimensions, the period, and what the metrics are made of: an average cannot be
// averaged again, so it is a sum and a count, and a metric with an expression is the ones
// it uses.
type Rollup struct {
	table
	definition Definition
	parts      []part
	question   sqlgen.Question
	model      *sqlgen.Model // with the parts for metrics
}

// part is a sum, count, minimum or maximum. Two metrics with the same one share it.
type part struct {
	metric model.Metric
	key    string
}

// New checks a definition against the model.
func New(source Source, definition Definition) (*Rollup, error) {
	common, err := source.table(&definition)
	if err != nil {
		return nil, err
	}
	definition.Filters = source.Model.Conditions(definition.Filters)
	r := &Rollup{table: common, definition: definition}
	if err := r.group(); err != nil {
		return nil, err
	}
	if err := r.measure(); err != nil {
		return nil, err
	}
	for i, filter := range definition.Filters {
		if source.Model.Metric(filter.Field) != nil {
			return nil, refuse(fmt.Sprintf("filters.%d.field", i), "metric_filter",
				"A rollup can only bake in filters on fields: groups left out would be missing from the larger ones.")
		}
		if r.moves(filter) {
			return nil, refuse(fmt.Sprintf("filters.%d.value", i), "moving_period",
				"A rollup cannot bake in a period that moves with the calendar.")
		}
	}
	r.question.Filters = definition.Filters

	query, err := r.Fill(1, time.Unix(0, 0))
	if err != nil {
		return nil, err
	}
	r.joined = query.Joined

	return r, r.checkFanout(query)
}

func (r *Rollup) moves(filter model.Filter) bool {
	return r.isDate(filter) && sqlgen.Moves(filter)
}

func (r *Rollup) isDate(filter model.Filter) bool {
	field := r.Model.Field(filter.Field)

	return field != nil && (field.Type == model.Date || field.Type == model.Datetime)
}

func (r *Rollup) group() error {
	d := r.definition
	names := slices.Clone(d.Dimensions)
	if d.Time != nil {
		names = append(names, d.Time.Field)
	}
	for i, name := range names {
		field := r.Model.Field(name)
		if field == nil {
			return refuse("dimensions", "unknown_field", fmt.Sprintf("Unknown field '%s'.", name), "name", name)
		}
		dimension := sqlgen.Dimension{Field: name}
		if i == len(d.Dimensions) {
			if field.Type != model.Date && field.Type != model.Datetime {
				return refuse("timeDimension.field", "not_a_date", fmt.Sprintf("The time dimension '%s' is not a date field.", name))
			}
			dimension.Bucket = d.Time.Grain
		} else if field.Type == model.Datetime {
			return refuse("dimensions", "datetime_dimension",
				fmt.Sprintf("'%s' has a time, so it can only be the time dimension.", name), "name", name)
		}
		r.question.Dimensions = append(r.question.Dimensions, dimension)
		r.columns = append(r.columns, Column{fmt.Sprintf("d%d", i), stored(field.Type), name})
	}

	return nil
}

func (r *Rollup) measure() error {
	for _, name := range r.definition.Metrics {
		metric := r.Model.Metric(name)
		if metric == nil {
			return refuse("metrics", "unknown_metric", fmt.Sprintf("Unknown metric '%s'.", name), "name", name)
		}
		if r.Model.IsSensitive(name) {
			return refuse("metrics", string(MetricRounded), fmt.Sprintf(
				"Metric '%s' cannot be pre-aggregated: it compares, rounds or divides by an amount, "+
					"where the last decimal decides.", name), "metric", name)
		}
		for _, metric := range r.Model.Parts(name) {
			if slices.ContainsFunc(metric.Filter, r.moves) {
				return refuse("metrics", "moving_period",
					fmt.Sprintf("Metric '%s' cannot be pre-aggregated: its period moves with the calendar.", name), "metric", name)
			}
			parts, err := partsOf(*metric)
			if err != nil {
				return err
			}
			if parts == nil {
				return refuse("metrics", string(MetricNotAdditive), fmt.Sprintf(
					"Metric '%s' (%s) cannot be pre-aggregated: its value at one grain says nothing about its value at another.",
					metric.Name, metric.Agg), "metric", metric.Name)
			}
			for _, part := range parts {
				if r.find(part) < 0 {
					kind := model.Number
					if part.metric.Agg == model.Min || part.metric.Agg == model.Max {
						kind = r.Model.Field(part.metric.Field).Type
					}
					r.columns = append(r.columns, Column{fmt.Sprintf("m%d", len(r.parts)), kind, metric.Name})
					r.parts = append(r.parts, part)
				}
			}
		}
	}

	definition := r.Model.Definition()
	definition.Metrics = nil
	for i, part := range r.parts {
		part.metric.Name = fmt.Sprintf("m%d", i)
		for r.Model.Field(part.metric.Name) != nil {
			part.metric.Name += "_"
		}
		definition.Metrics = append(definition.Metrics, part.metric)
		r.question.Metrics = append(r.question.Metrics, part.metric.Name)
	}
	var err error
	r.model, err = sqlgen.Prepare(definition)

	return err
}

// partsOf is empty for what cannot be put together again, as a count of distinct values.
func partsOf(metric model.Metric) ([]part, error) {
	var aggregations []model.Aggregation
	switch metric.Agg {
	case model.CountDistinct, model.Median, model.Percentile, model.StdDev, model.Variance:
		return nil, nil
	case model.Avg:
		aggregations = []model.Aggregation{model.Sum, model.Count}
	default:
		aggregations = []model.Aggregation{metric.Agg}
	}
	var parts []part
	for _, agg := range aggregations {
		metric.Agg = agg
		key := []any{string(agg), metric.Field}
		for _, filter := range metric.Filter {
			text, err := signature(filter)
			if err != nil {
				return nil, err
			}
			key = append(key, text)
		}
		text, err := ordered.Canonical(key)
		if err != nil {
			return nil, err
		}
		parts = append(parts, part{metric, string(text)})
	}

	return parts, nil
}

// signature is the same for filters that say the same.
func signature(filter model.Filter) (string, error) {
	text, err := ordered.Canonical([]any{filter.Field, filter.Op, filter.Value})

	return string(text), err
}

func (r *Rollup) find(wanted part) int {
	return slices.IndexFunc(r.parts, func(part part) bool { return part.key == wanted.key })
}

// checkFanout refuses groups that cannot be added up. An order with two products is in the
// groups of both, and its total is once in each.
func (r *Rollup) checkFanout(query *sqlgen.Query) error {
	if query.Inflated {
		return refuse("dimensions", "fanout_unsafe", "This model has a to-many join the compiler cannot deduplicate "+
			"(no key declared), so its aggregates cannot be stored and re-aggregated safely.")
	}
	if len(query.Deduplicated) == 0 {
		return nil
	}
	for _, dimension := range r.question.Dimensions {
		alone := sqlgen.Question{Dimensions: []sqlgen.Dimension{dimension}}
		reads, err := sqlgen.Build(r.model, alone, r.Engine, r.options(1, time.Unix(0, 0)))
		if err != nil {
			return err
		}
		if slices.ContainsFunc(reads.Joined, func(join sqlgen.Joined) bool { return join.Many }) {
			return refuse("dimensions", "fanout_dimension", fmt.Sprintf(
				"Dimension '%s' comes from a to-many side of this model, so its stored groups repeat rows that "+
					"other aggregates deduplicate — summing them would double count.", dimension.Field),
				"dimension", dimension.Field)
		}
	}

	return nil
}

func (r *Rollup) options(rows int, now time.Time) sqlgen.Options {
	return sqlgen.Options{MaxRows: rows, Rows: sqlgen.EveryRow, Timezone: r.Timezone, Week: r.Week, Now: now, Params: r.params}
}

// With is the same rollup, for questions that use more metrics. What they are made of has
// to be in it already.
func (r *Rollup) With(metrics ...model.Metric) (*Rollup, error) {
	m, err := r.Model.With(metrics...)
	if err != nil {
		return nil, err
	}
	more := *r
	more.Model = m

	return &more, nil
}

// Fill writes the query for the rows of the rollup. It asks for one more than rows.
func (r *Rollup) Fill(rows int, now time.Time) (*sqlgen.Query, error) {
	return sqlgen.Build(r.model, r.question, r.Engine, r.options(rows, now))
}

// Ask writes a question over the rollup, or says why it has to go to the source. The
// options are the ones for the source. The error is of the question, and the source gives
// the same.
func (r *Rollup) Ask(stored Stored, question sqlgen.Question, options sqlgen.Options) (*sqlgen.Query, Reason, error) {
	question.Filters = r.Model.Conditions(question.Filters)
	asked, reason, err := r.ask(stored, question, options)
	if err != nil || reason != "" {
		return nil, reason, err
	}
	question.Filters = slices.Clone(question.Filters)
	for i, filter := range question.Filters {
		if r.isDate(filter) {
			if question.Filters[i], err = options.Dated(filter); err != nil {
				return nil, "", err
			}
		}
	}
	over, reason, err := r.rewrite(question)
	if err != nil || reason != "" {
		return nil, reason, err
	}
	if !r.sameRows(asked, true) {
		return nil, RowsDiffer, nil
	}

	fields := make([]model.Field, len(r.columns))
	for i, column := range r.columns {
		fields[i] = model.Field{Name: over.prefix + column.Name, Type: column.Type, Column: column.Name}
	}
	out, err := answer(stored.Table, fields, over.metrics, over.question, asked, options)

	return out, "", err
}

// rewritten is a question in terms of the columns of the table. Its metrics keep their
// names, and everything else has a prefix that none of them begins with.
type rewritten struct {
	question sqlgen.Question
	prefix   string
	metrics  []model.Metric
}

func (r *Rollup) rewrite(question sqlgen.Question) (rewritten, Reason, error) {
	out := rewritten{question: sqlgen.Question{Metrics: question.Metrics, Limit: question.Limit}, prefix: "_"}
	for _, metric := range r.Model.Definition().Metrics {
		for strings.HasPrefix(metric.Name, out.prefix) {
			out.prefix += "_"
		}
	}
	if reason := r.dimensions(question, &out); reason != "" {
		return out, reason, nil
	}
	defined := map[string]bool{}
	for _, name := range question.Metrics {
		if r.Model.IsSensitive(name) {
			return out, MetricRounded, nil
		}
		if reason, err := r.metric(name, defined, &out); reason != "" || err != nil {
			return out, reason, err
		}
	}
	if reason, err := r.filters(question, &out); reason != "" || err != nil {
		return out, reason, err
	}

	for _, order := range question.OrderBy {
		at := slices.IndexFunc(question.Dimensions, func(d sqlgen.Dimension) bool { return d.Field == order.Ref })
		if at >= 0 {
			order.Ref = out.question.Dimensions[at].Field
		}
		out.question.OrderBy = append(out.question.OrderBy, order)
	}
	if reason := textOrder(r.Model, question, r.Engine); reason != "" {
		return out, reason, nil
	}
	// The source made the groups, so its rules for texts only matter when some are joined.
	if r.joins(question) {
		for _, dimension := range question.Dimensions {
			if textual(r.Model.Field(dimension.Field)) && !sameTexts(r.Engine) {
				return out, TextComparison, nil
			}
		}
		for _, name := range question.Metrics {
			for _, metric := range r.Model.Parts(name) {
				if (metric.Agg == model.Min || metric.Agg == model.Max) && textual(r.Model.Field(metric.Field)) && !sortedTexts(r.Engine) {
					return out, TextComparison, nil
				}
			}
		}
	}

	return out, "", nil
}

func (r *Rollup) dimensions(question sqlgen.Question, out *rewritten) Reason {
	period := r.definition.Time
	for _, dimension := range question.Dimensions {
		at := slices.Index(r.definition.Dimensions, dimension.Field)
		switch {
		case period != nil && dimension.Field == period.Field:
			at = len(r.definition.Dimensions)
			if dimension.Bucket == "" && !r.isDay() {
				return TimeDimensionRaw
			}
			if dimension.Bucket != "" && !slices.Contains(coarser[period.Grain], dimension.Bucket) {
				return BucketNotDerivable
			}
		case at < 0:
			return DimensionMissing
		case dimension.Bucket != "":
			return BucketOnPlainDimension
		}
		out.question.Dimensions = append(out.question.Dimensions,
			sqlgen.Dimension{Field: out.prefix + r.columns[at].Name, Bucket: dimension.Bucket})
	}

	return ""
}

// isDay tells whether the periods are the very dates of the source.
func (r *Rollup) isDay() bool {
	period := r.definition.Time

	return period.Grain == "day" && r.Model.Field(period.Field).Type == model.Date
}

// joins tells whether a question puts stored groups together.
func (r *Rollup) joins(question sqlgen.Question) bool {
	for _, stored := range r.question.Dimensions {
		if !slices.ContainsFunc(question.Dimensions, func(asked sqlgen.Dimension) bool {
			return asked.Field == stored.Field && (asked.Bucket == stored.Bucket || asked.Bucket == "")
		}) {
			return true
		}
	}

	return false
}

// metric defines a metric of the model over the columns that have what it is made of.
func (r *Rollup) metric(name string, defined map[string]bool, out *rewritten) (Reason, error) {
	if defined[name] {
		return "", nil
	}
	defined[name] = true
	metric := *r.Model.Metric(name)
	if metric.Expression != "" {
		for _, used := range r.Model.Uses(name) {
			if reason, err := r.metric(used, defined, out); reason != "" || err != nil {
				return reason, err
			}
		}
		out.metrics = append(out.metrics, metric)

		return "", nil
	}

	parts, err := partsOf(metric)
	if err != nil {
		return "", err
	}
	if parts == nil {
		return MetricNotAdditive, nil
	}
	sums := make([]model.Metric, len(parts))
	for i, part := range parts {
		at := r.find(part)
		if at < 0 {
			return MetricMissing, nil
		}
		sums[i] = model.Metric{
			Name: fmt.Sprintf("%ss%d", out.prefix, len(out.metrics)+i), Agg: part.metric.Agg,
			Field: out.prefix + r.columns[len(r.question.Dimensions)+at].Name,
		}
		if part.metric.Agg == model.Count {
			sums[i].Agg = model.Sum
		}
	}
	switch metric.Agg {
	case model.Avg:
		out.metrics = append(out.metrics, append(sums, model.Metric{Name: name, Expression: sums[0].Name + " / " + sums[1].Name})...)
	case model.Count: // which is zero for no rows, and their sum is null
		out.metrics = append(out.metrics, append(sums, model.Metric{Name: name, Expression: "coalesce(" + sums[0].Name + ", 0)"})...)
	default:
		sums[0].Name = name
		out.metrics = append(out.metrics, sums[0])
	}

	return "", nil
}

func (r *Rollup) filters(question sqlgen.Question, out *rewritten) (Reason, error) {
	missing := map[string]bool{}
	baked := map[string]bool{}
	for _, filter := range r.definition.Filters {
		text, err := signature(filter)
		if err != nil {
			return "", err
		}
		missing[text], baked[text] = true, true
	}
	for _, filter := range question.Filters {
		text, err := signature(filter)
		if err != nil {
			return "", err
		}
		if baked[text] {
			delete(missing, text)

			continue
		}
		if r.Model.Metric(filter.Field) != nil {
			return MetricFilter, nil
		}
		at := slices.IndexFunc(r.question.Dimensions, func(d sqlgen.Dimension) bool { return d.Field == filter.Field })
		if at < 0 {
			return FilterNotCovered, nil
		}
		if textual(r.Model.Field(filter.Field)) && !textFilter(filter, r.Engine) {
			return TextComparison, nil
		}
		if bucket := r.question.Dimensions[at].Bucket; bucket != "" && !dayFilter(filter, bucket, r.Week) {
			return FilterTimeUnaligned, nil
		}
		filter.Field = out.prefix + r.columns[at].Name
		out.question.Filters = append(out.question.Filters, filter)
	}
	if len(missing) > 0 {
		return RollupFilterNotApplied, nil
	}

	return "", nil
}
