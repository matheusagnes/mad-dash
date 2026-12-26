package widget

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"app/engine/calculation"
	"app/engine/failure"
	"app/engine/model"
	"app/engine/ordered"
	"app/engine/params"
	"app/engine/pivot"
	"app/engine/sqlgen"
)

// Kind is where the numbers come from.
type Kind string

const (
	SQL   Kind = "sql"   // a SELECT
	Model Kind = "model" // a question to a model
	Pivot Kind = "pivot" // the same, folded into a table with two axes
)

const (
	maxParams = 20
	maxEmit   = 8
	maxSQL    = 100_000

	maxReads     = 10
	maxAnswered  = 300
	maxTableName = 255
)

// Spec is what is stored for one widget.
type Spec struct {
	Kind Kind `json:"-"`

	SQL string `json:"sql,omitzero"`
	// Reads are what the SELECT reads by a :name besides the tables.
	Reads []Read `json:"reads,omitzero"`
	// Columns are the ones that the SELECT gave when somebody ran it, for a question to read.
	Answers []Answered       `json:"columns,omitzero"`
	Limit   int              `json:"limit,omitzero"` // of the rows of the SELECT, zero for as many as allowed
	Query   *sqlgen.Question `json:"query,omitzero"`
	Goal    *Goal            `json:"goal,omitzero"`
	Pivot   *pivot.Spec      `json:"pivot,omitzero"`

	Params  []Param `json:"params"`
	Map     *Map    `json:"map,omitzero"`
	Display Display `json:"display"`
}

// Param is a value the reader of a dashboard may choose.
type Param struct {
	Name     string          `json:"name"`
	Label    string          `json:"label,omitzero"`
	Kind     string          `json:"kind,omitzero"` // search, select
	Type     model.FieldType `json:"type"`
	Options  []any           `json:"options,omitzero"`
	Default  any             `json:"default,omitzero"`
	Required bool            `json:"required,omitzero"`
	// These are as in the parameters of a model.
	Multiple bool   `json:"multiple,omitzero"`
	Column   string `json:"column,omitzero"`
	Op       string `json:"op,omitzero"`
	Time     bool   `json:"time,omitzero"`
}

// ByTable is the type of a parameter that chooses a table among its options.
const ByTable model.FieldType = "table"

// Read is a model, or a saved question, that a SELECT reads by a name.
type Read struct {
	Name string `json:"name"`
	sqlgen.Source
}

// Answered is a column of a SELECT.
type Answered struct {
	Name string          `json:"name"`
	Type model.FieldType `json:"type"`
}

// InSQL is what the parameter does in a query, without the control that it has.
func (p *Param) InSQL() model.Param {
	return model.Param{
		Name: p.Name, Type: p.Type, Default: p.Default, Required: p.Required,
		Multiple: p.Multiple, Column: p.Column, Op: p.Op, Time: p.Time,
	}
}

var identifier = regexp.MustCompile(`\A[A-Za-z_][A-Za-z0-9_]*\z`)

const identifierRule = "must match /^[A-Za-z_][A-Za-z0-9_]*$/."

// Parse reads the decoded JSON of a spec and checks everything that can be told without
// the model or the database, which is for Check. Keys it does not know are dropped.
func Parse(kind Kind, value any) (*Spec, error) {
	r := &reader{}
	root := node{r: r, value: value}
	if !root.isObject() {
		root.refuse("must be an object.")
	}
	spec := &Spec{Kind: kind}

	switch kind {
	case SQL:
		spec.SQL = root.sql()
		if limit := root.at("limit"); limit.given() {
			n, ok := limit.value.(int64)
			if !ok || n < 1 {
				limit.refuse("must be a positive integer.")
			}
			spec.Limit = int(n)
		}
		spec.Reads = root.at("reads").reads()
		spec.Answers = root.at("columns").answered()
	case Model:
		query := root.at("query")
		if !query.isObject() {
			query.refuse("must be an object ({dimensions, metrics, …}).")
		}
		query.paramNames()
		question, err := sqlgen.ParseQuestion(query.value)
		r.keep(err)
		spec.Query = &question
	case Pivot:
		table := root.at("pivot")
		if !table.isObject() {
			table.refuse("must be an object ({rows, cols, values, …}).")
		}
		table.paramNames()
		table.at("from").paramNames()
		parsed, err := pivot.Parse(table.value)
		r.keep(err)
		spec.Pivot = &parsed
	default:
		r.keep(failure.New(failure.InvalidWidget,
			fmt.Sprintf(`Unknown widget kind "%s".`, kind), failure.Details("kind", string(kind))))
	}

	spec.Params = root.at("params").params()
	if kind != Pivot {
		spec.Map = root.at("map").columns()
	}
	spec.Display = root.at("display").display(kind)
	if goal := root.at("goal"); goal.given() {
		if kind != Model || spec.Display.Type != Gauge {
			r.keep(badGoal("Period goals require a model analysis displayed as a gauge."))
		}
		var err error
		spec.Goal, err = ParseGoal(goal.value)
		r.keep(err)
	}
	spec.checkDisplay(root)
	spec.checkReport(root.at("display").at("report"))
	if r.err != nil {
		return nil, r.err
	}

	return spec, nil
}

func (n node) sql() string {
	sql := n.at("sql")
	written, ok := sql.value.(string)
	if !ok || strings.TrimSpace(written) == "" {
		sql.refuse("must be a non-empty string.")
	}
	if len(written) > maxSQL {
		sql.refuse(fmt.Sprintf("is too long (max %d bytes).", maxSQL))
	}

	return written
}

// paramNames checks what ParseFilters leaves empty: a filter waiting for a parameter
// that has no name would never get a value.
func (n node) paramNames() {
	each := func(key string, visit func(node)) {
		list := n.at(key)
		items, _ := list.value.([]any)
		for i, item := range items {
			visit(node{n.r, fmt.Sprintf("%s.%d", list.path, i), item})
		}
	}
	each("filters", func(filter node) {
		param := filter.at("param")
		if name, ok := param.value.(string); param.given() && (!ok || !identifier.MatchString(name)) {
			param.refuse(identifierRule)
		}
	})
	each("steps", node.paramNames)
}

func (n node) params() []Param {
	items := n.items("must be an array of param declarations.")
	if len(items) > maxParams {
		n.fail(fmt.Sprintf("Too many params declared (max %d).", maxParams))
	}
	params := []Param{}
	seen := map[string]bool{}
	for _, item := range items {
		if !item.isObject() {
			item.refuse("must be an object.")
		}
		name, _ := item.at("name").value.(string)
		if !identifier.MatchString(name) {
			item.at("name").refuse(identifierRule)
		}
		// The rest is about a parameter that has a name to be called by.
		of := &reader{}
		item.r = of
		param := Param{
			Name:     name,
			Label:    item.at("label").text("must be a string."),
			Kind:     choice(item.at("kind"), "", "search", "select"),
			Type:     choice(item.at("type"), "", model.String, model.Number, model.Date, model.DateRange, ByTable),
			Required: item.at("required").flag(),
			Multiple: item.at("multiple").flag(),
			Column:   item.at("column").text("must be a string."),
			Op:       item.at("op").text("must be a string."),
			Time:     item.at("time").flag(),
		}
		if param.Type == "" {
			param.Type = model.String
		}
		if model.Clashes(seen, param.InSQL()) {
			n.r.keep(failure.New(failure.InvalidWidget, fmt.Sprintf(`Duplicate param "%s".`, name), failure.Details("param", name)))
		}
		if part, problem := param.InSQL().Problem(); problem != "" {
			item.at(part).refuse(problem)
		}
		for _, option := range item.at("options").items("must be a list of scalars.") {
			if !isScalar(option.value) {
				item.at("options").refuse("must be a list of scalars.")
			}
			param.Options = append(param.Options, option.value)
		}
		param.Default = item.at("default").value
		if values, isList := param.Default.([]any); param.Default != nil && !isScalar(param.Default) && !(param.Multiple && isList) {
			item.at("default").refuse("must be a scalar or null.")
		} else if len(values) > 0 && slices.ContainsFunc(values, func(v any) bool { return !isScalar(v) }) {
			item.at("default").refuse("must be a list of scalars.")
		} else if problem := sqlgen.CheckParam(param.InSQL(), param.Default); problem != "" {
			item.at("default").refuse(problem + ".")
		} else if param.Kind == "select" && !param.offers(param.Default) {
			item.at("default").refuse("must be one of its options.")
		}
		if param.Type == ByTable {
			param.Kind = "select"
			item.table(&param)
		}
		if param.Kind == "select" && param.Type == model.DateRange {
			item.at("kind").refuse("must be search for a range of dates.")
		}
		if of.err != nil {
			refused := of.err.(*failure.Error)
			n.r.keep(failure.New(refused.Code, refused.Message, failure.Details("param", name)))
		}
		params = append(params, param)
	}

	return params
}

// table is about a parameter that chooses a table: it is always one of the list.
func (n node) table(param *Param) {
	if param.Multiple || param.Column != "" || param.Op != "" || param.Time {
		n.at("type").refuse("that chooses a table has only options and a default.")
	}
	if len(param.Options) == 0 {
		n.at("options").refuse("must have the tables to choose from.")
	}
	for _, option := range param.Options {
		if name, ok := option.(string); !ok || name == "" || len(name) > maxTableName {
			n.at("options").refuse("must be names of tables.")
		}
	}
	if param.Default == nil || param.Default == "" || !param.offers(param.Default) {
		n.at("default").refuse("must be one of its options.")
	}
}

// reads are the names of what a SELECT reads besides the tables.
func (n node) reads() []Read {
	items := n.items("must be a list of {name, model} or {name, widget}.")
	if len(items) > maxReads {
		n.fail(fmt.Sprintf("Too many reads (max %d).", maxReads))
	}
	var reads []Read
	for _, item := range items {
		if !item.isObject() {
			item.refuse("must be an object.")
		}
		read := Read{Name: item.at("name").text("must be a string.")}
		if !identifier.MatchString(read.Name) {
			item.at("name").refuse(identifierRule)
		}
		var ok bool
		if read.Source, ok = sqlgen.ParseSource(item.value); !ok || read.Table != "" {
			item.refuse("must have a model or a widget.")
		}
		reads = append(reads, read)
	}

	return reads
}

// ParseReads reads the list by itself, for a SELECT that is in no widget yet.
func ParseReads(value any) ([]Read, error) {
	r := &reader{}
	reads := node{r, "reads", value}.reads()

	return reads, r.err
}

// ParseTables reads the parameters that choose a table, and gives the others as they came.
func ParseTables(items []any) (tables []Param, others []any, err error) {
	var chosen []any
	for _, item := range items {
		object, _ := item.(*ordered.Map)
		if object != nil {
			if kind, _ := object.Get("type"); kind == string(ByTable) {
				chosen = append(chosen, item)

				continue
			}
		}
		others = append(others, item)
	}
	r := &reader{}
	tables = node{r, "params", chosen}.params()

	return tables, others, r.err
}

func (n node) answered() []Answered {
	items := n.items("must be a list of {name, type}.")
	if len(items) > maxAnswered {
		n.fail(fmt.Sprintf("Too many columns (max %d).", maxAnswered))
	}
	var columns []Answered
	for _, item := range items {
		if !item.isObject() {
			item.refuse("must be an object.")
		}
		column := Answered{item.at("name").text("must be a string."), choice(item.at("type"), "", model.String, model.Number, model.Date, model.Datetime, model.Boolean)}
		if column.Name == "" {
			item.at("name").refuse("must be a column name.")
		}
		columns = append(columns, column)
	}

	return columns
}

// offers tells whether a value, or each one of a list, can be chosen. Without options any
// value can.
func (p *Param) offers(value any) bool {
	if values, ok := value.([]any); ok {
		return !slices.ContainsFunc(values, func(v any) bool { return !p.offers(v) })
	}
	if value == nil || value == "" || len(p.Options) == 0 {
		return true
	}

	return slices.ContainsFunc(p.Options, func(option any) bool { return fmt.Sprint(option) == fmt.Sprint(value) })
}

func isScalar(value any) bool {
	switch value.(type) {
	case string, bool, int64, float64:
		return true
	}

	return false
}

// Unended tells whether a gauge has no number to end at.
func (s *Spec) Unended() bool {
	style := &s.Display.Style

	return s.Display.Type == Gauge && s.Goal == nil && style.Max == nil && len(style.Goals) == 0 && (s.Map == nil || s.Map.MaxCol == "")
}

// ShowNumber makes a gauge the number that it points at.
func (s *Spec) ShowNumber() {
	s.Display.Type = KPIs
	if s.Map != nil && s.Map.ValueCol != "" {
		s.Map = &Map{Items: []KPI{{Col: s.Map.ValueCol}}}
	} else {
		s.Map = nil
	}
}

// checkDisplay is about what each type of chart needs from the question.
func (s *Spec) checkDisplay(root node) {
	display := root.at("display")
	refuse := func(at node, message, reason string, more ...any) {
		at.fail(message, append([]any{"reason", reason}, more...)...)
	}
	// The columns of a SELECT are not known before it runs, unless somebody placed them.
	metrics := -1
	var groups []sqlgen.Dimension
	if s.Kind == Model {
		groups, metrics = answered(s.Query)
	}
	s.checkMix(display.at("style").at("mix"))
	style := &s.Display.Style
	if slices.ContainsFunc(style.Goals, func(goal GoalLine) bool { return goal.Set != "" }) {
		switch goals := display.at("style").at("goals"); {
		case s.Kind != Model:
			refuse(goals, "A goal of the organization needs an analysis of a model.", "goal_needs_model")
		case s.Query.HasSteps():
			refuse(goals, "A goal of the organization is about a metric of the model, and a question in steps ends with other numbers.", "goal_in_steps")
		}
	}
	// The numbers of the last step are not the ones of the model, which has nothing behind them.
	isMade := func(q sqlgen.Question) bool { return q.HasSteps() || q.IsWritten() }
	if len(s.opened()) > 0 && slices.ContainsFunc(s.Questions(), isMade) {
		refuse(display, "A question in steps, or with columns of its own, has no levels and no points to open.", "steps_open_nothing")
	}

	switch s.Display.Type {
	case Gauge:
		if s.Goal == nil && style.Min != nil && style.Max != nil && *style.Min >= *style.Max {
			refuse(display.at("style").at("min"),
				"spec.display.style.min must be lower than spec.display.style.max for a gauge.", "gauge_range")
		}

	case Combo:
		if s.Map != nil && s.Map.Series != nil {
			metrics = len(s.Map.Series)
		}
		bars := 0
		for _, role := range style.ComboRoles {
			if role == BarRole {
				bars++
			}
		}
		roles := len(style.ComboRoles)
		if metrics > 0 && roles >= metrics && (bars == 0 || bars == roles) {
			refuse(display.at("style").at("comboRoles"),
				"A combo needs at least one metric drawn as bars and one drawn as a line.", "combo_roles")
		}
		if metrics >= 0 && metrics < 2 {
			refuse(display.at("type"), "A combo display needs at least 2 metrics (one drawn as bars, one as a line).",
				"combo_metrics", "metrics", metrics)
		}

	case Histogram:
		if s.Kind != Model || len(groups) != 1 || groups[0].Bucket != sqlgen.Range || metrics != 1 {
			refuse(display.at("type"), "A histogram display needs one number field grouped by ranges and one metric.", "histogram_ranges")
		}

	case Scatter:
		if s.Kind == Model && metrics < 2 {
			refuse(display.at("type"), "A scatter display needs at least 2 metrics (the x and y axes).",
				"scatter_metrics", "metrics", metrics)
		}
		if s.Kind == SQL && s.Map != nil {
			for _, axis := range []struct{ key, column string }{{"xCol", s.Map.XCol}, {"yCol", s.Map.YCol}} {
				if axis.column == "" {
					refuse(root.at("map").at(axis.key),
						fmt.Sprintf("spec.map.%s is required for a scatter display.", axis.key), "scatter_axes")
				}
			}
		}
	}

	if s.Kind == SQL && s.Display.Points != nil {
		display.at("points").refuse("needs a model.")
	}
	drill := s.Display.Drill
	if drill == nil {
		return
	}
	s.checkColumnDrills(display.at("drill"))
	emit := display.at("drill").at("emit")
	if s.Kind == SQL {
		if len(drill.Levels) > 0 {
			display.at("drill").at("levels").refuse("needs a model.")
		}
		if drill.Enabled && drill.Mode != "none" && len(drill.Emit) == 0 {
			emit.refuse("is required for sql widgets (no dimensions to default from).")
		}

		return
	}
	known := s.dimensions()
	for i, entry := range drill.Emit {
		if !slices.Contains(known, entry.From) {
			list := make([]any, len(known))
			for i, name := range known {
				list[i] = name
			}
			from := node{emit.r, fmt.Sprintf("%s.%d.from", emit.path, i), nil}
			from.refuse("must reference a dimension of the widget.", "known", list)
		}
	}
}

// checkColumnDrills refuses two values under one name: a row has one place for each.
func (s *Spec) checkColumnDrills(drill node) {
	if s.Display.Drill.Columns != nil && s.Display.Type != Table {
		drill.at("columns").refuse("is only for a table.")
	}
	from := map[string]string{}
	for _, emit := range s.Emit() {
		from[emit.As] = emit.From
	}
	for _, name := range slices.Sorted(maps.Keys(s.Display.Drill.Columns)) {
		column := s.Display.Drill.Columns[name]
		if column == nil {
			continue
		}
		for _, emit := range named(column.Emit) {
			if other, taken := from[emit.As]; taken && other != emit.From {
				drill.at("columns").at(name).at("emit").refuse(fmt.Sprintf(`gives "%s" a value that it does not have in another click.`, emit.As))
			}
			from[emit.As] = emit.From
		}
	}
}

// dimensions are the ones that a filter can take a value of.
func (s *Spec) dimensions() []string {
	var groups []sqlgen.Dimension
	switch {
	case s.Query != nil:
		groups, _ = answered(s.Query)
	case s.Pivot != nil && s.Pivot.From != nil:
		from := s.Pivot.Before()
		from.Steps = append(from.Steps, sqlgen.Question{Dimensions: s.Pivot.Dimensions()})
		groups, _ = answered(&from)
	case s.Pivot != nil:
		groups = s.Pivot.Dimensions()
	}
	var names []string
	for _, dimension := range groups {
		if dimension.IsValue() {
			names = append(names, dimension.Field)
		}
	}

	return names
}

// answered gives the groups that a question ends with, and how many numbers for each.
func answered(question *sqlgen.Question) (groups []sqlgen.Dimension, numbers int) {
	groups, numbers = question.Dimensions, len(question.Metrics)+len(question.Calculations)
	for _, step := range question.Steps {
		if len(step.Dimensions)+len(step.Metrics) == 0 { // it passes on what it reads
			groups = slices.Clone(groups)
			for _, column := range step.Columns {
				if column.Type == model.Number {
					numbers++
				} else {
					groups = append(groups, sqlgen.Dimension{Field: column.Name})
				}
			}

			continue
		}
		next := slices.Clone(step.Dimensions)
		for i := range next {
			// A Tuesday of the step before is still no value of the field.
			at := slices.IndexFunc(groups, func(d sqlgen.Dimension) bool { return d.Field == next[i].Field })
			if at >= 0 && !groups[at].IsValue() && next[i].IsValue() {
				next[i].Bucket = groups[at].Bucket
			}
		}
		groups, numbers = next, len(step.Metrics)+len(step.Calculations)
	}

	return groups, numbers
}

// Regrouped is the spec with other dimensions, one for each.
func (s *Spec) Regrouped(change func(sqlgen.Dimension) sqlgen.Dimension) *Spec {
	same := *s
	if s.Query != nil {
		question := *s.Query
		question.Dimensions = regroup(question.Dimensions, change)
		same.Query = &question
	}
	if s.Pivot != nil {
		table := *s.Pivot
		table.Rows, table.Columns = regroup(table.Rows, change), regroup(table.Columns, change)
		if table.From != nil {
			from := *table.From
			from.Dimensions = regroup(from.Dimensions, change)
			table.From = &from
		}
		same.Pivot = &table
	}

	return &same
}

func regroup(dimensions []sqlgen.Dimension, change func(sqlgen.Dimension) sqlgen.Dimension) []sqlgen.Dimension {
	out := make([]sqlgen.Dimension, len(dimensions))
	for i, dimension := range dimensions {
		out[i] = change(dimension)
	}

	return out
}

// Dimensions are the ones of its question to a model, which is the first step when there
// are more.
func (s *Spec) Dimensions() []sqlgen.Dimension {
	switch {
	case s.Query != nil:
		return s.Query.Dimensions
	case s.Pivot != nil && s.Pivot.From != nil:
		return s.Pivot.From.Dimensions
	case s.Pivot != nil:
		return s.Pivot.Dimensions()
	}

	return nil
}

// Emit is what a click sends: the chosen columns, or every dimension. Two values under
// one name would be ambiguous, so the first one stays.
func (s *Spec) Emit() []Emit {
	drill := s.Display.Drill
	if drill == nil || !drill.Enabled || drill.Mode == "levels" || drill.Mode == "none" {
		return nil
	}
	chosen := slices.Clone(drill.Emit)
	if len(chosen) == 0 {
		for _, name := range s.dimensions() {
			chosen = append(chosen, Emit{From: name})
		}
	}

	return named(chosen)
}

// named gives each value the name it goes under.
func named(chosen []Emit) []Emit {
	var out []Emit
	seen := map[string]bool{}
	for _, entry := range chosen {
		if entry.As == "" {
			entry.As = entry.From
		}
		if !seen[entry.As] {
			out = append(out, entry)
		}
		seen[entry.As] = true
	}

	return out
}

// ParseFor reads a spec that somebody saves, for a database. The model is nil when they
// chose none, which only a SELECT allows.
func ParseFor(kind Kind, value any, m *sqlgen.Model, engine string) (*Spec, error) {
	spec, err := ParseWith(kind, value, m)
	if err != nil {
		return nil, err
	}

	return spec, spec.Check(m, engine)
}

// ParseWith is ParseFor before the check, for a question that reads more than the model.
func ParseWith(kind Kind, value any, m *sqlgen.Model) (*Spec, error) {
	spec, err := Parse(kind, value)
	if required := map[Kind]string{Model: "Model", Pivot: "Pivot"}[kind]; required != "" && m == nil && (err != nil || !spec.AsksQuestion()) {
		return nil, failure.New(failure.InvalidWidget, required+" widgets require a dataset (datasetUlid).",
			failure.Details("field", "datasetUlid", "reason", "dataset_required"))
	}

	return spec, err
}

// Declared are the :names that the SELECT of the spec may have.
func (s *Spec) Declared() []model.Param {
	declared := make([]model.Param, len(s.Params))
	for i := range s.Params {
		declared[i] = s.Params[i].InSQL()
	}
	for _, read := range s.Reads {
		declared = append(declared, model.Param{Name: read.Name, Type: ByTable})
	}

	return declared
}

// Check writes the query of the spec for a database, without running it, so that a
// widget is refused for what would be wrong when somebody looks at it.
func (s *Spec) Check(m *sqlgen.Model, engine string) error {
	if s.Kind == SQL {
		declared := s.Declared()
		seen := map[string]bool{}
		for _, param := range declared {
			if model.Clashes(seen, param) {
				return failure.New(failure.InvalidWidget, fmt.Sprintf(`Duplicate param "%s".`, param.Name), failure.Details("param", param.Name))
			}
		}
		unmatched, err := model.CheckSQL(s.SQL, engine, declared)
		if err != nil {
			return err
		}

		return badParams(unmatched, ":placeholders used in the SQL")
	}

	if err := s.checkPoints(m, engine); err != nil {
		return err
	}
	filters, at := s.filters(), "query"
	if s.Kind == Pivot {
		at = "pivot"
	}
	var used []string
	for _, filter := range filters {
		// A parameter of the model needs no declaration here.
		if filter.Param != "" && !declares(m, filter.Param, s.Params) {
			used = append(used, filter.Param)
		}
	}
	if err := s.checkParams(filters, used, at); err != nil {
		return err
	}

	options := sqlgen.Options{Rows: sqlgen.EveryRow, Now: time.Unix(0, 0)} // nothing is run
	s = s.Regrouped(wide)
	if s.Kind == Pivot {
		m, _, err := sqlgen.Last(m, s.Pivot.Before(), engine, withValues)
		if err != nil {
			return err
		}
		table := s.Pivot.Over()
		table.Filters = withValues(m, table.Filters)
		_, err = pivot.New(m, table, engine, options)

		return err
	}
	question, err := s.Question(m)
	if err != nil {
		return err
	}
	if m, question, err = sqlgen.Last(m, question, engine, withValues); err != nil {
		return err
	}
	question.Dimensions = regroup(question.Dimensions, wide)
	question.Filters = withValues(m, question.Filters)
	questions := []sqlgen.Question{question}
	if len(question.Calculations) > 0 {
		plan, err := calculation.New(m, question, options)
		if err != nil {
			return err
		}
		questions = plan.Questions
	}
	for _, question := range questions {
		if _, err := sqlgen.Build(m, question, engine, options); err != nil {
			return err
		}
	}
	if s.Display.Type == Trend && !overTime(m, question.Dimensions) {
		return failure.New(failure.InvalidWidget,
			"A trend display needs a temporal dimension (a date/datetime field) to compare periods.",
			failure.Details("field", "display.type", "reason", "trend_temporal"))
	}

	return nil
}

// checkPoints asks for each field that a click may open.
func (s *Spec) checkPoints(m *sqlgen.Model, engine string) error {
	for _, group := range s.opened() {
		question := sqlgen.Question{Dimensions: []sqlgen.Dimension{wide(group)}}
		if _, err := sqlgen.Build(m, question, engine, sqlgen.Options{Rows: sqlgen.EveryRow, Now: time.Unix(0, 0)}); err != nil {
			return err
		}
	}

	return nil
}

// wide gives a width to the ranges that still have none.
func wide(dimension sqlgen.Dimension) sqlgen.Dimension {
	if dimension.NeedsStep() {
		dimension.Step = 1
	}

	return dimension
}

// filters are the ones of every step.
func (s *Spec) filters() []model.Filter {
	var filters []model.Filter
	for _, question := range s.Questions() {
		filters = append(filters, question.Filters...)
	}

	return filters
}

// AsksQuestion is the same of a spec that nobody read yet. It is only true when it would be.
func AsksQuestion(written any) bool {
	for _, path := range [][]string{{"query"}, {"pivot", "from"}, {"pivot"}} {
		at := written
		for _, name := range path {
			object, _ := at.(*ordered.Map)
			if object == nil {
				at = nil

				break
			}
			at, _ = object.Get(name)
		}
		if object, ok := at.(*ordered.Map); ok && object != nil {
			source, _ := object.Get("source")

			return source != nil
		}
	}

	return false
}

// AsksQuestion tells whether the spec reads a saved question in place of a model.
func (s *Spec) AsksQuestion() bool {
	questions := s.Questions()

	return len(questions) > 0 && questions[0].Source != nil
}

// Sources are what the questions read besides the model, each once.
func (s *Spec) Sources() []sqlgen.Source {
	var sources []sqlgen.Source
	for _, read := range s.Reads {
		if !slices.Contains(sources, read.Source) {
			sources = append(sources, read.Source)
		}
	}
	for _, question := range s.Questions() {
		for _, source := range question.Sources() {
			if !slices.Contains(sources, source) {
				sources = append(sources, source)
			}
		}
	}

	return sources
}

// Questions are the steps of the widget, from the one that asks the model.
func (s *Spec) Questions() []sqlgen.Question {
	var first sqlgen.Question
	switch {
	case s.Query != nil:
		first = *s.Query
	case s.Pivot != nil:
		var metrics []string
		for _, value := range s.Pivot.Values {
			metrics = append(metrics, value.Metric)
		}
		table := sqlgen.Question{
			Dimensions: s.Pivot.Dimensions(), Metrics: metrics, Filters: s.Pivot.Filters, Calculations: s.Pivot.Calculations,
			Source: s.Pivot.Source, Joins: s.Pivot.Joins, Columns: s.Pivot.Written, Measures: s.Pivot.Measures,
		}
		if s.Pivot.From == nil {
			return []sqlgen.Question{table}
		}
		first = *s.Pivot.From
		first.Steps = append(slices.Clone(first.Steps), table)
	default:
		return nil
	}

	return append([]sqlgen.Question{first}, first.Steps...)
}

// checkParams is about the ones that filters on a model wait for.
func (s *Spec) checkParams(filters []model.Filter, used []string, at string) error {
	var declared []string
	for i := range s.Params {
		param := &s.Params[i]
		declared = append(declared, param.InSQL().Names()...)
		if param.Type == ByTable {
			return failure.New(failure.InvalidWidget, fmt.Sprintf(`Param "%s" chooses a table, which is only for SQL.`, param.Name), failure.Details("param", param.Name))
		}
		if param.Column != "" {
			return failure.New(failure.InvalidWidget,
				fmt.Sprintf(`Param "%s" has a column, which is only for SQL. Filter a field of the model.`, param.Name), failure.Details("param", param.Name))
		}
		if param.Multiple && slices.ContainsFunc(filters, func(f model.Filter) bool { return f.Param == param.Name && !takesList(f.Op) }) {
			return failure.New(failure.InvalidWidget,
				fmt.Sprintf(`Param "%s" takes several values, so its filters are =, !=, in or not_in.`, param.Name), failure.Details("param", param.Name))
		}
	}

	return badParams(params.Unmatched(used, declared), fmt.Sprintf("{param} references used in spec.%s.filters", at))
}

func badParams(unmatched *ordered.Map, where string) error {
	if unmatched == nil {
		return nil
	}

	return failure.New(failure.InvalidWidget, "spec.params must declare exactly the "+where+".", unmatched)
}

func takesList(op string) bool { return op == "=" || op == "!=" || op == "in" || op == "not_in" }

func declares(m *sqlgen.Model, name string, own []Param) bool {
	if slices.ContainsFunc(own, func(p Param) bool { return p.Name == name }) {
		return false
	}

	// The two ends of a range, a list and a condition are for the SQL of the model.
	return slices.ContainsFunc(m.Definition().Params, func(p model.Param) bool {
		return p.Name == name && p.Type != model.DateRange && !p.Multiple && p.Column == ""
	})
}

// withValues gives the filters that wait for a parameter a value of the right type, in
// the form the real one will have.
func withValues(m *sqlgen.Model, filters []model.Filter) []model.Filter {
	filters = slices.Clone(filters)
	for i, filter := range filters {
		if filter.Param == "" {
			continue
		}
		kind := model.String
		if field := m.Field(filter.Field); field != nil {
			kind = field.Type
		} else if m.Metric(filter.Field) != nil {
			kind = model.Number
		}
		value := map[model.FieldType]any{
			model.String: "x", model.Number: int64(1), model.Boolean: true, model.Date: "2001-01-01", model.Datetime: "2001-01-01 00:00:00",
		}[kind]
		if filter.Op == "in" || filter.Op == "not_in" {
			value = []any{value}
		}
		filters[i].Value = value
	}

	return filters
}

func overTime(m *sqlgen.Model, dimensions []sqlgen.Dimension) bool {
	return slices.ContainsFunc(dimensions, func(dimension sqlgen.Dimension) bool {
		return isDate(m, dimension.Field)
	})
}

func isDate(m *sqlgen.Model, name string) bool {
	field := m.Field(name)

	return field != nil && (field.Type == model.Date || field.Type == model.Datetime)
}
