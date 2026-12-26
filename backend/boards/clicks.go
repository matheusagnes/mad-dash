package boards

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/lang"

	"app/audit"
	"app/content"
	"app/engine/block"
	"app/engine/calculation"
	"app/engine/failure"
	"app/engine/model"
	"app/engine/ordered"
	"app/engine/period"
	"app/engine/result"
	"app/engine/sqlgen"
	"app/engine/widget"
	"app/models"
	"app/permissions"
)

const (
	// maxSteps is how far somebody goes into a card, one click after the other.
	maxSteps = 8
	// maxBars is how many groups are still easier to read as bars than as a table.
	maxBars = 30
	// maxOffered is how many fields a member finds in a card whose author chose none.
	maxOffered = 30
	// maxRecordFields is how many of them the records have then.
	maxRecordFields = 12
)

// Step is a click on a point of a card, and what it opens. The card of the next step is the
// one that this one gives. A step with nothing to open leaves only the point in the card.
type Step struct {
	// At has the value of each group of the point, by its place: "@0" for the first one. The
	// ones that it leaves out are all together. "#" is the metric that was clicked.
	At map[string]any
	// By breaks the point by another group.
	By *sqlgen.Dimension
	// Records is the metric whose rows are listed.
	Records string
	// Rest compares the point with everything that is not in it, by a group.
	Rest *sqlgen.Dimension
}

func parsePath(written any) ([]Step, error) {
	items, isList := written.([]any)
	if written != nil && !isList || len(items) > maxSteps {
		return nil, failure.New(failure.InvalidParams, fmt.Sprintf("The path is a list of %d clicks at most.", maxSteps), failure.Details("reason", "point"))
	}
	var path []Step
	for _, item := range items {
		object, _ := item.(*ordered.Map)
		if object == nil {
			return nil, noPoint()
		}
		step := Step{At: map[string]any{}}
		at, _ := object.Get("at")
		for name, value := range ordered.Entries(at) {
			switch value.(type) {
			case nil, string, bool, int64, float64:
				step.At[name] = value
			default:
				return nil, noPoint()
			}
		}
		opens := 0
		for name, to := range map[string]**sqlgen.Dimension{"by": &step.By, "rest": &step.Rest} {
			if value, sent := object.Get(name); sent {
				dimension, ok := sqlgen.ParseDimension(value)
				if !ok {
					return nil, noPoint()
				}
				dimension.Label = "" // the one of the model
				*to = &dimension
				opens++
			}
		}
		if value, sent := object.Get("records"); sent {
			step.Records, _ = value.(string)
			if step.Records == "" {
				return nil, noPoint()
			}
			opens++
		}
		if opens > 1 {
			return nil, noPoint()
		}
		path = append(path, step)
	}

	return path, nil
}

// noPoint is the same for what is not there and for what the author did not open, so that
// nobody learns the difference.
func noPoint() error {
	return failure.New(failure.InvalidParams, "This point of the card cannot be opened.", failure.Details("reason", "point"))
}

// Points is what a click on the numbers of a card opens for who reads it.
type Points struct {
	// Groups are the ones that a point has a value of, as "@0" for the first one.
	Groups []PointGroup `json:"groups"`
	// Whole: only all of the card can be opened, because it does not show each of its groups.
	Whole bool `json:"whole,omitzero"`
	// Parts: a point may leave groups out, as the total of a line does.
	Parts bool `json:"parts,omitzero"`
	// Records are the metrics with rows to show.
	Records []Number `json:"records,omitzero"`
	// Metrics are the ones that the card shows.
	Metrics []string `json:"metrics,omitzero"`
	By      []Group  `json:"by,omitzero"`
	// Level is where a click goes straight to.
	Level *Group `json:"level,omitzero"`
	// Rest: a point can be compared with what is not in it.
	Rest bool `json:"rest,omitzero"`
	// Explore: the card can be opened as a question of the person.
	Explore bool `json:"explore,omitzero"`

	by []sqlgen.Dimension // as in By, with the widths of the ranges
}

// find gives the group that somebody chose from By.
func (p *Points) find(chosen sqlgen.Dimension) (sqlgen.Dimension, bool) {
	at := slices.IndexFunc(p.by, func(dimension sqlgen.Dimension) bool { return same(dimension, chosen) })
	if at < 0 {
		return chosen, false
	}

	return p.by[at], true
}

func same(one, other sqlgen.Dimension) bool {
	return one.Field == other.Field && one.Bucket == other.Bucket
}

type PointGroup struct {
	Bucket string `json:"bucket,omitzero"`
	// Zoom is the shorter period that it opens into, of Field.
	Zoom  string `json:"zoom,omitzero"`
	Field string `json:"field,omitzero"`
	// Filter is the one of the dashboard that the value goes into.
	Filter string `json:"filter,omitzero"`
}

// Number is a metric of the card.
type Number struct {
	Metric string `json:"metric"`
	Label  string `json:"label"`
}

// Group is something to break a number by.
type Group struct {
	Field  string `json:"field"`
	Bucket string `json:"bucket,omitzero"`
	Label  string `json:"label"`
}

// opened is what the person may do with the card as it is now. It is nil for nothing. Both
// the menu and each step that somebody sends come from here.
func (d *drawer) opened(ctx context.Context) (*Points, error) {
	if d.Kind == widget.SQL || d.over {
		return nil, nil
	}
	if d.points != nil {
		return d.points, nil
	}
	columns, err := d.expected()
	if err != nil {
		return nil, err
	}
	free, err := d.free(ctx)
	if err != nil {
		return nil, err
	}
	dimensions, display := d.Spec.Dimensions(), &d.Spec.Display
	p := &Points{Groups: []PointGroup{}, Parts: !d.cut()}
	shows := func(string) bool { return true }
	metrics := d.metrics()
	if d.Kind == widget.Model {
		shown := block.Shows(columns, block.Spec{Type: display.Type, Style: display.Style, Map: d.Spec.Map})
		shows = func(name string) bool { return slices.Contains(shown, name) }
	}
	for _, name := range metrics {
		if shows(name) && !slices.Contains(p.Metrics, name) {
			p.Metrics = append(p.Metrics, name)
		}
	}
	for i, dimension := range dimensions {
		field := d.Model.Field(dimension.Field)
		// A moment comes with less than a database keeps of it, and would not be found again.
		if field == nil || !shows(columns[i].Name) || dimension.Type(field.Type) == model.Datetime && dimension.Bucket == "" {
			p.Whole = true
		}
		group := PointGroup{Bucket: dimension.Bucket}
		if d.opens(widget.OpenZoom) && display.Type != widget.Calendar {
			if group.Zoom = shorter(dimension, field); group.Zoom != "" {
				group.Field = dimension.Field
			}
		}
		if d.opens(widget.OpenFilter) && d.request.Dashboard != nil {
			group.Filter = d.request.Board.FilterOn(d.Widget.ULID, d.reach(), d.request.Access, dimension.Field, dimension.Bucket)
		}
		p.Groups = append(p.Groups, group)
	}
	if p.Whole {
		p.Groups = []PointGroup{}
		if !p.Parts {
			return nil, nil
		}
	}

	if len(p.Metrics) > 0 {
		if levels := d.levels(); len(levels) > 0 {
			p.Level = &d.labeled(levels[:1])[0]
		}
		if d.opens(widget.OpenBy) {
			p.by = d.offered(free)
			p.By = d.labeled(p.by)
		}
	}
	for _, name := range p.Metrics {
		if len(d.recordFields(name, free)) > 0 {
			p.Records = append(p.Records, Number{Metric: name, Label: d.Model.Metric(name).Label})
		}
	}
	p.Rest = free && len(p.By) > 0
	d.points = p
	if free && d.Widget.ID != 0 && d.explorable() {
		hidden, err := d.hidden(ctx)
		if err != nil {
			return nil, err
		}
		p.Explore = hidden == nil || !hidden("") &&
			!slices.ContainsFunc(d.rowFilters(), func(f model.Filter) bool { return hidden(f.Field) })
	}

	return p, nil
}

// expected are the columns that the answer to the card will have.
func (d *drawer) expected() ([]block.Column, error) {
	if d.Kind == widget.Pivot {
		return make([]block.Column, len(d.Spec.Dimensions())), nil
	}
	question, err := d.question()
	if err != nil {
		return nil, err
	}
	options, asked := d.options, question
	options.Rows = sqlgen.EveryRow // nothing is run
	columns := func(own []sqlgen.Column) []sqlgen.Column { return own }
	if len(question.Calculations) > 0 {
		plan, err := calculation.New(d.Model, question, options)
		if err != nil {
			return nil, err
		}
		asked, columns = plan.Questions[0], plan.Columns
	}
	query, err := sqlgen.Build(d.Model, asked, d.Source.Engine, options)
	if err != nil {
		return nil, err
	}
	query.Columns = columns(query.Columns)

	return modeled(query, nil, question).Columns, nil
}

// opens tells whether the author lets the person do something. Members may do everything.
func (d *drawer) opens(what widget.Opening) bool {
	points := d.Spec.Display.Points

	return d.request.Access.Studio || points != nil && slices.Contains(points.Outside, what)
}

// free tells whether the person may ask the model for anything. The others get the fields
// that the author chose for them.
func (d *drawer) free(ctx context.Context) (bool, error) {
	if !d.request.Access.Studio || d.Dataset == nil {
		return false, nil
	}
	if d.Dataset.ID == 0 {
		return true, nil // a table, which they chose by themselves
	}
	may, err := permissions.Of(ctx)
	if err != nil {
		return false, err
	}

	return content.Query[models.Dataset](ctx, may).WhereEq("id", d.Dataset.ID).Exists(ctx)
}

// cut tells whether the card leaves groups out by their numbers. The ones that are missing
// are not for a visitor, and the others do not add up to the whole.
func (d *drawer) cut() bool {
	filters := d.applied.Conditions
	if d.Spec.Query != nil {
		filters = slices.Concat(filters, d.Spec.Query.Filters)
	} else {
		filters = slices.Concat(filters, d.Spec.Pivot.Filters)
	}

	return d.Spec.Query != nil && d.Spec.Query.Limit > 0 || slices.ContainsFunc(filters, d.isAboutGroups)
}

func (d *drawer) isAboutGroups(filter model.Filter) bool { return d.Model.Metric(filter.Field) != nil }

func (d *drawer) metrics() []string {
	if d.Spec.Query != nil {
		return d.Spec.Query.Metrics
	}
	var names []string
	for _, value := range d.Spec.Pivot.Values {
		names = append(names, value.Metric)
	}

	return names
}

// shorter is the period that opens a group with dates.
func shorter(dimension sqlgen.Dimension, field *model.Field) string {
	switch dimension.Bucket {
	case "year", "quarter":
		return "month"
	case "month", "week":
		return "day"
	case "day":
		if field != nil && field.Type == model.Datetime {
			return "hour"
		}
	}

	return ""
}

func (d *drawer) labeled(chosen []sqlgen.Dimension) []Group {
	var groups []Group
	for _, dimension := range chosen {
		group := Group{Field: dimension.Field, Bucket: dimension.Bucket, Label: dimension.Label}
		if field := d.Model.Field(dimension.Field); field != nil && group.Label == "" {
			group.Label = field.Label
		}
		groups = append(groups, group)
	}

	return groups
}

// levels are the groups that the author put one under the other, without the ones that the
// person may not know of.
func (d *drawer) levels() []sqlgen.Dimension {
	drill := d.Spec.Display.Drill
	if drill == nil || !drill.Enabled {
		return nil
	}

	return slices.DeleteFunc(slices.Clone(drill.Levels), func(level sqlgen.Dimension) bool { return d.Model.Field(level.Field) == nil })
}

// offered are the groups to break a number by: the ones that the author chose, or what a
// member finds in the model.
func (d *drawer) offered(free bool) []sqlgen.Dimension {
	var chosen []sqlgen.Dimension
	if points := d.Spec.Display.Points; points != nil {
		chosen = points.By
	}
	if chosen == nil && free {
		for _, field := range d.Model.Definition().Fields {
			switch field.Type {
			case model.String, model.Boolean:
				chosen = append(chosen, sqlgen.Dimension{Field: field.Name})
			case model.Date, model.Datetime:
				chosen = append(chosen, sqlgen.Dimension{Field: field.Name, Bucket: "month"})
			}
		}
	}
	chosen = slices.DeleteFunc(slices.Clone(chosen), func(dimension sqlgen.Dimension) bool {
		return d.Model.Field(dimension.Field) == nil || slices.Contains(d.pinned, dimension.Field) ||
			slices.ContainsFunc(d.Spec.Dimensions(), func(own sqlgen.Dimension) bool { return own.Field == dimension.Field })
	})

	return chosen[:min(len(chosen), maxOffered)]
}

// recordFields are the ones to show of the rows of a metric. A field that has several values
// for each row is not one.
func (d *drawer) recordFields(name string, free bool) []string {
	if !d.opens(widget.OpenRecords) {
		return nil
	}
	behind := d.Model.Behind(name)
	if points := d.Spec.Display.Points; points != nil && points.Records != nil {
		return slices.DeleteFunc(slices.Clone(points.Records), func(name string) bool { return !slices.Contains(behind, name) })
	}
	if !free {
		return nil
	}
	// The number first, for the rows to say what they add to it.
	if of := d.Model.Metric(name).Field; slices.Contains(behind, of) {
		behind = append([]string{of}, slices.DeleteFunc(behind, func(name string) bool { return name == of })...)
	}

	return behind[:min(len(behind), maxRecordFields)]
}

// explorable tells whether the question can be written again without the card: a filter on
// the hours of a day, and the values of a SELECT, have no place in it.
func (d *drawer) explorable() bool {
	own, err := sqlgen.ResolveParams(d.Model, nil, d.today)
	hasBucket := func(f model.Filter) bool { return f.Bucket != "" }
	comesAround := func(dimension sqlgen.Dimension) bool { return !dimension.IsValue() && dimension.Bucket != sqlgen.Range }

	return err == nil && reflect.DeepEqual(own, d.options.Params) && !slices.ContainsFunc(d.rowFilters(), hasBucket) &&
		!slices.ContainsFunc(d.Spec.Dimensions(), comesAround)
}

// follow goes where the clicks of the reader lead. Each one is checked against what the card
// before it opens.
func (d *drawer) follow(ctx context.Context) error {
	if d.request.Table == nil {
		return nil
	}
	for i, step := range d.request.Table.Path {
		points, err := d.opened(ctx)
		if err != nil {
			return err
		}
		if points == nil {
			return noPoint()
		}
		point, err := d.pin(points, step.At)
		if err != nil {
			return err
		}
		if i == 0 && len(point) > 0 && !points.Parts && !d.request.Access.Studio {
			if err := d.present(ctx, step.At); err != nil {
				return err
			}
		}
		if err := d.step(ctx, points, step, point); err != nil {
			return err
		}
		d.points = nil
	}

	return nil
}

// pin writes a point as filters.
func (d *drawer) pin(points *Points, at map[string]any) ([]model.Filter, error) {
	for name, value := range at {
		if name == "#" {
			if metric, _ := value.(string); !slices.Contains(points.Metrics, metric) {
				return nil, noPoint()
			}

			continue
		}
		place, isPlace := strings.CutPrefix(name, "@")
		i, err := strconv.Atoi(place)
		if !isPlace || err != nil || i < 0 || i >= len(points.Groups) || strconv.Itoa(i) != place {
			return nil, noPoint()
		}
	}
	dimensions := d.Spec.Dimensions()
	filters := []model.Filter{}
	for i, dimension := range dimensions {
		value, sent := at[place(i)]
		if !sent {
			if !points.Parts {
				return nil, noPoint()
			}

			continue
		}
		group, err := inside(dimension, d.Model.Field(dimension.Field).Type, value)
		if err != nil {
			return nil, err
		}
		filters = append(filters, group...)
	}

	return filters, nil
}

func place(i int) string { return "@" + strconv.Itoa(i) }

// inside are the filters that leave only one group.
func inside(dimension sqlgen.Dimension, kind model.FieldType, value any) ([]model.Filter, error) {
	field := dimension.Field
	if value == nil {
		return []model.Filter{{Field: field, Op: "is_null"}}, nil
	}
	between := func(from, to any) []model.Filter {
		return []model.Filter{{Field: field, Op: ">=", Value: from}, {Field: field, Op: "<", Value: to}}
	}
	text := fmt.Sprint(value)
	switch {
	case dimension.Bucket == "hour":
		at, err := time.Parse(time.DateTime, strings.Replace(text[:min(len(text), len(time.DateTime))], "T", " ", 1))
		if err != nil {
			return nil, noPoint()
		}

		return between(at.Format(time.DateTime), at.Add(time.Hour).Format(time.DateTime)), nil

	case dimension.IsCalendar(), kind == model.Date && dimension.Bucket == "":
		day, err := time.Parse(time.DateOnly, text[:min(len(text), len(time.DateOnly))])
		if err != nil {
			return nil, noPoint()
		}
		if dimension.Bucket == "" {
			return []model.Filter{{Field: field, Op: "=", Value: day.Format(time.DateOnly)}}, nil
		}

		return between(day.Format(time.DateOnly), period.Add(day, dimension.Bucket, 1).Format(time.DateOnly)), nil

	case dimension.Bucket == sqlgen.Range:
		start, ok := block.Number(value)
		if !ok {
			return nil, noPoint()
		}

		return between(start, result.Tidy(start+dimension.Step)), nil

	case dimension.Bucket != "":
		number, ok := block.Number(value)
		if !ok {
			return nil, noPoint()
		}

		return []model.Filter{{Field: field, Op: "=", Value: int64(number), Bucket: dimension.Bucket}}, nil

	case kind == model.Boolean:
		truth, err := strconv.ParseBool(text)
		if err != nil {
			return nil, noPoint()
		}

		return []model.Filter{{Field: field, Op: "=", Value: truth}}, nil
	}

	return []model.Filter{{Field: field, Op: "=", Value: value}}, nil
}

// outside are the conditions of which each row out of a point meets one.
func outside(point []model.Filter) [][]model.Filter {
	opposite := map[string]string{"=": "!=", ">=": "<", "<": ">=", "is_null": "is_not_null"}
	var any [][]model.Filter
	for _, filter := range point {
		other := filter
		other.Op = opposite[filter.Op]
		any = append(any, []model.Filter{other})
		if filter.Op != "is_null" {
			any = append(any, []model.Filter{{Field: filter.Field, Op: "is_null"}})
		}
	}

	return any
}

// present refuses a visitor a group that the card leaves out: it would tell that it exists,
// and how much it is.
func (d *drawer) present(ctx context.Context, at map[string]any) error {
	question := sqlgen.Question{Dimensions: d.Spec.Dimensions(), Metrics: d.metrics()}
	if d.Kind == widget.Pivot {
		question.Filters = d.filters(d.Spec.Pivot.Filters)
	} else {
		var err error
		if question, err = d.question(); err != nil {
			return err
		}
	}
	answer, err := d.answer(ctx, question)
	if err != nil {
		return err
	}
	rows := truths(answer.Rows, answer.query.Columns)
	if !slices.ContainsFunc(rows, func(row []any) bool {
		for i := range question.Dimensions {
			// A pivot has only texts for its headers.
			if (row[i] == nil) != (at[place(i)] == nil) || fmt.Sprint(row[i]) != fmt.Sprint(at[place(i)]) {
				return false
			}
		}

		return true
	}) {
		return noPoint()
	}

	return nil
}

// step changes the card into what the click opens.
func (d *drawer) step(ctx context.Context, points *Points, step Step, point []model.Filter) error {
	filters, err := d.within(point)
	if err != nil {
		return err
	}
	metrics := slices.Clone(points.Metrics)
	if clicked, _ := step.At["#"].(string); clicked != "" {
		metrics = append([]string{clicked}, slices.DeleteFunc(metrics, func(name string) bool { return name == clicked })...)
	}

	switch {
	case step.Records != "":
		if !slices.ContainsFunc(points.Records, func(number Number) bool { return number.Metric == step.Records }) {
			return noPoint()
		}

		return d.list(ctx, step.Records, filters)

	case step.Rest != nil:
		by, offered := points.find(*step.Rest)
		if !points.Rest || len(point) == 0 || !offered {
			return noPoint()
		}
		if filters, err = d.within(nil); err != nil {
			return err
		}
		d.breakBy(by, metrics[:1], filters)
		d.Spec.Display.Type = widget.Bars
		d.rest, d.over = point, true

		return d.regroup(ctx)

	case step.By != nil:
		by, offered := points.find(*step.By)
		own := slices.IndexFunc(d.Spec.Dimensions(), func(dimension sqlgen.Dimension) bool { return dimension.Field == by.Field })
		switch {
		case points.Level != nil && points.Level.Field == by.Field && points.Level.Bucket == by.Bucket:
			levels := d.levels()
			d.breakBy(levels[0], metrics, filters)
			d.Spec.Display.Drill = &widget.Drill{Enabled: true, Mode: "levels", Levels: levels[1:]}
		case own >= 0 && own < len(points.Groups) && by.Bucket != "" && points.Groups[own].Zoom == by.Bucket:
			d.zoom(own, by.Bucket, filters)

			return nil
		case offered:
			d.breakBy(by, metrics, filters)
		default:
			return noPoint()
		}

		return d.regroup(ctx) // for a range without a width
	}
	if !d.request.Access.Studio {
		return noPoint()
	}
	d.keepOnly(d.Spec.Regrouped(func(dimension sqlgen.Dimension) sqlgen.Dimension { return dimension }), filters)

	return nil
}

// within are the filters of the card and the ones of a point. The conditions on the groups
// of the card say nothing of the rows of the point, and are gone.
func (d *drawer) within(point []model.Filter) ([]model.Filter, error) {
	filters := d.rowFilters()
	if d.Spec.Query != nil {
		question, err := d.Spec.Question(d.Model) // with the period of its goal
		if err != nil {
			return nil, err
		}
		filters = slices.DeleteFunc(slices.Clone(question.Filters), d.isAboutGroups)
	}
	applied := *d.applied
	applied.Periods = nil // the reader is choosing another one
	applied.Conditions = slices.DeleteFunc(slices.Clone(applied.Conditions), d.isAboutGroups)
	d.applied = &applied
	for _, filter := range point {
		d.pinned = append(d.pinned, filter.Field)
	}

	return append(filters, point...), nil
}

// breakBy asks for the same numbers by another group.
func (d *drawer) breakBy(by sqlgen.Dimension, metrics []string, filters []model.Filter) {
	question := &sqlgen.Question{Dimensions: []sqlgen.Dimension{by}, Metrics: metrics, Filters: filters}
	question.OrderBy = []sqlgen.Order{{Ref: by.Field}}
	kind := widget.Line
	if by.Bucket == "" || by.Bucket == sqlgen.Range || !by.IsValue() && by.Bucket != "hour" {
		kind = widget.Bars
		if len(metrics) == 1 {
			kind = widget.Bar
		}
	}
	if by.Bucket == "" {
		question.OrderBy = []sqlgen.Order{{Ref: metrics[0], Descending: true}}
	}
	from := &d.Spec.Display
	if from.Type == widget.Table || d.Kind == widget.Pivot {
		kind = widget.Table
	}
	drill := from.Drill
	if drill != nil && len(drill.Levels) == 0 {
		drill = nil
	}
	d.becomes(question, widget.Display{Type: kind, Drill: drill, Style: widget.Style{
		Title: from.Style.Title, Unit: from.Style.Unit, Format: from.Style.Format, Formats: from.Style.Formats,
		ReaderNotes: from.Style.ReaderNotes, ShowValues: from.Style.ShowValues, Legend: from.Style.Legend,
	}})
}

// list asks for the rows of a metric in place of its groups.
func (d *drawer) list(ctx context.Context, name string, filters []model.Filter) error {
	free, err := d.free(ctx)
	if err != nil {
		return err
	}
	question := &sqlgen.Question{Filters: filters, Records: &sqlgen.Records{Metric: name, Among: d.metrics()}}
	for _, dimension := range d.Spec.Dimensions() {
		question.Records.Among = append(question.Records.Among, dimension.Field)
	}
	metric := d.Model.Metric(name)
	style := widget.Style{Title: d.Spec.Display.Style.Title, Formats: maps.Clone(d.Spec.Display.Style.Formats)}
	for _, field := range d.recordFields(name, free) {
		question.Dimensions = append(question.Dimensions, sqlgen.Dimension{Field: field})
		if field == metric.Field && metric.Agg == model.Sum {
			style.Totals = []string{field}
		}
	}
	d.becomes(question, widget.Display{Type: widget.Table, Style: style})
	d.over, d.listed = true, true

	return nil
}

// witness writes down that somebody saw records: they are of people more often than a sum is.
func (d *drawer) witness(ctx context.Context) {
	subject := audit.Subject{Kind: audit.Widget, Ref: d.Widget.ULID, Name: d.Name}
	if d.Widget.ID == 0 { // somebody is still writing it
		subject = audit.OfDataset(d.Dataset)
	}
	details := audit.Details{"records": true}
	if d.request.Dashboard != nil {
		details["dashboard"] = d.request.Dashboard.Name
	}
	audit.Viewed(ctx, subject, d.request.Origin+" "+d.request.EmbedJTI, details)
}

// zoom shows one period by shorter ones, in the same chart.
func (d *drawer) zoom(own int, bucket string, filters []model.Filter) {
	at := -1
	d.keepOnly(d.Spec.Regrouped(func(dimension sqlgen.Dimension) sqlgen.Dimension {
		if at++; at == own {
			dimension.Bucket = bucket
		}

		return dimension
	}), filters)
	d.forgetNumbers()
}

// keepOnly is the card again, with these filters in place of its own.
func (d *drawer) keepOnly(spec *widget.Spec, filters []model.Filter) {
	if spec.Query != nil {
		spec.Query.Filters, spec.Query.Limit = filters, 0
	} else {
		spec.Pivot.Filters = filters
	}
	same := *d.Card
	same.Spec, d.Card = spec, &same
}

func (d *drawer) becomes(question *sqlgen.Question, display widget.Display) {
	display.Points, display.CacheTTL = d.Spec.Display.Points, d.Spec.Display.CacheTTL
	other := *d.Card
	other.Kind = widget.Model
	other.Spec = &widget.Spec{Kind: widget.Model, Query: question, Params: d.Spec.Params, Display: display}
	d.Card, d.emit, d.drill, d.notices, d.isOther = &other, nil, nil, nil, true
}

// fit turns bars into a table when there are too many to read.
func (d *drawer) fit(rows int) {
	kind := d.Spec.Display.Type
	if !d.isOther || rows <= maxBars || kind != widget.Bar && kind != widget.Bars {
		return
	}
	spec := *d.Spec
	spec.Display.Type = widget.Table
	same := *d.Card
	same.Spec, d.Card = &spec, &same
}

// compared draws a metric in a point next to the same metric in everything else. Numbers
// that add up are shown as a part of their side, or the larger side would always win.
func (d *drawer) compared(ctx context.Context) (*Drawing, error) {
	question, err := d.question()
	if err != nil {
		return nil, err
	}
	question.OrderBy = nil
	answers, err := together(ctx, 2, func(ctx context.Context, i int) (*answered, error) {
		side := question
		if i == 0 {
			side.Filters = slices.Concat(question.Filters, d.rest)
		} else {
			side.Any = outside(d.rest)
		}

		return d.ask(ctx, d.rows(), nil, side)
	})
	if err != nil {
		return nil, err
	}

	_, adds := d.Model.Terms(question.Metrics[0])
	rows, places := [][]any{}, map[string]int{}
	for side, answer := range answers {
		sum := 0.0
		for _, row := range answer.Rows {
			n, _ := block.Number(row[1])
			sum += n
		}
		for _, row := range truths(answer.Rows, answer.query.Columns) {
			key := fmt.Sprintf("%T %v", row[0], row[0])
			at, seen := places[key]
			if !seen {
				at = len(rows)
				places[key], rows = at, append(rows, []any{row[0], nil, nil})
			}
			n, ok := block.Number(row[1])
			switch {
			case !ok:
			case adds && sum != 0:
				rows[at][side+1] = n / sum
			case !adds:
				rows[at][side+1] = n
			}
		}
	}
	data := modeled(answers[0].query, nil, question)
	number := data.Columns[1]
	point, others := "This point", "The rest"
	if adds {
		// The names say it, or somebody would read a part as the number itself.
		point, others = "This point (% of its total)", "The rest (% of its total)"
		number.Format = &model.Format{Kind: "percent", NoSum: true}
	}
	rest := number
	number.Name, number.Label = "the point", lang.Get(ctx, point)
	rest.Name, rest.Label = "the rest", lang.Get(ctx, others)
	data.Rows, data.Columns = rows, []block.Column{data.Columns[0], number, rest}
	inOrder := question.Dimensions[0].Bucket != ""
	slices.SortStableFunc(data.Rows, func(one, other []any) int {
		if inOrder {
			return bySize(one[0], other[0])
		}

		return bySize(other[1], one[1])
	})
	d.Spec.Display.Style.Format, d.Spec.Display.Style.Unit = nil, ""
	d.fit(len(rows))

	return d.drawn(ctx, data, nil, answers[0], nil)
}

// bySize puts numbers by their size, and dates by their text. What is not there is first.
func bySize(one, other any) int {
	a, isNumber := block.Number(one)
	b, isOther := block.Number(other)
	if isNumber && isOther {
		return cmp.Compare(a, b)
	}
	if one == nil || other == nil {
		switch {
		case one != nil:
			return 1
		case other != nil:
			return -1
		}

		return 0
	}

	return strings.Compare(fmt.Sprint(one), fmt.Sprint(other))
}

// Explored is the question of a card as somebody reads it, for them to go on from there.
type Explored struct {
	Dataset string       `json:"datasetUlid"`
	Kind    widget.Kind  `json:"kind"`
	Spec    *widget.Spec `json:"spec"`
}

// Explore gives the question of the card with the filters of the dashboard and the clicks of
// the reader written in it.
func (c *Card) Explore(ctx context.Context, request *Request) (*Explored, error) {
	d, err := c.drawer(ctx, request)
	if err != nil {
		return nil, err
	}
	points, err := d.opened(ctx)
	if err != nil {
		return nil, err
	}
	if points == nil || !points.Explore {
		return nil, noPoint()
	}
	spec := d.Spec.Regrouped(func(dimension sqlgen.Dimension) sqlgen.Dimension { return dimension })
	if spec.Query != nil {
		question, err := d.question()
		if err != nil {
			return nil, err
		}
		spec.Query, spec.Goal = &question, nil
	} else {
		spec.Pivot.Filters = d.filters(spec.Pivot.Filters)
	}
	spec.Params, spec.Display.Drill, spec.Display.Points = []widget.Param{}, nil, nil
	hidden, err := d.hidden(ctx)
	if err != nil {
		return nil, err
	}
	if hidden != nil {
		if spec.Display, err = displayWithout(spec.Display, hidden); err != nil {
			return nil, err
		}
	}

	return &Explored{d.Dataset.ULID, d.Kind, spec}, nil
}

// displayWithout leaves out the colors, formats and marks of the columns that the person may
// not know of. The card draws without them too.
func displayWithout(display widget.Display, hidden func(name string) bool) (widget.Display, error) {
	written, err := json.Marshal(display)
	if err != nil {
		return display, err
	}
	var parts any
	if err := json.Unmarshal(written, &parts); err != nil {
		return display, err
	}
	parts, _ = without(parts, hidden)
	if written, err = json.Marshal(parts); err != nil {
		return display, err
	}
	kept := widget.Display{}
	err = json.Unmarshal(written, &kept)
	kept.Type = display.Type // it may be the name of a column too

	return kept, err
}

// without takes out of a JSON value what is about a hidden name, and tells whether there is
// something left of it.
func without(value any, hidden func(name string) bool) (any, bool) {
	switch value := value.(type) {
	case string:
		return value, value == "" || !hidden(value)
	case []any:
		kept := []any{}
		for _, one := range value {
			if one, ok := without(one, hidden); ok {
				kept = append(kept, one)
			}
		}

		return kept, true
	case map[string]any:
		kept := map[string]any{}
		for key, one := range value {
			if hidden(key) {
				continue
			}
			left, ok := without(one, hidden)
			if _, isName := one.(string); isName && !ok {
				return nil, false // a rule about it, and not a list with it
			}
			if ok {
				kept[key] = left
			}
		}

		return kept, true
	}

	return value, true
}
