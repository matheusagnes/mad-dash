package model

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"app/engine/expr"
	"app/engine/failure"
	"app/engine/ordered"
)

const (
	maxTables     = 32
	maxKeyColumns = 8
	maxFields     = 200
	maxMetrics    = 100
	maxSegments   = 50
	maxParams     = 50
	maxSQL        = 20000
	maxDecimals   = 6
	// MaxDescription is in characters.
	MaxDescription = 1000
	// maxReferences is how many calculated fields, or metrics, may refer to one another in a
	// chain.
	maxReferences = 5
)

var (
	fieldTypes   = []FieldType{String, Number, Date, Datetime, Boolean}
	paramTypes   = []FieldType{String, Number, Date, DateRange}
	joinTypes    = []JoinType{LeftJoin, InnerJoin}
	cardinality  = []Cardinality{One, Many}
	aggregations = []Aggregation{Sum, Avg, Count, Min, Max, CountDistinct, Median, Percentile, StdDev, Variance}
	currencies   = []string{"BRL", "USD", "EUR"}

	// MetricOps apply to numbers that were aggregated, FilterOps to any field.
	MetricOps = []string{"=", "!=", ">", ">=", "<", "<=", "in", "not_in", "between"}
	FilterOps = append(slices.Clone(MetricOps), "is_null", "is_not_null", "contains", "starts_with", "ends_with")
)

// meanings are the semantic types, each with the one type of field it is for.
var meanings = []struct {
	name string
	of   FieldType
}{
	{"currency", Number}, {"percent", Number}, {"quantity", Number}, {"duration", Number},
	{"country", String}, {"url", String}, {"email", String}, {"identifier", String},
}

// Currencies are the ones an amount may be shown in.
func Currencies() []string { return slices.Clone(currencies) }

// Meanings are the semantic types a field of the type may have, or all of them for "".
func Meanings(of FieldType) []string {
	names := []string{}
	for _, meaning := range meanings {
		if of == "" || meaning.of == of {
			names = append(names, meaning.name)
		}
	}

	return names
}

// Checked is a definition that follows every rule below, with its parts by name.
type Checked struct {
	Definition  Definition
	Tables      map[string]*Table
	Fields      map[string]*Field
	Expressions map[string]expr.Node // of the calculated fields
	Metrics     map[string]*Metric
	// Calculations are the expressions of the metrics that are made of others.
	Calculations map[string]expr.Node
	Segments     map[string]*Segment
}

// Check applies the rules of a model. Whatever writes SQL starts here: it is what keeps
// the names in a definition from being anything but names.
func Check(definition Definition) (*Checked, error) {
	c := &Checked{
		Definition: definition,
		Tables:     map[string]*Table{}, Fields: map[string]*Field{},
		Expressions: map[string]expr.Node{}, Metrics: map[string]*Metric{}, Calculations: map[string]expr.Node{},
		Segments: map[string]*Segment{},
	}
	base := c.tables
	if definition.Base != "" {
		base = c.sql
	}
	for _, check := range []func() error{base, c.fields, c.segments, c.metrics, c.references, c.calculations} {
		if err := check(); err != nil {
			return nil, err
		}
	}

	return c, nil
}

func (c *Checked) sql() error {
	d := &c.Definition
	if !d.IsSQL() {
		return invalid(failure.Details("base", d.Base), `"base" must be one of: tables, sql.`)
	}
	for _, part := range []struct {
		name     string
		declared bool
	}{{"primary", d.Primary != ""}, {"tables", d.Tables != nil}, {"joins", d.Joins != nil}} {
		if part.declared {
			return invalid(failure.Details("field", part.name), `SQL-based datasets must not declare "%s".`, part.name)
		}
	}
	if strings.TrimSpace(d.SQL) == "" {
		return invalid(failure.Details("field", "sql"), `"sql" must be a non-empty SELECT statement.`)
	}
	if len(d.SQL) > maxSQL {
		return invalid(failure.Details("field", "sql"), "SQL is too long (%d chars, max %d).", len(d.SQL), maxSQL)
	}

	if len(d.Params) > maxParams {
		return invalid(nil, "Too many params (%d, max %d).", len(d.Params), maxParams)
	}
	seen := map[string]bool{}
	for i, param := range d.Params {
		if err := checkName(param.Name, "params[%d].name", i); err != nil {
			return err
		}
		if Clashes(seen, param) {
			return invalid(nil, "Duplicate param '%s'.", param.Name)
		}
		if err := oneOf(paramTypes, param.Type, failure.Details("param", param.Name), "params[%d].type", i); err != nil {
			return err
		}
		if part, problem := param.Problem(); problem != "" {
			return invalid(failure.Details("param", param.Name), "params[%d].%s %s", i, part, problem)
		}
	}

	return nil
}

// CheckSQL refuses a SELECT that does more than read, or whose :names are not the
// declared parameters. What is code in it depends on the database.
func (d *Definition) CheckSQL(engine string) error {
	unmatched, err := CheckSQL(d.SQL, engine, d.Params)
	if err == nil && unmatched != nil {
		err = invalid(unmatched, `"params" must declare exactly the :placeholders used in the SQL.`)
	}

	return err
}

func (c *Checked) tables() error {
	d := &c.Definition
	if len(d.Tables) == 0 {
		return invalid(nil, `Definition must declare a non-empty "tables" list.`)
	}
	if len(d.Tables) > maxTables {
		return invalid(nil, "Too many tables (%d, max %d).", len(d.Tables), maxTables)
	}
	for i := range d.Tables {
		table := &d.Tables[i]
		if err := checkName(table.Alias, "tables[%d].alias", i); err != nil {
			return err
		}
		if err := checkName(table.Name, "tables[%d].name", i); err != nil {
			return err
		}
		if table.Schema != "" {
			if err := checkName(table.Schema, "tables[%d].schema", i); err != nil {
				return err
			}
		}
		if c.Tables[table.Alias] != nil {
			return invalid(nil, "Duplicate table alias '%s'.", table.Alias)
		}
		c.Tables[table.Alias] = table

		if len(table.Key) > maxKeyColumns {
			return invalid(nil, "tables[%d].key may have at most %d columns.", i, maxKeyColumns)
		}
		for j, column := range table.Key {
			if err := checkName(column, "tables[%d].key[%d]", i, j); err != nil {
				return err
			}
			if slices.Contains(table.Key[:j], column) {
				return invalid(nil, "tables[%d].key must not repeat a column.", i)
			}
		}
	}
	if c.Tables[d.Primary] == nil {
		return invalid(failure.Details("primary", d.Primary), `"primary" must name a declared table alias.`)
	}

	return c.joins()
}

// joins must make a tree: with two ways to the same table there would be two answers.
func (c *Checked) joins() error {
	group := map[string]string{} // of tables connected so far, by the name of one of them
	for alias := range c.Tables {
		group[alias] = alias
	}
	for i, join := range c.Definition.Joins {
		for _, side := range []struct{ name, alias string }{{"left", join.Left}, {"right", join.Right}} {
			if c.Tables[side.alias] == nil {
				return invalid(failure.Details(side.name, side.alias), "joins[%d].%s must reference a declared table alias.", i, side.name)
			}
		}
		if join.Left == join.Right {
			return invalid(nil, "joins[%d] cannot join an alias to itself.", i)
		}
		if err := oneOf(joinTypes, join.Type, nil, "joins[%d].type", i); err != nil {
			return err
		}
		if len(join.On) == 0 {
			return invalid(nil, "joins[%d].on must be a non-empty list of column pairs.", i)
		}
		for j, pair := range join.On {
			if err := checkName(pair.Left, "joins[%d].on[%d].left", i, j); err != nil {
				return err
			}
			if err := checkName(pair.Right, "joins[%d].on[%d].right", i, j); err != nil {
				return err
			}
		}
		if join.Cardinality != "" {
			details := failure.Details("cardinality", string(join.Cardinality))
			if err := oneOf(cardinality, join.Cardinality, details, "joins[%d].cardinality", i); err != nil {
				return err
			}
		}

		from, to := group[join.Left], group[join.Right]
		if from == to {
			return invalid(nil, "Join graph has a cycle (joins[%d]: %s ↔ %s).", i, join.Left, join.Right)
		}
		for alias := range group {
			if group[alias] == from {
				group[alias] = to
			}
		}
	}

	var alone []any
	var names []string
	for _, table := range c.Definition.Tables {
		if group[table.Alias] != group[c.Definition.Primary] {
			alone = append(alone, table.Alias)
			names = append(names, table.Alias)
		}
	}
	if alone != nil {
		return invalid(failure.Details("aliases", alone),
			"Join graph is disconnected: no join path from primary to: %s.", strings.Join(names, ", "))
	}

	return nil
}

func (c *Checked) fields() error {
	fields := c.Definition.Fields
	if len(fields) == 0 {
		return invalid(nil, `Definition must declare a non-empty "fields" list.`)
	}
	if len(fields) > maxFields {
		return invalid(nil, "Too many fields (%d, max %d).", len(fields), maxFields)
	}
	for i := range fields {
		field := &fields[i]
		if err := checkName(field.Name, "fields[%d].name", i); err != nil {
			return err
		}
		if c.Fields[field.Name] != nil {
			return invalid(nil, "Duplicate field name '%s'.", field.Name)
		}
		c.Fields[field.Name] = field
		details := failure.Details("field", field.Name)
		if err := oneOf(fieldTypes, field.Type, details, "fields[%d].type", i); err != nil {
			return err
		}
		if err := c.source(i, field, details); err != nil {
			return err
		}
		if err := described(field.Description, details, "fields[%d]", i); err != nil {
			return err
		}
		at := fmt.Sprintf("fields[%d]", i)
		if err := meaning(at, field.Name, field.Type, field.SemanticType, field.FormatOptions, details); err != nil {
			return err
		}
	}

	return nil
}

// source is where the value of a field comes from.
func (c *Checked) source(i int, field *Field, details *ordered.Map) error {
	places := "table+column"
	if c.Definition.IsSQL() {
		places = "a column"
		if field.Table != "" {
			return invalid(details, "fields[%d] must not declare a table on a SQL-based dataset.", i)
		}
	}
	if (field.Table != "" || field.Column != "") == (field.Expression != "") {
		return invalid(details, "fields[%d] must have either %s or an expression, not both.", i, places)
	}

	if field.Column == "" && (field.Read != "" || field.Path != "") {
		return invalid(details, "fields[%d] has only the value of its expression: read and path are for a column.", i)
	}
	if field.Read != "" {
		if err := oneOf(Readings(field.Type), field.Read, details, "fields[%d].read", i); err != nil {
			return err
		}
	}
	if field.Path != "" && Keys(field.Path) == nil {
		return invalid(details, "fields[%d].path must be the names of the keys, as in address.city.", i)
	}

	if field.Expression != "" {
		node, err := expr.Parse(field.Expression)
		c.Expressions[field.Name] = node

		return in(err, "Field", "field", field.Name)
	}
	if !c.Definition.IsSQL() && c.Tables[field.Table] == nil {
		return invalid(failure.Details("field", field.Name, "table", field.Table),
			"fields[%d].table must reference a declared table alias.", i)
	}

	return checkName(field.Column, "fields[%d].column", i)
}

// in says whose expression an error is about.
func in(err error, what, key, name string) error {
	if refused, ok := err.(*failure.Error); ok {
		refused.Message = fmt.Sprintf("%s '%s': %s", what, name, refused.Message)
		refused.Details.Set(key, name)
	}

	return err
}

// meaning checks how a field or a metric is presented. An amount of money in a text would
// be a hint that nothing can follow.
func meaning(at, name string, kind FieldType, semanticType string, options *FormatOptions, details *ordered.Map) error {
	if semanticType == "" {
		if options != nil {
			return invalid(details, "%s.formatOptions requires a semanticType.", at)
		}

		return nil
	}

	var names []string
	var of FieldType
	for _, meaning := range meanings {
		names = append(names, meaning.name)
		if meaning.name == semanticType {
			of = meaning.of
		}
	}
	if err := oneOf(names, semanticType, details, "%s.semanticType", at); err != nil {
		return err
	}
	mismatch := &ordered.Map{}
	for key, value := range details.All() {
		mismatch.Set(key, value)
	}
	mismatch.Set("semanticType", semanticType)
	if kind != of {
		return invalid(mismatch, `%s.semanticType "%s" requires a %s field ('%s' is %s).`, at, semanticType, of, name, kind)
	}

	if options == nil {
		return nil
	}
	return checkOptions(options, semanticType, at+".formatOptions", mismatch, details)
}

// checkOptions takes the details of an option that does not go with the type, and of one
// that is wrong by itself.
func checkOptions(options *FormatOptions, semanticType, at string, mismatch, wrong *ordered.Map) error {
	if !slices.Contains(Meanings(Number), semanticType) {
		return invalid(mismatch, `%s does not apply to semanticType "%s".`, at, semanticType)
	}
	if options.Currency != "" {
		if semanticType != "currency" {
			return invalid(mismatch, `%s.currency requires semanticType "currency".`, at)
		}
		if err := oneOf(currencies, options.Currency, wrong, "%s.currency", at); err != nil {
			return err
		}
	}
	if options.Decimals != nil && (*options.Decimals < 0 || *options.Decimals > maxDecimals) {
		return invalid(wrong, "%s.decimals must be an integer between 0 and %d.", at, maxDecimals)
	}
	if options.Unit != "" {
		if semanticType != "duration" {
			return invalid(mismatch, `%s.unit requires semanticType "duration".`, at)
		}
		if err := oneOf(TimeUnits, options.Unit, wrong, "%s.unit", at); err != nil {
			return err
		}
	}
	if options.Scale != nil && !Scales(*options.Scale) {
		return invalid(wrong, "%s.scale must be a number other than zero.", at)
	}
	for name, text := range map[string]string{"prefix": options.Prefix, "suffix": options.Suffix} {
		if len([]rune(text)) > MaxAffix {
			return invalid(wrong, "%s.%s must have at most %d characters.", at, name, MaxAffix)
		}
	}

	return nil
}

func (c *Checked) metrics() error {
	metrics := c.Definition.Metrics
	if len(metrics) > maxMetrics {
		return invalid(nil, "Too many metrics (%d, max %d).", len(metrics), maxMetrics)
	}
	for i := range metrics {
		metric := &metrics[i]
		if err := checkName(metric.Name, "metrics[%d].name", i); err != nil {
			return err
		}
		if c.Metrics[metric.Name] != nil {
			return invalid(nil, "Duplicate metric name '%s'.", metric.Name)
		}
		if c.Fields[metric.Name] != nil {
			return invalid(nil, "Metric '%s' collides with a field of the same name.", metric.Name)
		}
		c.Metrics[metric.Name] = metric

		details := failure.Details("metric", metric.Name)
		at := fmt.Sprintf("metrics[%d]", i)
		if err := meaning(at, metric.Name, Number, metric.SemanticType, metric.FormatOptions, details); err != nil {
			return err
		}
		if err := described(metric.Description, details, "%s", at); err != nil {
			return err
		}
		if metric.Expression != "" {
			if metric.Agg != "" || metric.Field != "" || len(metric.Filter) > 0 {
				return invalid(details, "%s must have either agg+field or an expression, not both.", at)
			}
			node, err := expr.ParseMetric(metric.Expression)
			if err != nil {
				return in(err, "Metric", "metric", metric.Name)
			}
			c.Calculations[metric.Name] = node

			continue
		}
		if err := oneOf(aggregations, metric.Agg, details, "%s.agg", at); err != nil {
			return err
		}
		if (metric.Agg == Percentile) != (metric.Percentile != 0) || metric.Percentile < 0 || metric.Percentile >= 100 {
			return invalid(details, `%s.percentile must be a number above 0 and below 100, with agg "percentile" and no other.`, at)
		}
		if metric.Field == AllRows {
			if metric.Agg != Count {
				return invalid(details, `Metric '%s': field "*" is only valid with agg "count".`, metric.Name)
			}
		} else if c.Fields[metric.Field] == nil {
			return c.unknown(fmt.Sprintf("Metric '%s' references unknown field '%s'.", metric.Name, metric.Field),
				metric.Field, "metric", metric.Name, "field", metric.Field)
		} else if metric.Agg.measures() && c.Fields[metric.Field].Type != Number {
			return invalid(details, `Metric '%s': agg "%s" needs a field of numbers.`, metric.Name, metric.Agg)
		}

		if err := c.conditions("Metric", "metric", metric.Name, metric.Filter); err != nil {
			return err
		}
	}

	return nil
}

func (c *Checked) segments() error {
	segments := c.Definition.Segments
	if len(segments) > maxSegments {
		return invalid(nil, "Too many segments (%d, max %d).", len(segments), maxSegments)
	}
	for i := range segments {
		segment := &segments[i]
		if err := checkName(segment.Name, "segments[%d].name", i); err != nil {
			return err
		}
		if c.Segments[segment.Name] != nil {
			return invalid(nil, "Duplicate segment name '%s'.", segment.Name)
		}
		details := failure.Details("segment", segment.Name)
		if err := described(segment.Description, details, "segments[%d]", i); err != nil {
			return err
		}
		if len(segment.Filter) == 0 {
			return invalid(details, "Segment '%s' needs at least one condition.", segment.Name)
		}
		for _, filter := range segment.Filter {
			if filter.Segment != "" {
				return invalid(details, "Segment '%s' cannot be made of another segment.", segment.Name)
			}
		}
		if err := c.conditions("Segment", "segment", segment.Name, segment.Filter); err != nil {
			return err
		}
		c.Segments[segment.Name] = segment
	}

	return nil
}

// conditions checks the ones of a metric or of a segment.
func (c *Checked) conditions(what, key, name string, filters []Filter) error {
	details := failure.Details(key, name)
	for i, filter := range filters {
		switch {
		case filter.Segment != "":
			if c.Segments[filter.Segment] == nil {
				return failure.New(failure.UnknownField, fmt.Sprintf("%s '%s': unknown segment '%s'.", what, name, filter.Segment),
					failure.Details(key, name, "segment", filter.Segment, "suggestion", Suggest(filter.Segment, slices.Collect(maps.Keys(c.Segments)))))
			}
		case filter.Field == "" || filter.Op == "":
			return invalid(details, "%s '%s': filter[%d] must be {field, op, value?}.", what, name, i)
		case c.Fields[filter.Field] == nil:
			return c.unknown(fmt.Sprintf("%s '%s': filter references unknown field '%s'.", what, name, filter.Field),
				filter.Field, key, name, "field", filter.Field)
		case !slices.Contains(FilterOps, filter.Op):
			return invalid(details, "%s '%s': unknown filter op '%s'.", what, name, filter.Op)
		}
	}

	return nil
}

func described(description string, details *ordered.Map, at string, args ...any) error {
	if len([]rune(description)) > MaxDescription {
		return invalid(details, "%s.description must have at most %d characters.", fmt.Sprintf(at, args...), MaxDescription)
	}

	return nil
}

// references makes sure that writing out a calculated field ends.
func (c *Checked) references() error {
	reads := map[string][]string{}
	var names []string
	for _, field := range c.Definition.Fields {
		names = append(names, field.Name)
		node := c.Expressions[field.Name]
		if node == nil {
			continue
		}
		reads[field.Name] = expr.Fields(node)
		for _, name := range reads[field.Name] {
			if c.Fields[name] != nil {
				continue
			}
			hint := ""
			if c.Metrics[name] != nil {
				hint = fmt.Sprintf(" ('%s' is a metric; expressions may only reference fields)", name)
			}

			return c.unknown(fmt.Sprintf("Field '%s' references unknown field '%s'%s.", field.Name, name, hint),
				name, "field", field.Name, "ref", name)
		}
	}

	return ends(names, reads, "field")
}

// calculations does the same for the metrics that are made of others.
func (c *Checked) calculations() error {
	reads := map[string][]string{}
	var names []string
	for _, metric := range c.Definition.Metrics {
		names = append(names, metric.Name)
	}
	for _, name := range names {
		node := c.Calculations[name]
		if node == nil {
			continue
		}
		reads[name] = expr.Fields(node)
		for _, read := range reads[name] {
			if c.Metrics[read] != nil {
				continue
			}
			hint := ""
			if c.Fields[read] != nil {
				hint = fmt.Sprintf(" ('%s' is a field; make a metric that adds it up or counts it, and use that one)", read)
			}

			return failure.New(failure.UnknownField, fmt.Sprintf("Metric '%s' uses unknown metric '%s'%s.", name, read, hint),
				failure.Details("metric", name, "ref", read, "suggestion", Suggest(read, names)))
		}
	}

	return ends(names, reads, "metric")
}

// ends refuses names that lead back to themselves, or through too many others.
func ends(names []string, reads map[string][]string, kind string) error {
	depths := map[string]int{}
	var path []string // from the first name to the one being visited
	var depth func(string) (int, error)
	depth = func(name string) (int, error) {
		if _, calculated := reads[name]; !calculated || depths[name] > 0 {
			return depths[name], nil
		}
		if start := slices.Index(path, name); start >= 0 {
			around := strings.Join(append(slices.Clone(path[start:]), name), " → ")

			return 0, failure.New(failure.InvalidExpression,
				fmt.Sprintf("Circular reference detected in %s '%s': %s.", kind, name, around), failure.Details(kind, name, "path", around))
		}
		path = append(path, name)
		deepest := 0
		for _, next := range reads[name] {
			inner, err := depth(next)
			if err != nil {
				return 0, err
			}
			deepest = max(deepest, inner)
		}
		path = path[:len(path)-1]
		depths[name] = deepest + 1

		return depths[name], nil
	}
	for _, name := range names {
		levels, err := depth(name)
		if err != nil {
			return err
		}
		if levels > maxReferences {
			return failure.New(failure.InvalidExpression, fmt.Sprintf(
				"%s '%s': calculated-%s references nest deeper than %d levels.", strings.ToUpper(kind[:1])+kind[1:], name, kind, maxReferences),
				failure.Details(kind, name))
		}
	}

	return nil
}

func (c *Checked) unknown(message, name string, details ...any) error {
	var names []string
	for _, field := range c.Definition.Fields {
		names = append(names, field.Name)
	}

	return failure.New(failure.UnknownField, message,
		failure.Details(append(details, "suggestion", Suggest(name, names))...))
}

func checkName(name, at string, args ...any) error {
	if IsIdentifier(name) {
		return nil
	}
	details := &ordered.Map{}
	details.Set("value", name)

	return invalid(details, "%s must match /^[A-Za-z_][A-Za-z0-9_]{0,63}$/.", fmt.Sprintf(at, args...))
}

func oneOf[T ~string](allowed []T, value T, details *ordered.Map, at string, args ...any) error {
	if slices.Contains(allowed, value) {
		return nil
	}
	names := make([]string, len(allowed))
	for i, name := range allowed {
		names[i] = string(name)
	}

	return invalid(details, "%s must be one of: %s.", fmt.Sprintf(at, args...), strings.Join(names, ", "))
}

func invalid(details *ordered.Map, message string, args ...any) error {
	return failure.New(failure.Invalid, fmt.Sprintf(message, args...), details)
}
