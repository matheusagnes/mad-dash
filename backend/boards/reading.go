package boards

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"time"

	"app/engine/block"
	"app/engine/failure"
	"app/engine/model"
	"app/engine/ordered"
	"app/engine/pivot"
	"app/engine/sqlgen"
	"app/engine/sqltext"
	"app/engine/widget"
	"app/input"
	"app/services"
	"app/sources"
)

// TableRows is a page of a table when nobody says how many rows they want.
const TableRows = 100

const maxConditions = 20

// Reading is how somebody reads a table: a page of it, in the order and with the rows that
// they chose in its header. It is about every row, and not only the ones that were sent.
type Reading struct {
	Sort  *Sorted
	Where []model.Filter // Field is a column of the table
	Page  int            // from 1
	Size  int
	// Path are the clicks that lead from the card to the table, or to another chart.
	Path []Step
	// Ask is another question for the model of the card, before any click.
	Ask *Ask
	// Pivot is where the reader put the fields of a pivot, or nil for where the author did.
	Pivot *pivot.Order
}

type Sorted struct {
	Column     string
	Descending bool
}

// FirstPage is what a table shows before anybody touches it.
func FirstPage() *Reading { return &Reading{Page: 1, Size: TableRows} }

// ParseReading reads {sort?: {column, dir}, where?: [{column, op, value}], page?, size?,
// path?: [{at, by? | records? | rest?}], pivot?: {rows, cols}, ask?}, as it came in JSON. Without
// anything it is the first page.
func ParseReading(written map[string]any) (*Reading, error) {
	reading := FirstPage()
	for name, most := range map[string]*int{"page": &reading.Page, "size": &reading.Size} {
		value, sent := written[name]
		if !sent {
			continue
		}
		number, ok := value.(int64)
		if !ok || number < 1 || number > math.MaxInt32 {
			return nil, refuse("The " + name + " of a table is a number from 1.")
		}
		*most = int(number)
	}
	var err error
	if sort, _ := written["sort"].(*ordered.Map); sort != nil {
		if reading.Sort, err = parseSort(sort); err != nil {
			return nil, err
		}
	}
	where, _ := written["where"].([]any)
	if len(where) > maxConditions {
		return nil, refuse(fmt.Sprintf("A table takes %d conditions.", maxConditions))
	}
	for _, item := range where {
		condition, _ := item.(*ordered.Map)
		if condition == nil {
			return nil, refuse("A condition of a table is a column, an op and a value.")
		}
		column, _ := condition.Get("column")
		op, _ := condition.Get("op")
		value, _ := condition.Get("value")
		name, isName := column.(string)
		operator, isOperator := op.(string)
		if !isName || !isOperator || !slices.Contains(model.FilterOps, operator) {
			return nil, refuse("A condition of a table is a column, an op and a value.")
		}
		reading.Where = append(reading.Where, model.Filter{Field: name, Op: operator, Value: value})
	}
	if reading.Path, err = parsePath(written["path"]); err != nil {
		return nil, err
	}
	if asked, sent := written["ask"]; sent {
		if reading.Ask, err = parseAsk(asked); err != nil {
			return nil, err
		}
	}
	reading.Pivot, err = pivot.ParseOrder(written["pivot"])

	return reading, err
}

func refuse(message string) error {
	return failure.New(failure.InvalidParams, message, failure.Details("reason", "table"))
}

func parseSort(written *ordered.Map) (*Sorted, error) {
	column, _ := written.Get("column")
	direction, _ := written.Get("dir")
	name, ok := column.(string)
	if !ok || direction != "asc" && direction != "desc" {
		return nil, refuse("The sort of a table is a column and a dir, asc or desc.")
	}

	return &Sorted{name, direction == "desc"}, nil
}

// ParseSorts reads the order that somebody gave to the tables of a dashboard, by the ULIDs of
// their widgets. Only reading a table tells whether it has the column.
func ParseSorts(data input.Data) (map[string]*Sorted, error) {
	written, err := values(data, "sorts")
	if err != nil {
		return nil, err
	}
	sorts := map[string]*Sorted{}
	for widget, value := range written {
		sort, _ := value.(*ordered.Map)
		if sort == nil {
			return nil, refuse("The sorts of a dashboard are a column and a dir for each widget.")
		}
		if sorts[widget], err = parseSort(sort); err != nil {
			return nil, err
		}
	}

	return sorts, nil
}

// Read tells where a page is in its table.
type Read struct {
	Page int  `json:"page"`
	Size int  `json:"size"`
	More bool `json:"more"`
	// Rows are the ones of the whole table, or null while nobody counted them.
	Rows    *int64       `json:"rows"`
	Columns []ReadColumn `json:"columns"`
}

// ReadColumn is a column that a person may sort, filter and sum up, unless its type is empty.
type ReadColumn struct {
	Key  string          `json:"key"`
	Type model.FieldType `json:"type"`
}

// Column sums up the values of one column of a table. What its type does not have is null.
type Column struct {
	Rows     int64    `json:"rows"`
	Filled   int64    `json:"filled"`
	Distinct int64    `json:"distinct"`
	Min      any      `json:"min"`
	Max      any      `json:"max"`
	Sum      any      `json:"sum"`
	Average  *float64 `json:"average"`
}

// table is a Reading in the columns of the answer.
type table struct {
	reading *Reading
	columns []sqlgen.Listed // with the names that they have in the answer
	chosen  []widget.Column // the ones that the author shows, or none for all of them
	limit   int             // of the widget, or zero
	made    *answered       // every row, when they have calculations
}

func (t *table) find(name string) (int, error) {
	at := slices.IndexFunc(t.columns, func(column sqlgen.Listed) bool { return column.Name == name })
	if at < 0 {
		return 0, noColumn(name)
	}

	return at, nil
}

// shown finds a column for who reads the table. The answer may have others, which the author
// does not show, and they are refused as if they were not there.
func (t *table) shown(name string) (int, error) {
	if len(t.chosen) > 0 && !slices.ContainsFunc(t.chosen, func(column widget.Column) bool { return column.Key == name }) {
		return 0, noColumn(name)
	}

	return t.find(name)
}

func noColumn(name string) error {
	return failure.New(failure.UnknownField, fmt.Sprintf("The table has no column '%s'.", name), failure.Details("field", name))
}

// listing says it for the database. The groups of a table stay together in any order.
func (t *table) listing(groupBy string) (*sqlgen.Listing, error) {
	listing := &sqlgen.Listing{Skip: (t.reading.Page - 1) * t.reading.Size, Size: t.reading.Size}
	if sorted := t.reading.Sort; sorted != nil {
		at, err := t.shown(sorted.Column)
		if err != nil {
			return nil, err
		}
		if group, err := t.find(groupBy); err == nil && group != at {
			listing.Sort = append(listing.Sort, sqlgen.Sort{Column: group})
		}
		listing.Sort = append(listing.Sort, sqlgen.Sort{Column: at, Descending: sorted.Descending})
	}
	for _, condition := range t.reading.Where {
		at, err := t.shown(condition.Field)
		if err != nil {
			return nil, err
		}
		listing.Where = append(listing.Where, sqlgen.Condition{Column: at, Filter: condition})
	}

	return listing, nil
}

// filters are the conditions of the reader for the model. It is not ok when one of them is
// about what the question calculates.
func (t *table) filters(question sqlgen.Question) (filters []model.Filter, ok bool) {
	for _, condition := range t.reading.Where {
		at, err := t.shown(condition.Field)
		if err != nil || at >= len(question.Dimensions) || question.Dimensions[at].Bucket != "" {
			return nil, false
		}
		condition.Field = question.Dimensions[at].Field
		filters = append(filters, condition)
	}

	return filters, true
}

func (r *Reading) plain() bool { return r.Sort == nil && len(r.Where) == 0 }

// isTable tells whether the request reads the card as a table.
func (d *drawer) isTable() bool {
	return d.request.Table != nil && d.Card.isTable()
}

func (c *Card) isTable() bool { return c.Spec.Display.Type == widget.Table && c.Kind != widget.Pivot }

// MustBeTable refuses a card that is not read by pages.
func (c *Card) MustBeTable() error {
	if c.isTable() {
		return nil
	}

	return failure.New(failure.InvalidParams, "The widget is not a table that is read by pages.", failure.Details("reason", "table"))
}

// arrange puts the fields of a pivot where who reads it wants them.
func (d *drawer) arrange() error {
	if d.request.Table == nil || d.request.Table.Pivot == nil {
		return nil
	}
	if d.Spec.Pivot == nil {
		return failure.New(failure.InvalidParams, "The widget is not a pivot table.", failure.Details("reason", "pivot"))
	}
	table, err := d.Spec.Pivot.In(*d.request.Table.Pivot)
	if err != nil {
		return err
	}
	spec, card := *d.Spec, *d.Card
	spec.Pivot = &table
	card.Spec, d.Card = &spec, &card

	return nil
}

// prepare finds the columns of the table before it is read.
func (d *drawer) prepare(ctx context.Context) error {
	reading := *d.request.Table
	reading.Size = min(reading.Size, d.rows())
	if d.Spec.Display.Style.GroupBy != "" {
		reading.Size = d.rows() // a page would cut the groups
	}
	d.table = &table{reading: &reading}
	if d.Spec.Map != nil {
		d.table.chosen = d.Spec.Map.Columns
	}
	if d.Kind == widget.SQL {
		d.table.limit = d.Spec.Limit

		return nil
	}
	question, err := d.Spec.Question(d.Model)
	if err != nil {
		return err
	}
	used := map[string]bool{}
	for i, dimension := range question.Dimensions {
		field := d.Model.Field(dimension.Field)
		if field == nil {
			return nil // and asking says it
		}
		name := dimension.Field
		if used[name] {
			name = fmt.Sprintf("d%d", i) // as in the answer
		}
		used[name] = true
		d.table.columns = append(d.table.columns, sqlgen.Listed{Name: name, Type: dimension.Type(field.Type)})
	}
	for _, name := range question.Metrics {
		d.table.columns = append(d.table.columns, sqlgen.Listed{Name: name, Type: model.Number})
	}
	for _, c := range question.Calculations {
		d.table.columns = append(d.table.columns, sqlgen.Listed{Name: c.Name, Type: model.Number})
	}

	return nil
}

// describe finds the columns that a SELECT answers with. It asks for the first page, which
// whoever is sorting has just seen, so it is seldom a question for the database.
func (d *drawer) describe(ctx context.Context) error {
	if d.table.columns != nil {
		return nil
	}
	keep := d.keep
	keep.For, keep.Fresh = max(keep.For, time.Minute), false
	sql, err := d.sqlOfTable()
	if err != nil {
		return err
	}
	answer, err := services.From(ctx).Databases.Ask(ctx, d.Source, sources.Question{SQL: sql, Values: d.values, Options: d.options, Limit: TableRows}, d.origin, keep)
	if err != nil {
		return err
	}
	d.table.columns = listed(answer.Columns)

	return nil
}

// listed leaves without a type the columns that cannot be told apart by their names.
func listed(columns []sources.Column) []sqlgen.Listed {
	out := make([]sqlgen.Listed, len(columns))
	seen := map[string]int{}
	for i, column := range columns {
		out[i] = sqlgen.Listed{Name: column.Name}
		seen[column.Name]++
		switch kind := model.FieldType(column.Type); kind {
		case model.Number, model.String, model.Date, model.Datetime, model.Boolean:
			out[i].Type = kind
		}
	}
	if len(seen) < len(columns) {
		for i := range out {
			out[i].Type = ""
		}
	}

	return out
}

// sqlOfTable is the SELECT with the limit of the widget, which decides what the table has.
func (d *drawer) sqlOfTable() (string, error) {
	sql, err := sqlgen.Statement(d.Spec.SQL, d.Source.Engine, d.values)
	if err != nil || d.table.limit == 0 {
		return sql, err
	}

	return sqltext.First(sql, d.Source.Engine, d.table.limit)
}

// page asks for one of a SELECT, or for its totals.
func (d *drawer) page(ctx context.Context, listing *sqlgen.Listing) (*sources.Answer, error) {
	question, err := d.selected(ctx, d.rows(), listing)
	if err != nil {
		return nil, err
	}

	return services.From(ctx).Databases.Ask(ctx, d.Source, question, d.origin, d.keep)
}

func (d *drawer) selected(ctx context.Context, most int, listing *sqlgen.Listing) (sources.Question, error) {
	sql, err := d.sqlOfTable()
	if err != nil {
		return sources.Question{}, err
	}
	page := &sources.Page{Columns: d.table.columns, Options: d.options}
	page.MaxRows, page.Listing = most, listing

	return sources.Question{SQL: sql, Values: d.values, Options: d.options, Page: page}, nil
}

// finish tells where the page is, and gives the totals of every row when it has not all.
func (d *drawer) finish(ctx context.Context, drawing *Drawing) error {
	shown, isTable := drawing.Block.(*block.Table)
	if !isTable {
		return nil
	}
	reading := d.table.reading
	read := &Read{Page: reading.Page, Size: reading.Size, More: drawing.Meta.Truncated}
	for _, column := range shown.Columns {
		found := ReadColumn{Key: column.Key}
		if at, err := d.table.find(column.Key); err == nil {
			found.Type = d.table.columns[at].Type
		}
		read.Columns = append(read.Columns, found)
	}
	drawing.Meta.Table, drawing.Meta.Truncated = read, false
	if !read.More {
		read.Rows = new(int64((reading.Page-1)*reading.Size + drawing.Meta.RowCount))
	}
	if len(shown.Totals) == 0 || !read.More && reading.Page == 1 {
		return nil // the page has all that there is to add up
	}

	var totals []sqlgen.Total
	var keys []string
	adds := map[string]bool{}
	for _, column := range shown.Columns {
		adds[column.Key] = column.Format == nil || !column.Format.NoSum
	}
	for _, key := range shown.Totals {
		if at, err := d.table.find(key); err == nil && adds[key] && d.table.columns[at].Type == model.Number {
			totals, keys = append(totals, sqlgen.Total{Column: at, Aggregation: model.Sum}), append(keys, key)
		}
	}
	row, err := d.sums(ctx, totals)
	if err != nil {
		return err
	}
	read.Rows = new(whole(row[0]))
	shown.Sums = map[string]any{}
	for i, key := range keys {
		shown.Sums[key] = number(row[i+1])
	}

	return nil
}

// ranged gives the colors that depend on the least and on the most of a column the ones of
// the whole table, so that a number looks the same on every page.
func (d *drawer) ranged(ctx context.Context) error {
	conditions := slices.Clone(d.Spec.Display.Style.Conditions)
	var ends []sqlgen.Total
	var of []*widget.Condition
	for i := range conditions {
		c := &conditions[i]
		at, err := d.table.find(c.Col)
		if err != nil || c.Kind == widget.RuleCondition || c.Min != nil && c.Max != nil || d.table.columns[at].Type != model.Number {
			continue
		}
		of = append(of, c)
		ends = append(ends, sqlgen.Total{Column: at, Aggregation: model.Min}, sqlgen.Total{Column: at, Aggregation: model.Max})
	}
	if len(of) == 0 {
		return nil
	}
	row, err := d.sums(ctx, ends)
	if err != nil {
		return err
	}
	for i, c := range of {
		least, isNumber := block.Number(row[1+2*i])
		most, _ := block.Number(row[2+2*i])
		if !isNumber {
			continue
		}
		if c.Kind == widget.BarCondition { // which begins at zero
			least, most = min(least, 0), max(most, 0)
		}
		c.Min, c.Max = cmp.Or(c.Min, &least), cmp.Or(c.Max, &most)
	}
	spec := *d.Spec
	spec.Display.Style.Conditions = conditions
	card := *d.Card
	card.Spec, d.Card = &spec, &card

	return nil
}

// sums gives how many rows the table has, and then each total of them.
func (d *drawer) sums(ctx context.Context, totals []sqlgen.Total) ([]any, error) {
	if err := d.describe(ctx); err != nil {
		return nil, err
	}
	listing, err := d.table.listing("")
	if err != nil {
		return nil, err
	}
	listing.Sort, listing.Skip, listing.Size, listing.Totals = nil, 0, 1, append([]sqlgen.Total{}, totals...)
	var answer *sources.Answer
	if d.Kind == widget.SQL {
		answer, err = d.page(ctx, listing)
	} else {
		var question sqlgen.Question
		if question, err = d.question(); err != nil {
			return nil, err
		}
		var asked *answered
		if asked, err = d.askModel(ctx, question, listing); err == nil {
			answer = asked.Answer
		}
	}
	if err != nil {
		return nil, err
	}
	if len(answer.Rows) != 1 || len(answer.Rows[0]) != 1+len(totals) {
		return nil, fmt.Errorf("boards: the totals of a table came in %d rows", len(answer.Rows))
	}

	return answer.Rows[0], nil
}

// begin gets ready to read the card as a table.
func (c *Card) begin(ctx context.Context, request *Request) (*drawer, error) {
	if request.Table == nil {
		request.Table = FirstPage()
	}
	d, err := c.drawer(ctx, request)
	if err != nil {
		return nil, err
	}
	if err := d.MustBeTable(); err != nil {
		return nil, err
	}
	if err := d.prepare(ctx); err != nil {
		return nil, err
	}

	return d, d.describe(ctx)
}

// Count tells how many rows the table has for who asks.
func (c *Card) Count(ctx context.Context, request *Request) (int64, error) {
	ctx, err := c.reading(ctx, request.Dashboard)
	if err != nil {
		return 0, err
	}
	d, err := c.begin(ctx, request)
	if err != nil {
		return 0, err
	}
	row, err := d.sums(ctx, nil)
	if err != nil {
		return 0, err
	}

	return whole(row[0]), nil
}

// TotalRow has the totals of the columns whose numbers do not add up.
func (c *Card) TotalRow(ctx context.Context, request *Request) (block.Keys, error) {
	drawing, err := c.Draw(ctx, request)
	if err != nil {
		return nil, err
	}
	table, _ := drawing.Block.(*block.Table)
	if table == nil {
		return nil, nil
	}

	return table.TotalRow, nil
}

// Every gives the rows of a table as they are drawn, a few at a time, in the order and with
// the conditions of who reads it. It says whether there were more than the most. They come
// from the data source, even when the model has a copy.
func (c *Card) Every(ctx context.Context, request *Request, most int, give func(*block.Table) error) (more bool, err error) {
	if ctx, err = c.reading(ctx, request.Dashboard); err != nil {
		return false, err
	}
	d, err := c.begin(ctx, request)
	if err != nil {
		return false, err
	}
	listing, err := d.table.listing(d.Spec.Display.Style.GroupBy)
	if err != nil {
		return false, err
	}

	return d.every(ctx, listing, most, give)
}

func (d *drawer) every(ctx context.Context, listing *sqlgen.Listing, most int, give func(*block.Table) error) (more bool, err error) {
	listing.Skip, listing.Size = 0, most
	// The first rows decide how a column is written, for all of them.
	var columns []block.Column
	draw := func(data block.Data) error {
		if columns == nil {
			columns = data.Columns
		}
		data.Columns = columns
		built, err := d.build(ctx, data, nil)
		if err != nil {
			return err
		}

		return give(built.(*block.Table))
	}

	databases := services.From(ctx).Databases
	if d.Kind == widget.SQL {
		question, err := d.selected(ctx, most, listing)
		if err != nil {
			return false, err
		}

		return databases.AskEach(ctx, d.Source, question, d.origin, func(columns []sources.Column, rows [][]any) error {
			return draw(d.typed(columns, rows))
		})
	}

	question, err := d.question()
	if err != nil {
		return false, err
	}
	if len(question.Calculations) > 0 {
		page, err := d.calculatedPage(ctx, most, question, listing)
		if err != nil {
			return false, err
		}

		return page.Truncated, draw(modeled(page.query, page.Rows, question))
	}
	question = d.inOrder(question, listing)
	options := d.options
	options.MaxRows, options.Listing = most, listing
	var query *sqlgen.Query

	return databases.ReadEach(ctx, d.Source, d.origin, func(rows *sqlgen.RowScope) (*sqlgen.Query, error) {
		options.Rows = rows
		var err error
		query, err = sqlgen.Build(d.Model, question, d.Source.Engine, options)

		return query, err
	}, func(_ []sources.Column, rows [][]any) error { return draw(modeled(query, rows, question)) })
}

// Summarize sums up one column of a table, over all the rows that the person reads in it.
func (c *Card) Summarize(ctx context.Context, request *Request, name string) (*Column, error) {
	ctx, err := c.reading(ctx, request.Dashboard)
	if err != nil {
		return nil, err
	}
	d, err := c.begin(ctx, request)
	if err != nil {
		return nil, err
	}
	at, err := d.table.shown(name)
	if err != nil {
		return nil, err
	}
	kind := d.table.columns[at].Type
	totals := []sqlgen.Total{{Column: at, Aggregation: model.Count}}
	if kind != "" {
		totals = append(totals, sqlgen.Total{Column: at, Aggregation: model.CountDistinct})
	}
	if kind == model.Number || kind == model.Date || kind == model.Datetime {
		totals = append(totals, sqlgen.Total{Column: at, Aggregation: model.Min}, sqlgen.Total{Column: at, Aggregation: model.Max})
	}
	if kind == model.Number {
		totals = append(totals, sqlgen.Total{Column: at, Aggregation: model.Sum})
	}
	row, err := d.sums(ctx, totals)
	if err != nil {
		return nil, err
	}

	row = append(row, make([]any, 6-len(row))...)
	summary := &Column{Rows: whole(row[0]), Filled: whole(row[1]), Distinct: whole(row[2])}
	if summary.Filled == 0 {
		return summary, nil // ClickHouse has a zero for each of the others
	}
	summary.Min, summary.Max = row[3], row[4]
	if kind == model.Number {
		summary.Min, summary.Max, summary.Sum = number(row[3]), number(row[4]), number(row[5])
		if sum, ok := block.Number(row[5]); ok {
			summary.Average = new(sum / float64(summary.Filled))
		}
	}

	return summary, nil
}

// number reads the ones that a database writes as text to keep their digits.
func number(value any) any {
	if _, isText := value.(string); isText {
		if n, ok := block.Number(value); ok {
			return n
		}
	}

	return value
}

func whole(value any) int64 {
	n, _ := block.Number(value)

	return int64(n)
}
