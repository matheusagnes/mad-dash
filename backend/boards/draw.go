package boards

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"time"

	"go.laravel.com/db"
	"golang.org/x/sync/errgroup"

	"app/api"
	"app/content"
	"app/customers"
	"app/engine/block"
	"app/engine/calculation"
	"app/engine/dashboard"
	"app/engine/failure"
	"app/engine/insight"
	"app/engine/model"
	"app/engine/ordered"
	"app/engine/period"
	"app/engine/pivot"
	"app/engine/places"
	"app/engine/result"
	"app/engine/rollup"
	"app/engine/sqlgen"
	"app/engine/widget"
	"app/input"
	"app/models"
	"app/owncode"
	"app/permissions"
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
	Model   *sqlgen.Model   // of the dataset, or the answer that it reads in its place
	Source  *models.DataSource
	stored  *sqlgen.Model // of the dataset, whatever the question reads
	feeds   *feeds        // nil when it only reads its model

	document *Document // nil for a widget by itself
}

// Live is a widget as it is now.
func Live(ctx context.Context, w *models.Widget) (*Card, error) {
	card, err := read(ctx, w)
	if err != nil {
		return nil, err
	}

	return card, card.open(w.Spec, kept(ctx, card.Source))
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
	return compose(ctx, &models.Widget{}, kind, written, dataset, source, nil)
}

// compose is a card with a spec that somebody sent, after checking that it can be asked to the
// database.
func compose(ctx context.Context, w *models.Widget, kind string, written any, dataset *models.Dataset, source *models.DataSource, unsaved Unsaved) (*Card, error) {
	card := &Card{Widget: w, Kind: widget.Kind(kind), Name: w.Name, Dataset: dataset, Source: source}
	var err error
	if dataset != nil {
		if card.stored, err = openFor(ctx, dataset, source); err != nil {
			return nil, err
		}
		card.Model = card.stored
	}
	if card.Spec, err = widget.ParseWith(card.Kind, written, card.Model); err != nil {
		return nil, err
	}
	if card.Spec.AsksQuestion() {
		card.Dataset, card.stored, card.Model = nil, nil, nil
	}
	if len(card.Spec.Sources()) > 0 {
		may, err := permissions.Of(ctx)
		if err != nil {
			return nil, err
		}
		if err := card.feed(ctx, may, unsaved); err != nil {
			return nil, err
		}
	}

	return card, card.Spec.Check(card.Model, source.Engine)
}

// open reads what is stored, and tells what is missing to draw it.
func (c *Card) open(spec string, find finder) error {
	var unreadable error
	c.Spec, unreadable = specOf(string(c.Kind), spec)
	switch {
	case c.lacksModel():
		return failure.New(failure.InvalidWidget, "The widget's dataset no longer exists.", failure.Details("reason", "dataset_missing"))
	case c.Source == nil:
		return api.Fail(http.StatusUnprocessableEntity, api.DatasourceInvalid, "The widget's data source no longer exists.")
	}
	var err error
	if c.Dataset != nil {
		if c.stored, err = semantic.Open(c.Dataset); err != nil {
			return err
		}
		c.Model = c.stored
	}
	if unreadable != nil {
		return unreadable
	}
	if err := c.fed(find); err != nil || c.feeds == nil {
		return err
	}
	// Only its fields matter until somebody asks, and no day changes them.
	c.Model, err = c.view(period.Day{Time: time.Unix(0, 0)}, func(m *sqlgen.Model) *sqlgen.Model { return m })

	return err
}

// lacksModel tells whether the model that the card asks was deleted.
func (c *Card) lacksModel() bool {
	return c.Dataset == nil && c.Kind != widget.SQL && (c.Spec == nil || !c.Spec.AsksQuestion())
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
	// Points asks what a click on the numbers opens.
	Points bool
	// borrowed is for a card whose number another one shows as its goal.
	borrowed bool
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
	r.Points = data.String("points") == "1"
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
	// Emit is what a click on it sends, and Drill where the click goes, for who reads it.
	Emit  []widget.Emit
	Drill *widget.Drill
}

// Answer is what an alert or a report may trust of it. A page of a table is not all of it.
func (d *Drawing) Answer() insight.Answer {
	cut := d.Meta.Truncated || d.Meta.Table != nil && (d.Meta.Table.More || d.Meta.Table.Page > 1)

	return insight.Answer{Block: d.Block, Rows: d.Meta.RowCount, Truncated: cut, CellsCut: slices.Contains(d.Meta.Warnings, cellsCut)}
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
	Table  *Read    `json:"table,omitzero"`
	Points *Points  `json:"points,omitzero"`
	Ask    *Askable `json:"ask,omitzero"`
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
	if board == "" { // nobody of a customer finds one, without the filters that a dashboard holds it to
		w, err := content.Find[models.Widget](ctx, may, ulid)
		if err != nil {
			return nil, err
		}

		card, err := Live(ctx, w)
		if err == nil && !card.Sees(may) {
			return nil, ErrFeed
		}

		return card, err
	}

	shown, err := content.Find[models.Dashboard](ctx, may, board)
	if err != nil {
		return nil, err
	}
	document, err := opened(ctx, shown, draft)
	if err != nil {
		return nil, err
	}
	if !document.IsDraft() && !document.Has(ulid) {
		return nil, errNotPlaced
	}
	request.Dashboard, request.Board, request.Access = shown, document.Board, AccessOf(may, document)
	card, err := document.Card(ctx, ulid)
	if card != nil {
		if !card.Seen(may) {
			return nil, NotSeen()
		}
	}

	return card, err
}

// AccessOf is what a member may change of a dashboard. The people of a customer have what a
// visitor of its link has: the filters that it shows.
func AccessOf(may *permissions.Permissions, document *Document) dashboard.Access {
	if !may.External() {
		return dashboard.Access{Studio: true}
	}
	access := dashboard.Access{}
	for i := range document.Filters {
		access.Allowed = append(access.Allowed, document.Filters[i].Key)
	}

	return access
}

// drawer holds what the three kinds of widget have in common.
type drawer struct {
	*Card
	unveiled *sqlgen.Model // with what is hidden from the person too
	request  *Request
	settings *services.Settings
	keep     sources.Keep
	origin   sources.Origin
	applied  *dashboard.Applied
	values   map[string]any // of the parameters of the widget, and of the SQL of its model
	options  sqlgen.Options // but for the rows, which depend on who answers
	today    period.Day
	emit     []widget.Emit
	drill    *widget.Drill
	table    *table // when it is read as one
	own      bool   // the model has something that is only in the question, so no copy of it answers
	notices  []block.Notice
	everyRow bool // whether the reader may see all the rows
	scope    *sqlgen.RowScope
	goals    map[string]*goal

	// These are about the clicks of the reader: what the next one opens, or nil while nobody
	// asked, the fields that have only one value by now, and the point to compare.
	points *Points
	pinned []string
	rest   []model.Filter
	// isOther: it is not the chart of the author any more. over: no click goes on from here.
	isOther, over bool
	listed        bool // the rows behind a number, one by one
	isGuess       bool // the map inside of the place that was clicked may not be about the answer

	// trusted: the credential of a visitor opens the model of this card, for all of the locks
	// choose its rows. Of locks, by which fields.
	trusted bool
	locks   []string
}

// Draw asks the data source and draws the answer. A preview shows few rows and is never
// kept.
func (c *Card) Draw(ctx context.Context, request *Request) (*Drawing, error) {
	ctx, err := c.reading(ctx, request.Dashboard)
	if err != nil {
		return nil, err
	}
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
	switch d.Kind {
	case widget.Model:
		drawing, err = d.model(ctx)
	case widget.Pivot:
		drawing, err = d.pivot(ctx)
	default:
		drawing, err = d.sql(ctx)
	}
	if err == nil {
		err = d.mix(ctx, drawing)
	}
	if err == nil && d.table != nil {
		err = d.finish(ctx, drawing)
	}
	if err != nil {
		return nil, err
	}
	drawing.Emit, drawing.Drill = d.emit, d.drill
	if d.listed {
		d.witness(ctx)
	}
	if request.Points {
		drawing.Meta.Ask = d.askable()
		drawing.Meta.Points, err = d.opened(ctx)
	}

	return drawing, err
}

// Reads is the data source that answers to whoever reads the card on a dashboard, or by itself
// with nil.
func (c *Card) Reads(ctx context.Context, board *models.Dashboard) (*models.DataSource, error) {
	ctx, err := c.reading(ctx, board)
	if err != nil {
		return nil, err
	}

	return sources.Answering(ctx, c.Source)
}

// reading is the context to ask the data source in, which may be another one for each customer.
func (c *Card) reading(ctx context.Context, board *models.Dashboard) (context.Context, error) {
	places := []*int64{c.Widget.CollectionID}
	if board != nil {
		places = []*int64{board.CollectionID, c.Widget.CollectionID}
	}
	if c.Dataset != nil {
		places = append(places, c.Dataset.CollectionID)
	}

	return customers.ReadAs(ctx, c.Source, places...)
}

func (c *Card) drawer(ctx context.Context, request *Request) (*drawer, error) {
	d := &drawer{Card: c, request: request, settings: &services.From(ctx).Settings, emit: c.Spec.Emit(), drill: c.Spec.Display.Drill}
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
		if d.drill = dashboard.Outside(d.drill, d.emit, request.Board.Filters); d.drill != nil {
			d.emit = d.drill.Emit
		}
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
		if d.keep, err = keepFor(ctx, c.Spec.Display, request.Dashboard, c.Source); err != nil {
			return nil, err
		}
		d.keep.Fresh = request.Fresh
	}

	clock := sources.Clock(ctx)
	d.options.Now, d.options.Timezone, d.options.Week = clock.Now, clock.Timezone, clock.Week
	if c.Kind == widget.SQL {
		if request.Table != nil && (request.Table.Path != nil || request.Table.Ask != nil) {
			return nil, noPoint()
		}

		if err := c.cite(d.values, d.today); err != nil {
			return nil, err
		}
		if err := d.period(ctx); err != nil {
			return nil, err
		}

		return d, d.borrow(ctx)
	}
	if err = d.veil(ctx); err != nil {
		return nil, err
	}
	if d.options.Params, err = sqlgen.ResolveParams(d.Model, d.applied.Params, d.today); err != nil {
		return nil, err
	}
	d.values = maps.Clone(d.values)
	maps.Copy(d.values, d.options.Params)
	if err := d.advance(ctx); err != nil {
		return nil, err
	}

	if err := d.period(ctx); err != nil {
		return nil, err
	}
	if err := d.arrange(); err != nil {
		return nil, err
	}

	d.trust()
	if err := d.follow(ctx); err != nil {
		return nil, err
	}

	return d, d.borrow(ctx)
}

// veil leaves in the model of the card what the person may know of. Whoever is still writing
// a card chooses its names, and hears of the others as if they did not exist.
func (d *drawer) veil(ctx context.Context) error {
	rows, err := rowaccess.Scope(ctx, d.Source)
	if err != nil {
		return err
	}
	known := (*sqlgen.Model).Under
	d.everyRow, d.scope = rows == sqlgen.EveryRow, rows
	d.unveiled = d.Model
	if d.Widget.ID == 0 {
		known = (*sqlgen.Model).For
	}
	card := *d.Card
	card.Model, err = d.view(d.today, func(m *sqlgen.Model) *sqlgen.Model { return known(m, rows) })
	d.Card = &card

	return err
}

// hidden is the one of the card, whose model has already lost what it is about.
func (d *drawer) hidden(ctx context.Context) (func(name string) bool, error) {
	card := *d.Card
	card.Model = d.unveiled

	return card.hidden(ctx)
}

// reach is what the filters of a dashboard can touch in the card.
func (c *Card) reach() dashboard.Widget {
	reached := dashboard.Widget{Params: map[string]any{}, Model: c.Model}
	if c.Kind == widget.SQL {
		reached.Model = nil
	} else {
		for _, param := range c.Model.Definition().Params {
			reached.Params[param.Name] = param.Default
			if param.Multiple {
				reached.Lists = append(reached.Lists, param.Name)
			}
		}
	}
	for _, param := range c.Spec.Params {
		reached.Params[param.Name] = param.Default
		if param.Multiple {
			reached.Lists = append(reached.Lists, param.Name)
		}
	}
	for _, dimension := range c.Spec.Dimensions() {
		// A calendar has a place for each day, and no other period fits in it.
		if dimension.IsCalendar() && c.Spec.Display.Type != widget.Calendar {
			reached.Periods = append(reached.Periods, dimension.Field)
		}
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
			sources.Question{SQL: d.Spec.SQL, Values: d.values, Options: d.options, Limit: limit}, d.origin, d.keep)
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
	answer, err := d.page(ctx, listing)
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
		columns[i] = column{c.Name, c.Type, c.Format}
	}

	return d.drawn(ctx, data, columns, &answered{Answer: answer}, nil)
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
func (d *drawer) askModel(ctx context.Context, question sqlgen.Question, listing *sqlgen.Listing) (*answered, error) {
	if listing != nil && len(question.Calculations) > 0 {
		return d.calculatedPage(ctx, d.rows(), question, listing)
	}
	if listing != nil {
		return d.ask(ctx, d.rows(), listing, d.inOrder(question, listing))
	}

	return d.answer(ctx, question)
}

// question is the one of the spec, with the values that its filters wait for, and the
// filters of the dashboard.
func (d *drawer) question() (sqlgen.Question, error) {
	question, err := d.Spec.Question(d.Model)
	question.Filters = d.filters(question.Filters)

	return question, err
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
		calculated := sort.Column >= len(question.Dimensions)+len(question.Metrics)
		if !calculated && d.Model.Field(ref) == nil && d.Model.Metric(ref) == nil {
			return question // a field that is there twice
		}
		order = append(order, sqlgen.Order{Ref: ref, Descending: sort.Descending})
	}
	question.OrderBy, listing.Sort = order, nil

	return question
}

// calculatedPage reads a table with calculations. They are about all of its rows, and no
// database has them, so all the rows are made before they are sorted, filtered and cut.
func (d *drawer) calculatedPage(ctx context.Context, most int, question sqlgen.Question, listing *sqlgen.Listing) (*answered, error) {
	if d.table.made == nil {
		plan, err := calculation.New(d.Model, d.inOrder(question, listing), d.options)
		if err != nil {
			return nil, err
		}
		if d.table.made, err = d.calculated(ctx, plan, d.settings.Pivot.Cells, &sqlgen.Listing{}); err != nil {
			return nil, err
		}
	}
	options := d.options
	options.MaxRows, options.Listing = most, listing
	rows, more, err := options.List(d.table.made.Rows, d.table.columns)
	if err != nil {
		return nil, err
	}
	page, answer := *d.table.made, *d.table.made.Answer
	answer.Rows, answer.Truncated, page.Answer = rows, more, &answer

	return &page, nil
}

func (d *drawer) model(ctx context.Context) (*Drawing, error) {
	if d.rest != nil {
		return d.compared(ctx)
	}
	var listing *sqlgen.Listing
	if d.table != nil {
		var err error
		if listing, err = d.table.listing(d.Spec.Display.Style.GroupBy); err != nil {
			return nil, err
		}
	}
	question, err := d.question()
	if err != nil {
		return nil, err
	}
	answer, err := d.askModel(ctx, question, listing)
	if err != nil {
		return nil, err
	}

	data := modeled(answer.query, answer.Rows, question)
	if d.isGuess && !block.IsMapped(data, d.Spec.Display.Style.Region) {
		d.Spec.Display.Type = widget.Bar
	}
	d.fit(len(answer.Rows))
	if err := d.fromZero(ctx, question, &data); err != nil {
		return nil, err
	}
	totals, err := d.totals(ctx, question, data.Columns, answer)
	if err != nil {
		return nil, err
	}

	if err := d.lines(ctx, question, &data); err != nil {
		return nil, err
	}

	return d.drawn(ctx, data, answer.query.Columns, answer, totals)
}

// modeled is the answer to a query of the model: the groups of the question, its metrics and
// its calculations.
func modeled(query *sqlgen.Query, rows [][]any, question sqlgen.Question) block.Data {
	data := block.Data{Rows: truths(rows, query.Columns), Columns: make([]block.Column, len(query.Columns))}
	named := map[string]bool{}
	for i, column := range query.Columns {
		name := column.Ref
		if named[name] { // the same field by month and by year
			name = column.Key
		}
		named[name] = true
		data.Columns[i] = block.Column{
			Name: name, Label: column.Label, Type: result.Type(column.Type), Format: column.Format,
			Group: i < len(question.Dimensions), Bucket: column.Bucket,
		}
	}

	calculations := question.Calculations
	for i, c := range calculations {
		data.Columns[len(data.Columns)-len(calculations)+i].Of = c.Metric
	}

	return data
}

// filters are the ones of the spec, with the values they wait for, and the ones of the
// dashboard.
func (d *drawer) filters(own []model.Filter) []model.Filter {
	return append(widget.Filled(own, d.values), d.applied.Conditions...)
}

// answer asks the question of a card, and makes its calculations.
func (d *drawer) answer(ctx context.Context, question sqlgen.Question) (*answered, error) {
	if len(question.Calculations) == 0 {
		return d.ask(ctx, d.rows(), nil, question)
	}
	plan, err := calculation.New(d.Model, question, d.options)
	if err != nil {
		return nil, err
	}

	return d.calculated(ctx, plan, d.rows(), nil)
}

// calculated asks the questions of a plan and puts their answers together. The database is
// asked for more rows than are shown, because the calculations are about all of them. With a
// listing, which is for the first question, a part of the rows is refused.
func (d *drawer) calculated(ctx context.Context, plan *calculation.Plan, rows int, listing *sqlgen.Listing) (*answered, error) {
	answers, err := together(ctx, len(plan.Questions), func(ctx context.Context, i int) (*answered, error) {
		var first *sqlgen.Listing
		if i == 0 {
			first = listing
		}
		answer, err := d.ask(ctx, d.settings.Pivot.Cells, first, plan.Questions[i])
		if err == nil && answer.Truncated && (plan.Whole[i] || first != nil) {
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

// totals asks for the ones of a table that its rows do not add up to. They are of the rows
// that somebody sees, or that they can turn the pages to: when some are out of reach, or
// cannot be told apart in the model, there are none.
func (d *drawer) totals(ctx context.Context, question sqlgen.Question, columns []block.Column, answer *answered) (*block.Totals, error) {
	style := &d.Spec.Display.Style
	groups := len(question.Dimensions)
	asked := d.Spec.Display.Type == widget.Table && slices.ContainsFunc(columns[groups:], func(c block.Column) bool {
		return c.Format != nil && c.Format.NoSum && slices.Contains(style.Totals, c.Name)
	})
	if !asked || answer.Truncated && d.table == nil {
		return nil, nil
	}
	if d.table != nil && question.Limit > 0 && (answer.Truncated || d.table.reading.Page > 1 || len(answer.Rows) >= question.Limit) {
		return nil, nil
	}
	question, ok := d.whole(question)
	if !ok {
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

// whole is the question with the conditions of the reader, to ask it for other groups. It is
// not ok when some rows are hidden in a way that other groups would not hide.
func (d *drawer) whole(question sqlgen.Question) (sqlgen.Question, bool) {
	if question.Every || slices.ContainsFunc(question.Filters, func(f model.Filter) bool { return d.Model.Metric(f.Field) != nil }) {
		return question, false
	}
	if d.table == nil {
		return question, true
	}
	read, ok := d.table.filters(question)
	// A share or a place is of all the rows, also of the ones that a condition hides.
	if !ok || len(question.Calculations) > 0 && len(d.table.reading.Where) > 0 {
		return question, false
	}
	question.Filters = slices.Concat(question.Filters, read)

	return question, true
}

// grouped answers a question for other groups.
func (d *drawer) grouped(ctx context.Context, question sqlgen.Question, by []sqlgen.Dimension) (*answered, error) {
	if len(question.Calculations) > 0 {
		plan, err := calculation.Totals(d.Model, question, by, d.options)
		if err != nil {
			return nil, err
		}

		return d.calculated(ctx, plan, d.settings.Pivot.Cells, nil)
	}

	return d.ask(ctx, d.settings.Pivot.Cells, nil, sqlgen.Question{Dimensions: by, Metrics: question.Metrics, Filters: question.Filters})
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
	answer, err := d.read(ctx, d.settings.Pivot.Cells, nil, func(options sqlgen.Options) (*asked, error) {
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
			return d.calculated(ctx, plan.Asked[i].Plan, d.settings.Pivot.Cells, nil)
		}

		return d.ask(ctx, d.settings.Pivot.Cells, nil, plan.Asked[i].Question)
	})
	if err != nil {
		return nil, err
	}
	totals := make([][][]any, len(answers))
	for i, answer := range answers {
		totals[i] = truths(answer.Rows, answer.query.Columns)
	}
	drawn, warnings, err := block.NewPivot(plan, truths(answer.Rows, query.Columns), totals, &d.Spec.Display.Style, d.emit, d.settings.Pivot)
	if err != nil {
		return nil, err
	}
	if pivot, isPivot := drawn.(*block.Pivot); isPivot {
		pivot.Notices = d.notices
	}
	answer.noPeriod = plan.NoPeriod
	drawing := &Drawing{Block: drawn, Columns: plan.Shown, Meta: metaOf(answer, d.request.Access.Studio)}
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

func (d *drawer) ask(ctx context.Context, rows int, listing *sqlgen.Listing, question sqlgen.Question) (*answered, error) {
	return d.read(ctx, rows, listing, func(options sqlgen.Options) (*asked, error) {
		query, err := sqlgen.Build(d.Model, question, d.Source.Engine, options)

		return &asked{query: query, question: question}, err
	})
}

// read gets the answer of a model, from a table made beforehand when one has it, or else
// from the data source.
func (d *drawer) read(ctx context.Context, rows int, listing *sqlgen.Listing, write func(sqlgen.Options) (*asked, error)) (*answered, error) {
	options := d.options
	options.MaxRows, options.Listing = rows, listing
	// A copy compares texts in its own way, so it only gives pages in the order of the question.
	pages := listing == nil || len(listing.Sort) == 0 && len(listing.Where) == 0 && listing.Totals == nil
	if d.Dataset != nil && !d.request.Live && !d.own && pages {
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

func (d *drawer) build(ctx context.Context, data block.Data, totals *block.Totals) (block.Block, error) {
	display := &d.Spec.Display
	spec := block.Spec{
		Type: display.Type, Style: display.Style, Map: d.Spec.Map, Goal: d.Spec.Goal, Today: d.today.Time, Emit: d.emit, Totals: totals, Notices: d.notices,
	}
	if d.drill != nil && d.drill.Columns != nil {
		// A column that the table does not show is nobody's to click, or to know of.
		drill, shown := *d.drill, block.Shows(data.Columns, spec)
		drill.Columns = maps.Clone(drill.Columns)
		maps.DeleteFunc(drill.Columns, func(name string, _ *widget.Drill) bool { return !slices.Contains(shown, name) })
		d.drill = &drill
		// The names of the columns are never two values: the spec was refused if they were.
		for _, name := range slices.Sorted(maps.Keys(drill.Columns)) {
			for _, emit := range drill.Columns[name].Emit {
				if !slices.Contains(spec.Emit, emit) {
					spec.Emit = append(slices.Clone(spec.Emit), emit)
				}
			}
		}
	}
	if d.request.Points {
		points, err := d.opened(ctx)
		if err != nil {
			return nil, err
		}
		if points != nil && !points.Whole {
			spec.Points = []widget.Emit{}
			for i := range points.Groups {
				spec.Points = append(spec.Points, widget.Emit{From: data.Columns[i].Name, As: place(i)})
			}
		}
	}

	if display.Type == widget.PointsMap || display.Type == widget.Brazil {
		var err error
		if spec.Region, err = regionOf(ctx, display.Style.Region); err != nil {
			return nil, err
		}
		if display.Type == widget.PointsMap {
			if spec.Postal, err = d.settings.Postal(); err != nil {
				return nil, err
			}
		}
	}

	built, err := block.Build(data, spec)
	if table, ok := built.(*block.Table); ok && display.Style.HTML != "" {
		runs, err := owncode.Runs(ctx, display.Style.HTML)
		if err != nil {
			return nil, err
		}
		if runs {
			table.HTML = display.Style.HTML
		}
	}

	return built, err
}

// regionOf is a map of the organization, or nil for one of the program and for one that is gone.
func regionOf(ctx context.Context, ulid string) (*places.Region, error) {
	if ulid == "" || places.Of(ulid) != nil {
		return nil, nil
	}
	stored, err := tenant.Query[models.RegionMap](ctx).WhereEq("ulid", ulid).First(ctx)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	return places.Read([]byte(stored.Drawing))
}

func (d *drawer) drawn(ctx context.Context, data block.Data, columns any, answer *answered, totals *block.Totals) (*Drawing, error) {
	if d.table != nil && (answer.Truncated || d.table.reading.Page > 1) {
		if err := d.ranged(ctx); err != nil {
			return nil, err
		}
	}
	if !answer.Truncated && (d.table == nil || d.table.reading.Page <= 1) {
		data.FirstDay()
	}
	built, err := d.build(ctx, data, totals)
	if err != nil {
		return nil, err
	}

	return &Drawing{Block: built, Columns: columns, Meta: metaOf(answer, d.request.Access.Studio)}, nil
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
