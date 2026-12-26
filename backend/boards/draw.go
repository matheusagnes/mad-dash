package boards

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"golang.org/x/sync/errgroup"

	"app/api"
	"app/engine/block"
	"app/engine/calculation"
	"app/engine/dashboard"
	"app/engine/failure"
	"app/engine/insight"
	"app/engine/model"
	"app/engine/pivot"
	"app/engine/result"
	"app/engine/rollup"
	"app/engine/sqlgen"
	"app/engine/widget"
	"app/models"
	"app/prepared"
	"app/rowaccess"
	"app/semantic"
	"app/services"
	"app/sources"
	"app/tenant"
)

// Card is a widget and what it reads, all of the same moment: now, or when a dashboard was
// published.
type Card struct {
	Widget  *models.Widget // where it is kept; what it asks is in Spec
	Kind    widget.Kind
	Name    string
	Spec    *widget.Spec
	Dataset *models.Dataset // nil when a SELECT does not read a model
	Model   *sqlgen.Model   // of the dataset
	Source  *models.DataSource
}

// Live is a widget as it is now.
func Live(ctx context.Context, w *models.Widget) (*Card, error) {
	card, err := read(ctx, w)
	if err != nil {
		return nil, err
	}

	return card, card.open(w.Spec)
}

// read finds what the widget reads. What was deleted stays nil.
func read(ctx context.Context, w *models.Widget) (*Card, error) {
	card := &Card{Widget: w, Kind: widget.Kind(w.Kind), Name: w.Name}
	sourceID := w.DataSourceID
	if w.DatasetID != nil {
		dataset, err := tenant.Query[models.Dataset](ctx).WhereEq("id", *w.DatasetID).First(ctx)
		if err != nil && !db.IsNotFound(err) {
			return nil, err
		}
		if err == nil {
			card.Dataset, sourceID = &dataset, dataset.DataSourceID
		}
	}
	source, err := tenant.Query[models.DataSource](ctx).WhereEq("id", sourceID).First(ctx)
	if err != nil && !db.IsNotFound(err) {
		return nil, err
	}
	if err == nil {
		card.Source = &source
	}

	return card, nil
}

// Try is a widget that nobody saved yet.
func Try(ctx context.Context, kind string, written any, dataset *models.Dataset, source *models.DataSource) (*Card, error) {
	card := &Card{Widget: &models.Widget{}, Kind: widget.Kind(kind), Dataset: dataset, Source: source}
	var err error
	if dataset != nil {
		if card.Model, err = openFor(ctx, dataset, source); err != nil {
			return nil, err
		}
	}
	card.Spec, err = widget.ParseFor(card.Kind, written, card.Model, source.Engine)

	return card, err
}

// open reads what is stored, and tells what is missing to draw it.
func (c *Card) open(spec string) error {
	switch {
	case c.Dataset == nil && c.Kind != widget.SQL:
		return failure.New(failure.InvalidWidget, "The widget's dataset no longer exists.", failure.Details("reason", "dataset_missing"))
	case c.Source == nil:
		return api.Fail(http.StatusUnprocessableEntity, api.DatasourceInvalid, "The widget's data source no longer exists.")
	}
	var err error
	if c.Dataset != nil {
		if c.Model, err = semantic.Open(c.Dataset); err != nil {
			return err
		}
	}
	c.Spec, err = specOf(string(c.Kind), spec)

	return err
}

// DatasetID is nil when it reads none that is stored.
func (c *Card) DatasetID() *int64 {
	if c.Dataset == nil || c.Dataset.ID == 0 {
		return nil
	}

	return &c.Dataset.ID
}

// Request is how somebody asks to see a card.
type Request struct {
	Board     dashboard.Board   // empty for a widget by itself
	Dashboard *models.Dashboard // nil for a widget by itself
	Access    dashboard.Access
	Sent      dashboard.Sent
	Origin    string // for the history of queries: render, preview, embed or public
	EmbedJTI  string // for it too
	Fresh     bool   // not with an answer that was kept
	Live      bool   // with the numbers of now: not from a copy of the model either
}

// Drawing is a card with its numbers.
type Drawing struct {
	Block   block.Block
	Columns any // of the answer, as the studio lists them
	Meta    Meta
	// Emit is what a click on it sends.
	Emit []widget.Emit
}

// Answer is what an alert or a report may trust of it.
func (d *Drawing) Answer() insight.Answer {
	return insight.Answer{Block: d.Block, Truncated: d.Meta.Truncated, CellsCut: slices.Contains(d.Meta.Warnings, cellsCut)}
}

type Meta struct {
	RowCount    int      `json:"rowCount"`
	Truncated   bool     `json:"truncated"`
	ExecMS      int64    `json:"execMs"`
	Cache       string   `json:"cache"`       // hit or miss
	GeneratedAt *string  `json:"generatedAt"` // when the database answered
	Warnings    []string `json:"warnings"`
	*Joins
	*Prepared
}

// Prepared is about a table that answered in place of the data source.
type Prepared struct {
	DataSource     string        `json:"dataSource"` // materialized, for the copy of the model, or rollup
	Rollup         *rollup.Named `json:"rollup,omitzero"`
	MaterializedAt *string       `json:"materializedAt"` // when its rows were read
}

// Joins are about the query of a model. FanoutSafe: no join repeats what a metric counts.
// DedupedAliases are the tables where one would, and the repeated rows were left out.
type Joins struct {
	FanoutSafe     bool     `json:"fanoutSafe"`
	DedupedAliases []string `json:"dedupedAliases"`
}

// drawer holds what the three kinds of widget have in common.
type drawer struct {
	*Card
	request  *Request
	settings *services.Settings
	keep     sources.Keep
	origin   sources.Origin
	applied  *dashboard.Applied
	values   map[string]any // of the parameters of the widget, and of the SQL of its model
	options  sqlgen.Options // but for the rows, which depend on who answers
	today    time.Time
	emit     []widget.Emit
}

// Draw asks the data source and draws the answer. A preview shows few rows and is never
// kept.
func (c *Card) Draw(ctx context.Context, request *Request) (*Drawing, error) {
	d := &drawer{Card: c, request: request, settings: &services.From(ctx).Settings, emit: c.Spec.Emit()}
	var err error
	if d.today, err = tenant.Today(ctx); err != nil {
		return nil, err
	}
	if d.applied, err = request.Board.Resolve(c.Widget.ULID, c.reach(), request.Access, request.Sent, d.today); err != nil {
		return nil, err
	}
	if d.values, err = c.Spec.Values(d.applied.Params, d.today); err != nil {
		return nil, err
	}
	if !request.Access.Studio {
		d.emit = dashboard.EmitOutside(c.Spec.Display.Drill, d.emit, request.Board.Filters)
	}
	d.origin.Name, d.origin.EmbedJTI = request.Origin, request.EmbedJTI
	if c.Widget.ID != 0 {
		d.origin.WidgetID = &c.Widget.ID
	}
	d.origin.DatasetID = c.DatasetID()
	if request.Dashboard != nil {
		d.origin.DashboardID = &request.Dashboard.ID
	}
	if request.Origin != "preview" {
		d.keep.Fresh = request.Fresh
		if d.keep.For, err = age(ctx, c.Spec.Display, request.Dashboard, c.Source); err != nil {
			return nil, err
		}
	}

	if c.Kind == widget.SQL {
		return d.sql(ctx)
	}

	if err = d.veil(ctx); err != nil {
		return nil, err
	}
	d.options.Now = date.Now(ctx)
	if d.options.Params, err = sqlgen.ResolveParams(d.Model, d.applied.Params, d.today); err != nil {
		return nil, err
	}
	if chosen := tenant.Organization(ctx).Timezone; chosen != nil {
		d.options.Timezone = *chosen
	}
	d.values = maps.Clone(d.values)
	maps.Copy(d.values, d.options.Params)
	if c.Kind == widget.Pivot {
		return d.pivot(ctx)
	}

	return d.model(ctx)
}

// veil leaves in the model of the card what the person may know of. Whoever is still writing
// a card chooses its names, and hears of the others as if they did not exist.
func (d *drawer) veil(ctx context.Context) error {
	rows, err := rowaccess.Scope(ctx, d.Source)
	if err != nil {
		return err
	}
	card := *d.Card
	if d.Widget.ID == 0 {
		card.Model = d.Model.For(rows)
	} else {
		card.Model = d.Model.Under(rows)
	}
	d.Card = &card

	return nil
}

// reach is what the filters of a dashboard can touch in the card.
func (c *Card) reach() dashboard.Widget {
	reached := dashboard.Widget{Params: map[string]any{}, Model: c.Model}
	if c.Kind == widget.SQL {
		reached.Model = nil
	} else {
		for _, param := range c.Model.Definition().Params {
			reached.Params[param.Name] = param.Default
		}
	}
	for _, param := range c.Spec.Params {
		reached.Params[param.Name] = param.Default
	}

	return reached
}

// Affected gives the values in effect of the filters of a dashboard that reach the card.
func (c *Card) Affected(ctx context.Context, request *Request) (map[string]any, error) {
	today, err := tenant.Today(ctx)
	if err != nil {
		return nil, err
	}
	applied, err := request.Board.Resolve(c.Widget.ULID, c.reach(), request.Access, request.Sent, today)
	if err != nil {
		return nil, err
	}

	return applied.Filters, nil
}

func (d *drawer) rows() int {
	if d.request.Origin == "preview" {
		return d.settings.PreviewRows
	}

	return d.settings.RenderRows
}

func (d *drawer) sql(ctx context.Context) (*Drawing, error) {
	limit := d.rows()
	if d.Spec.Limit > 0 {
		limit = min(limit, d.Spec.Limit)
	}
	answer, err := services.From(ctx).Databases.Ask(ctx, d.Source,
		sources.Question{SQL: d.Spec.SQL, Values: d.values, Limit: limit}, d.origin, d.keep)
	if err != nil {
		return nil, err
	}
	data := block.Data{Rows: answer.Rows, Columns: make([]block.Column, len(answer.Columns))}
	for i, column := range answer.Columns {
		data.Columns[i] = block.Column{Name: column.Name, Type: column.Type}
	}
	data.InferFormats(d.settings.Currency)

	type column struct {
		Name   string        `json:"name"`
		Type   result.Type   `json:"type"`
		Format *model.Format `json:"format,omitzero"`
	}
	columns := make([]column, len(data.Columns))
	for i, c := range data.Columns {
		columns[i] = column{c.Name, c.Type, c.Format}
	}

	return d.drawn(data, columns, &answered{Answer: answer}, nil)
}

func (d *drawer) model(ctx context.Context) (*Drawing, error) {
	question, err := d.Spec.Question(d.Model)
	if err != nil {
		return nil, err
	}
	question.Filters = d.filters(question.Filters)
	answer, err := d.answer(ctx, question)
	if err != nil {
		return nil, err
	}
	data := block.Data{Rows: truths(answer.Rows, answer.query.Columns), Columns: make([]block.Column, len(answer.query.Columns))}
	named := map[string]bool{}
	for i, column := range answer.query.Columns {
		name := column.Ref
		if named[name] { // the same field by month and by year
			name = column.Key
		}
		named[name] = true
		data.Columns[i] = block.Column{Name: name, Type: result.Type(column.Type), Format: column.Format}
	}

	for i, c := range question.Calculations { // whose names nobody wrote to be read
		at := len(data.Columns) - len(question.Calculations) + i
		data.Columns[at].Label, data.Columns[at].Of = answer.query.Columns[at].Label, c.Metric
	}

	totals, err := d.totals(ctx, question, data.Columns, answer)
	if err != nil {
		return nil, err
	}

	return d.drawn(data, answer.query.Columns, answer, totals)
}

// filters are the ones of the spec, with the values they wait for, and the ones of the
// dashboard.
func (d *drawer) filters(own []model.Filter) []model.Filter {
	return append(widget.Filled(own, d.values), d.applied.Conditions...)
}

// answer asks the question of a card, and makes its calculations.
func (d *drawer) answer(ctx context.Context, question sqlgen.Question) (*answered, error) {
	if len(question.Calculations) == 0 {
		return d.ask(ctx, d.rows(), question)
	}
	plan, err := calculation.New(d.Model, question, d.options)
	if err != nil {
		return nil, err
	}

	return d.calculated(ctx, plan, d.rows())
}

// calculated asks the questions of a plan and puts their answers together. The database is
// asked for more rows than are shown, because the calculations are about all of them.
func (d *drawer) calculated(ctx context.Context, plan *calculation.Plan, rows int) (*answered, error) {
	answers, err := together(ctx, len(plan.Questions), func(ctx context.Context, i int) (*answered, error) {
		answer, err := d.ask(ctx, d.settings.Pivot.Cells, plan.Questions[i])
		if err == nil && answer.Truncated && plan.Whole[i] {
			err = calculation.TooManyGroups(d.settings.Pivot.Cells)
		}

		return answer, err
	})
	if err != nil {
		return nil, err
	}

	from := make([][][]any, len(answers))
	for i, answer := range answers {
		from[i] = truths(answer.Rows, answer.query.Columns)
	}
	made, whole, query := *answers[0], *answers[0].Answer, *answers[0].query
	made.Answer, made.query, made.noPeriod = &whole, &query, plan.NoPeriod
	query.Columns = plan.Columns(query.Columns)
	calculated, cut := plan.Rows(from)
	whole.Rows, whole.Truncated = calculated, whole.Truncated || cut
	if len(calculated) > rows {
		whole.Rows, whole.Truncated = calculated[:rows], true
	}

	return &made, nil
}

// totals asks for the ones of a table that its rows do not add up to, when all of its rows
// are there: they are of the rows that somebody sees.
func (d *drawer) totals(ctx context.Context, question sqlgen.Question, columns []block.Column, answer *answered) (*block.Totals, error) {
	style := &d.Spec.Display.Style
	groups := len(question.Dimensions)
	asked := d.Spec.Display.Type == widget.Table && slices.ContainsFunc(columns[groups:], func(c block.Column) bool {
		return c.Format != nil && c.Format.NoSum && slices.Contains(style.Totals, c.Name)
	})
	chosen := func(f model.Filter) bool { return d.Model.Metric(f.Field) != nil }
	if !asked || answer.Truncated || slices.ContainsFunc(question.Filters, chosen) {
		return nil, nil
	}

	by := [][]sqlgen.Dimension{nil}
	group := slices.IndexFunc(columns[:groups], func(c block.Column) bool { return c.Name == style.GroupBy })
	if group >= 0 {
		by = append(by, question.Dimensions[group:group+1])
	}
	answers, err := together(ctx, len(by), func(ctx context.Context, i int) (*answered, error) {
		return d.grouped(ctx, question, by[i])
	})
	if err != nil {
		return nil, err
	}
	totals := &block.Totals{Dimensions: groups}
	if rows := answers[0].Rows; len(rows) > 0 {
		totals.All = rows[0]
	}
	if group >= 0 {
		totals.Groups = truths(answers[1].Rows, answers[1].query.Columns)
	}

	return totals, nil
}

// grouped answers a question for other groups.
func (d *drawer) grouped(ctx context.Context, question sqlgen.Question, by []sqlgen.Dimension) (*answered, error) {
	if len(question.Calculations) > 0 {
		plan, err := calculation.Totals(d.Model, question, by, d.options)
		if err != nil {
			return nil, err
		}

		return d.calculated(ctx, plan, d.settings.Pivot.Cells)
	}

	return d.ask(ctx, d.settings.Pivot.Cells, sqlgen.Question{Dimensions: by, Metrics: question.Metrics, Filters: question.Filters})
}

// together answers other questions of the same card, a few at a time.
func together(ctx context.Context, count int, ask func(context.Context, int) (*answered, error)) ([]*answered, error) {
	const most = 4

	answers := make([]*answered, count)
	group, ctx := errgroup.WithContext(ctx)
	group.SetLimit(most)
	for i := range count {
		group.Go(func() (err error) {
			answers[i], err = ask(ctx, i)

			return err
		})
	}

	return answers, group.Wait()
}

func (d *drawer) pivot(ctx context.Context) (*Drawing, error) {
	table := *d.Spec.Pivot
	table.Filters = d.filters(table.Filters)
	var plan *pivot.Plan
	answer, err := d.read(ctx, d.settings.Pivot.Cells, func(options sqlgen.Options) (*asked, error) {
		var err error
		if plan, err = pivot.New(d.Model, table, d.Source.Engine, options); err != nil {
			return nil, err
		}

		return &asked{plan.Query, plan.Question, plan.Weights}, nil
	})
	if err != nil {
		return nil, err
	}
	query := answer.query
	if answer.Truncated {
		return nil, block.TooManyCells(query.Limit)
	}
	answers, err := together(ctx, len(plan.Asked), func(ctx context.Context, i int) (*answered, error) {
		if plan.Asked[i].Plan != nil {
			return d.calculated(ctx, plan.Asked[i].Plan, d.settings.Pivot.Cells)
		}

		return d.ask(ctx, d.settings.Pivot.Cells, plan.Asked[i].Question)
	})
	if err != nil {
		return nil, err
	}
	totals := make([][][]any, len(answers))
	for i, answer := range answers {
		totals[i] = truths(answer.Rows, answer.query.Columns)
	}
	drawn, warnings, err := block.NewPivot(plan, truths(answer.Rows, query.Columns), totals, d.Spec.Display.Style.Title, d.emit, d.settings.Pivot)
	if err != nil {
		return nil, err
	}
	answer.noPeriod = plan.NoPeriod
	drawing := &Drawing{Block: drawn, Columns: plan.Shown, Meta: metaOf(answer, d.request.Access.Studio), Emit: d.emit}
	drawing.Meta.Warnings = append(drawing.Meta.Warnings, warnings...)

	return drawing, nil
}

// truths writes a yes or no in the same way whoever answered: some databases, and some
// tables of the others, have a number for it. The rows may be in use by another request.
func truths(rows [][]any, columns []sqlgen.Column) [][]any {
	for i, column := range columns {
		if column.Type != model.Boolean {
			continue
		}
		written := make([][]any, len(rows))
		for j, row := range rows {
			written[j] = slices.Clone(row)
			if number, ok := row[i].(int64); ok {
				written[j][i] = number != 0
			}
		}
		rows = written
	}

	return rows
}

// asked is what a card asks of its model. The question may use the extra metrics.
type asked struct {
	query    *sqlgen.Query
	question sqlgen.Question
	extra    []model.Metric
}

type answered struct {
	*sources.Answer
	query *sqlgen.Query  // for the data source, whoever answered; nil for a SELECT
	from  *prepared.Used // nil when it was the data source
	// noPeriod: something is compared with a period that no filter says.
	noPeriod bool
}

func (d *drawer) ask(ctx context.Context, rows int, question sqlgen.Question) (*answered, error) {
	return d.read(ctx, rows, func(options sqlgen.Options) (*asked, error) {
		query, err := sqlgen.Build(d.Model, question, d.Source.Engine, options)

		return &asked{query: query, question: question}, err
	})
}

// read gets the answer of a model, from a table made beforehand when one has it, or else
// from the data source.
func (d *drawer) read(ctx context.Context, rows int, write func(sqlgen.Options) (*asked, error)) (*answered, error) {
	options := d.options
	options.MaxRows = rows
	if d.Dataset != nil && !d.request.Live {
		all := options
		all.Rows = sqlgen.EveryRow
		if asked, err := write(all); err == nil { // or the source says why not
			model := &prepared.Model{Dataset: d.Dataset, Opened: d.Model, Source: d.Source}
			answer, from, err := model.Answer(ctx, asked.question, asked.extra, all, d.origin, d.keep)
			if err != nil || answer != nil {
				return &answered{Answer: answer, query: asked.query, from: from}, err
			}
		}
	}

	var asked *asked
	answer, err := services.From(ctx).Databases.Read(ctx, d.Source, d.origin, d.keep,
		func(rows *sqlgen.RowScope) (*sqlgen.Query, error) {
			options.Rows = rows
			var err error
			if asked, err = write(options); err != nil {
				return nil, err
			}

			return asked.query, nil
		})
	if err != nil {
		return nil, err
	}

	return &answered{Answer: answer, query: asked.query}, nil
}

func (d *drawer) drawn(data block.Data, columns any, answer *answered, totals *block.Totals) (*Drawing, error) {
	display := &d.Spec.Display
	built, err := block.Build(data, block.Spec{
		Type: display.Type, Style: display.Style, Map: d.Spec.Map, Goal: d.Spec.Goal, Emit: d.emit, Totals: totals,
	})
	if err != nil {
		return nil, err
	}

	return &Drawing{Block: built, Columns: columns, Meta: metaOf(answer, d.request.Access.Studio), Emit: d.emit}, nil
}

const cellsCut = "cells_truncated"

func metaOf(answer *answered, studio bool) Meta {
	query := answer.query
	meta := Meta{
		RowCount: len(answer.Rows), Truncated: answer.Truncated, ExecMS: answer.Took.Milliseconds(),
		Cache: "miss", GeneratedAt: api.Time(&answer.At), Warnings: []string{},
	}
	if answer.Cached {
		meta.Cache = "hit"
	}
	if query != nil {
		meta.Joins = &Joins{!query.Inflated, append([]string{}, query.Deduplicated...)}
		if query.Inflated {
			meta.Warnings = append(meta.Warnings, "fanout")
		}
	}
	if from := answer.from; from != nil {
		meta.Prepared = &Prepared{DataSource: "materialized", MaterializedAt: api.Time(&from.At)}
		if from.Rollup != nil {
			meta.Prepared.DataSource = "rollup"
			if studio { // whoever wrote its name did not write it for visitors
				meta.Prepared.Rollup = from.Rollup
			}
		}
	}
	if answer.noPeriod {
		meta.Warnings = append(meta.Warnings, "comparison_without_period")
	}
	if answer.Capped {
		meta.Warnings = append(meta.Warnings, cellsCut)
	}

	return meta
}
