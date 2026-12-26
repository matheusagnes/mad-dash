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
	"app/content"
	"app/engine/block"
	"app/engine/dashboard"
	"app/engine/failure"
	"app/engine/insight"
	"app/engine/model"
	"app/engine/ordered"
	"app/engine/pivot"
	"app/engine/result"
	"app/engine/rollup"
	"app/engine/sqlgen"
	"app/engine/widget"
	"app/input"
	"app/models"
	"app/permissions"
	"app/prepared"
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
func Try(kind string, written any, dataset *models.Dataset, source *models.DataSource) (*Card, error) {
	card := &Card{Widget: &models.Widget{}, Kind: widget.Kind(kind), Dataset: dataset, Source: source}
	var err error
	if dataset != nil {
		if card.Model, err = semantic.Open(dataset); err != nil {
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
	// Table is how somebody reads a table, or nil for as many rows as there may be. The
	// other cards ignore it.
	Table *Reading
}

// Read takes what somebody sent: the values of the parameters and of the filters, and how
// they read a table.
func (r *Request) Read(data input.Data) (err error) {
	if r.Sent.Params, err = values(data, "params"); err != nil {
		return err
	}
	if r.Sent.Filters, err = values(data, "filters"); err != nil {
		return err
	}
	if _, isRead := data.Get("reading"); !isRead {
		return nil
	}
	written, err := values(data, "reading")
	if err != nil {
		return err
	}
	r.Table, err = ParseReading(written)

	return err
}

// values reads an object from a field, which may also be written as JSON in one text.
func values(data input.Data, field string) (map[string]any, error) {
	sent, _ := data.Get(field)
	if text, isText := sent.(string); isText || sent == nil {
		return dashboard.ParseValues(text)
	}
	found := map[string]any{}
	for name, value := range ordered.Entries(sent) {
		found[name] = value
	}

	return found, nil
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
	Table *Read `json:"table,omitzero"`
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

// Find finds the widget where the member sees it. On a dashboard they may see, a widget
// they may not is refused and not missing: its place on the page is there for all to see.
func Find(ctx context.Context, may *permissions.Permissions, request *Request, ulid, board string, draft bool) (*Card, error) {
	if board == "" {
		w, err := content.Find[models.Widget](ctx, may, ulid)
		if err != nil {
			return nil, err
		}

		return Live(ctx, w)
	}

	shown, err := content.Find[models.Dashboard](ctx, may, board)
	if err != nil {
		return nil, err
	}
	document, err := Open(ctx, shown, draft)
	if err != nil {
		return nil, err
	}
	request.Dashboard, request.Board = shown, document.Board
	card, err := document.Card(ctx, ulid)
	if card != nil {
		if !card.Seen(may) {
			return nil, api.Fail(http.StatusForbidden, api.AuthForbidden, "You do not have access to this content.")
		}
	}

	return card, err
}

// drawer holds what the three kinds of widget have in common.
type drawer struct {
	*Card
	request  *Request
	settings *services.Settings
	keep     sources.Keep
	origin   sources.Origin
	applied  *dashboard.Applied
	values   map[string]any // of the parameters of the widget
	today    time.Time
	emit     []widget.Emit
	table    *table // when it is read as one
}

// Draw asks the data source and draws the answer. A preview shows few rows and is never
// kept.
func (c *Card) Draw(ctx context.Context, request *Request) (*Drawing, error) {
	d, err := c.drawer(ctx, request)
	if err != nil {
		return nil, err
	}
	if d.isTable() {
		if err := d.prepare(ctx); err != nil {
			return nil, err
		}
	}
	var drawing *Drawing
	switch c.Kind {
	case widget.Model:
		drawing, err = d.model(ctx)
	case widget.Pivot:
		drawing, err = d.pivot(ctx)
	default:
		drawing, err = d.sql(ctx)
	}
	if err == nil && d.table != nil {
		err = d.finish(ctx, drawing)
	}
	if err != nil {
		return nil, err
	}

	return drawing, nil
}

func (c *Card) drawer(ctx context.Context, request *Request) (*drawer, error) {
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

	return d, nil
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

func (d *drawer) askSQL(ctx context.Context) (*sources.Answer, error) {
	if d.table == nil {
		limit := d.rows()
		if d.Spec.Limit > 0 {
			limit = min(limit, d.Spec.Limit)
		}

		return services.From(ctx).Databases.Ask(ctx, d.Source,
			sources.Question{SQL: d.Spec.SQL, Values: d.values, Limit: limit}, d.origin, d.keep)
	}
	if !d.table.reading.plain() {
		if err := d.describe(ctx); err != nil {
			return nil, err
		}
	}
	listing, err := d.table.listing(d.Spec.Display.Style.GroupBy)
	if err != nil {
		return nil, err
	}
	answer, err := d.read(ctx, listing)
	if err == nil && d.table.columns == nil {
		d.table.columns = listed(answer.Columns)
	}

	return answer, err
}

func (d *drawer) sql(ctx context.Context) (*Drawing, error) {
	answer, err := d.askSQL(ctx)
	if err != nil {
		return nil, err
	}
	data := d.typed(answer.Columns, answer.Rows)

	type column struct {
		Name   string        `json:"name"`
		Type   result.Type   `json:"type"`
		Format *model.Format `json:"format,omitzero"`
	}
	columns := make([]column, len(data.Columns))
	for i, c := range data.Columns {
		columns[i] = column(c)
	}

	return d.drawn(data, columns, &answered{Answer: answer}, nil)
}

// typed is the answer to a SELECT, whose columns say nothing about how to write them.
func (d *drawer) typed(columns []sources.Column, rows [][]any) block.Data {
	data := block.Data{Rows: rows, Columns: make([]block.Column, len(columns))}
	for i, column := range columns {
		data.Columns[i] = block.Column{Name: column.Name, Type: column.Type}
	}
	data.InferFormats(d.settings.Currency)

	return data
}

// askModel asks a question of the model, and when there is a listing it reads the answer.
func (d *drawer) askModel(ctx context.Context, listing *sqlgen.Listing) (*answered, error) {
	question, err := d.Spec.Question(d.Model)
	if err != nil {
		return nil, err
	}
	if listing != nil {
		question = d.inOrder(question, listing)
	}

	return d.ask(ctx, d.rows(), listing, d.question(question))
}

// inOrder gives the order of the reader to the question itself when it means the same,
// because a copy of the model knows which orders of a question it can give.
func (d *drawer) inOrder(question sqlgen.Question, listing *sqlgen.Listing) sqlgen.Question {
	if question.Limit > 0 || len(listing.Sort) == 0 {
		return question
	}
	var order []sqlgen.Order
	for _, sort := range listing.Sort {
		ref := d.table.columns[sort.Column].Name
		if d.Model.Field(ref) == nil && d.Model.Metric(ref) == nil {
			return question // a field that is there twice
		}
		order = append(order, sqlgen.Order{Ref: ref, Descending: sort.Descending})
	}
	question.OrderBy, listing.Sort = order, nil

	return question
}

func (d *drawer) model(ctx context.Context) (*Drawing, error) {
	var listing *sqlgen.Listing
	if d.table != nil {
		var err error
		if listing, err = d.table.listing(d.Spec.Display.Style.GroupBy); err != nil {
			return nil, err
		}
	}
	answer, err := d.askModel(ctx, listing)
	if err != nil {
		return nil, err
	}

	data := modeled(answer.query, answer.Rows)
	totals, err := d.totals(ctx, data.Columns, answer)
	if err != nil {
		return nil, err
	}

	return d.drawn(data, answer.query.Columns, answer, totals)
}

// modeled is the answer to a query of the model.
func modeled(query *sqlgen.Query, rows [][]any) block.Data {
	data := block.Data{Rows: truths(rows, query.Columns), Columns: make([]block.Column, len(query.Columns))}
	named := map[string]bool{}
	for i, column := range query.Columns {
		name := column.Ref
		if named[name] { // the same field by month and by year
			name = column.Key
		}
		named[name] = true
		data.Columns[i] = block.Column{Name: name, Type: result.Type(column.Type), Format: column.Format}
	}

	return data
}

// totals asks for the ones of a table that its rows do not add up to. They are of the rows
// that somebody sees, or that they can turn the pages to: when some are out of reach, or
// cannot be told apart in the model, there are none.
func (d *drawer) totals(ctx context.Context, columns []block.Column, answer *answered) (*block.Totals, error) {
	question, err := d.Spec.Question(d.Model)
	if err != nil {
		return nil, err
	}
	style := &d.Spec.Display.Style
	groups := len(question.Dimensions)
	asked := d.Spec.Display.Type == widget.Table && slices.ContainsFunc(columns[groups:], func(c block.Column) bool {
		return c.Format != nil && c.Format.NoSum && slices.Contains(style.Totals, c.Name)
	})
	chosen := func(f model.Filter) bool { return d.Model.Metric(f.Field) != nil }
	if !asked || answer.Truncated && d.table == nil || slices.ContainsFunc(question.Filters, chosen) {
		return nil, nil
	}
	if d.table != nil {
		read, ok := d.table.filters(question)
		if !ok || question.Limit > 0 && (answer.Truncated || d.table.reading.Page > 1 || len(answer.Rows) >= question.Limit) {
			return nil, nil
		}
		question.Filters = slices.Concat(question.Filters, read)
	}

	totals := &block.Totals{Dimensions: groups}
	questions := []sqlgen.Question{{Metrics: question.Metrics, Filters: question.Filters}}
	by := slices.IndexFunc(columns[:groups], func(c block.Column) bool { return c.Name == style.GroupBy })
	if by >= 0 {
		grouped := questions[0]
		grouped.Dimensions = question.Dimensions[by : by+1]
		questions = append(questions, grouped)
	}
	answers, err := d.more(ctx, questions)
	if err != nil {
		return nil, err
	}
	if len(answers[0]) > 0 {
		totals.All = answers[0][0]
	}
	if by >= 0 {
		totals.Groups = answers[1]
	}

	return totals, nil
}

// more answers other questions with the filters of the card, a few at a time.
func (d *drawer) more(ctx context.Context, questions []sqlgen.Question) ([][][]any, error) {
	const together = 4

	answers := make([][][]any, len(questions))
	group, ctx := errgroup.WithContext(ctx)
	group.SetLimit(together)
	for i, question := range questions {
		group.Go(func() error {
			answer, err := d.ask(ctx, d.settings.Pivot.Cells, nil, d.question(question))
			if err != nil {
				return err
			}
			answers[i] = truths(answer.Rows, answer.query.Columns)

			return nil
		})
	}

	return answers, group.Wait()
}

// question writes one with the values that its filters wait for, and the filters of the
// dashboard.
func (d *drawer) question(question sqlgen.Question) func(sqlgen.Options, map[string]any) (*asked, error) {
	return func(options sqlgen.Options, values map[string]any) (*asked, error) {
		filtered := question
		filtered.Filters = append(widget.Filled(question.Filters, values), d.applied.Conditions...)
		query, err := sqlgen.Build(d.Model, filtered, d.Source.Engine, options)

		return &asked{query: query, question: filtered}, err
	}
}

func (d *drawer) pivot(ctx context.Context) (*Drawing, error) {
	var plan *pivot.Plan
	answer, err := d.ask(ctx, d.settings.Pivot.Cells, nil, func(options sqlgen.Options, values map[string]any) (*asked, error) {
		table := *d.Spec.Pivot
		table.Filters = append(widget.Filled(table.Filters, values), d.applied.Conditions...)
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
	questions := make([]sqlgen.Question, len(plan.Asked))
	for i, group := range plan.Asked {
		questions[i] = group.Question
	}
	totals, err := d.more(ctx, questions)
	if err != nil {
		return nil, err
	}
	drawn, warnings, err := block.NewPivot(plan, truths(answer.Rows, query.Columns), totals, d.Spec.Display.Style.Title, d.emit, d.settings.Pivot)
	if err != nil {
		return nil, err
	}
	drawing := &Drawing{
		Block: drawn, Columns: query.Columns[:plan.Rows+plan.Columns+len(plan.Measures)], Meta: metaOf(answer, d.request.Access.Studio), Emit: d.emit,
	}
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
}

// ask gets the answer of a model, from a table made beforehand when one has it, or else
// from the data source. The writer gets the values of the parameters of the widget and of
// the ones in the SQL of the model, which its filters can use.
func (d *drawer) ask(ctx context.Context, rows int, listing *sqlgen.Listing, write func(sqlgen.Options, map[string]any) (*asked, error)) (*answered, error) {
	options, values, err := d.options(ctx, rows, listing)
	if err != nil {
		return nil, err
	}

	// A copy compares texts in its own way, so it only gives pages in the order of the question.
	pages := listing == nil || len(listing.Sort) == 0 && len(listing.Where) == 0 && listing.Totals == nil
	if d.Dataset != nil && !d.request.Live && pages {
		all := options
		all.Rows = sqlgen.EveryRow
		if asked, err := write(all, values); err == nil { // or the source says why not
			model := &prepared.Model{Dataset: d.Dataset, Opened: d.Model, Source: d.Source}
			answer, from, err := model.Answer(ctx, asked.question, asked.extra, all, d.origin, d.keep)
			if err != nil || answer != nil {
				return &answered{answer, asked.query, from}, err
			}
		}
	}

	var asked *asked
	answer, err := services.From(ctx).Databases.Read(ctx, d.Source, d.origin, d.keep,
		func(rows *sqlgen.RowScope) (*sqlgen.Query, error) {
			options.Rows = rows
			if asked, err = write(options, values); err != nil {
				return nil, err
			}

			return asked.query, nil
		})
	if err != nil {
		return nil, err
	}

	return &answered{Answer: answer, query: asked.query}, nil
}

func (d *drawer) options(ctx context.Context, rows int, listing *sqlgen.Listing) (options sqlgen.Options, values map[string]any, err error) {
	options = sqlgen.Options{Now: date.Now(ctx), MaxRows: rows, Listing: listing}
	if options.Params, err = sqlgen.ResolveParams(d.Model, d.applied.Params, d.today); err != nil {
		return options, nil, err
	}
	if chosen := tenant.Organization(ctx).Timezone; chosen != nil {
		options.Timezone = *chosen
	}
	values = maps.Clone(d.values)
	maps.Copy(values, options.Params)

	return options, values, nil
}

func (d *drawer) build(data block.Data, totals *block.Totals) (block.Block, error) {
	display := &d.Spec.Display

	return block.Build(data, block.Spec{
		Type: display.Type, Style: display.Style, Map: d.Spec.Map, Goal: d.Spec.Goal, Emit: d.emit, Totals: totals,
	})
}

func (d *drawer) drawn(data block.Data, columns any, answer *answered, totals *block.Totals) (*Drawing, error) {
	built, err := d.build(data, totals)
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
	if answer.Capped {
		meta.Warnings = append(meta.Warnings, cellsCut)
	}

	return meta
}
