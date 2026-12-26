package boards

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"time"

	"go.laravel.com/db"

	"app/api"
	"app/customers"
	"app/engine/block"
	"app/engine/calculation"
	"app/engine/dashboard"
	"app/engine/failure"
	"app/engine/model"
	"app/engine/result"
	"app/engine/sqlgen"
	"app/engine/target"
	"app/engine/widget"
	"app/models"
	"app/permissions"
	"app/tenant"
)

// goal is one of the organization, with its numbers.
type goal struct {
	models.Goal
	values map[string]target.Values // by the part, and the ones of the whole in ""
	adds   bool
	theirs parts        // the ones that the reader reads all of
	field  *model.Field // the one of By
}

// GoalValues are the numbers of some goals, by the id of each one and by the part.
func GoalValues(ctx context.Context, ids ...int64) (map[int64]map[string]target.Values, error) {
	rows, err := tenant.Query[models.GoalTarget](ctx).WhereIn("goal_id", ids).Get(ctx)
	if err != nil {
		return nil, err
	}
	values := map[int64]map[string]target.Values{}
	for _, id := range ids {
		values[id] = map[string]target.Values{}
	}
	for _, row := range rows {
		day, err := time.Parse(time.DateOnly, row.StartsOn)
		if err != nil {
			return nil, err
		}
		if values[row.GoalID][row.Part] == nil {
			values[row.GoalID][row.Part] = target.Values{}
		}
		values[row.GoalID][row.Part].Set(row.Unit, day, row.Value)
	}

	return values, nil
}

// period reads the goals that the card shows. A gauge asks for the period of its goal, so it
// has to be known before the question.
func (d *drawer) period(ctx context.Context) error {
	var asked []string
	for _, line := range d.Spec.Display.Style.Goals {
		if line.Set != "" {
			asked = append(asked, line.Set)
		}
	}
	gauge := d.Spec.Goal
	isGauge := gauge != nil && gauge.Set != ""
	if isGauge {
		asked = append(asked, gauge.Set)
	}
	if len(asked) == 0 {
		return nil
	}
	if err := d.readGoals(ctx, asked); err != nil {
		return err
	}
	same := *d.Card
	same.Spec = new(*d.Spec)
	d.Card = &same
	if !isGauge {
		return nil
	}

	set := d.goals[gauge.Set]
	if set == nil {
		return api.Fail(http.StatusUnprocessableEntity, api.WidgetInvalidSpec, "The goal of this card does not exist any more. Choose another one.",
			map[string]string{"field": "goal", "reason": "goal_missing"})
	}
	span := target.Of(gauge.Unit, d.today.Time)
	goal := &widget.Goal{Field: set.Field, From: span.From.Format(time.DateOnly), To: span.To.Format(time.DateOnly), Kind: target.Kind(set.Kind)}
	question := d.Spec.Query
	size, isThere := set.size(set.asked(d.filters(question.Filters)), gauge.Unit, span.From)
	if isThere && size > 0 && d.showsGoal(ctx, set, question.Metrics) {
		goal.Target = size
		same.Spec.Goal = goal

		return nil
	}
	// The number is still the one of the period.
	d.withoutGoal(1)
	asks := *question
	asks.Filters = append(slices.Clone(question.Filters),
		model.Filter{Field: goal.Field, Op: ">=", Value: goal.From}, model.Filter{Field: goal.Field, Op: "<=", Value: goal.To})
	same.Spec.Query, same.Spec.Goal, same.Spec.Map, same.Spec.Display.Type = &asks, nil, nil, widget.KPIs

	return nil
}

// fromZero gives zero to the sum of a period that has no rows yet. A database answers the same,
// nothing, when the rows are there without their numbers, and then nobody knows the sum.
func (d *drawer) fromZero(ctx context.Context, question sqlgen.Question, data *block.Data) error {
	if d.Spec.Goal == nil || len(data.Rows) != 1 || data.Rows[0][0] != nil {
		return nil
	}
	metric := d.Model.Metric(question.Metrics[0])
	if metric == nil || metric.Agg != model.Sum {
		return nil
	}
	rows := model.Metric{Name: "md_rows", Label: "rows", Agg: model.Count, Field: model.AllRows, Filter: metric.Filter}
	reads, err := d.Model.With(rows)
	if err != nil {
		return err
	}
	counted := sqlgen.Question{Metrics: []string{rows.Name}, Filters: question.Filters}
	answer, err := d.read(ctx, 1, nil, func(options sqlgen.Options) (*asked, error) {
		query, err := sqlgen.Build(reads, counted, d.Source.Engine, options)

		return &asked{query, counted, []model.Metric{rows}}, err
	})
	if err != nil || len(answer.Rows) == 0 {
		return err
	}
	if count, ok := block.Number(answer.Rows[0][0]); ok && count == 0 {
		first := slices.Clone(data.Rows[0])
		first[0] = 0.0
		data.Rows = [][]any{first}
	}

	return nil
}

// borrow puts the numbers of other cards in the places of their names: in a goal, in a band of a
// gauge and in a rule of color. They are the numbers that this reader sees there, so a card that
// they do not see gives none.
func (d *drawer) borrow(ctx context.Context) error {
	cards := d.Spec.Display.Style.Limits()
	if len(cards) == 0 {
		return nil
	}
	numbers := map[string]float64{}
	for _, card := range cards {
		number, err := d.numberOf(ctx, card)
		if err != nil {
			return err
		}
		if number != nil {
			numbers[card] = number.Value
		}
	}
	same := *d.Card
	same.Spec = new(*d.Spec)
	d.Card = &same
	d.leftOut(same.Spec.Display.Style.Settle(numbers))

	return nil
}

// leftOut says how many goals were, and gives the number of a gauge that has nowhere to end now.
func (d *drawer) leftOut(count int) {
	if count > 0 && d.Spec.Unended() {
		d.Spec.ShowNumber()
	}
	d.withoutGoal(count)
}

// numberOf is the number that this reader sees in another card, or nil.
func (d *drawer) numberOf(ctx context.Context, ulid string) (*Lent, error) {
	// Two cards may name each other, and a click left only the rows of one point.
	if d.request.borrowed || len(d.pinned) > 0 {
		return nil, nil
	}
	other, request, err := d.beside(ctx, d.request, ulid)
	if err == nil && other != nil {
		request.borrowed = true
		var drawing *Drawing
		if drawing, err = other.Draw(ctx, request); err == nil {
			switch b := drawing.Block.(type) {
			case *block.Gauge:
				return &Lent{other.Widget.Name, b.Value, b.Format}, nil
			case *block.KPIs:
				if len(b.Items) == 0 {
					return nil, nil
				}
				if number, isNumber := block.Number(b.Items[0].Value); isNumber {
					return &Lent{other.Widget.Name, number, b.Items[0].Format}, nil
				}
			}

			return nil, nil
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		slog.InfoContext(ctx, "the number of another card was left out, because it was not drawn", "widget", ulid, "error", err)
	}

	return nil, nil
}

// beside finds another card as the reader sees it: on the same dashboard, with its filters, or by
// itself, for a member. Visitors have only what was published.
func (c *Card) beside(ctx context.Context, asked *Request, ulid string) (*Card, *Request, error) {
	isStudio := asked.Access.Studio
	if c.document != nil && c.document.Has(ulid) {
		request := *asked
		request.Table = nil
		card, err := c.document.Card(ctx, ulid)
		// What a visitor may open was decided for the whole dashboard. A member may not see all of
		// it, and the people of a customer are members.
		if err != nil || !isStudio && !tenant.External(ctx) {
			return card, &request, err
		}
		may, err := permissions.Of(ctx)
		if err != nil || !card.Seen(may) {
			return nil, nil, err
		}

		return card, &request, nil
	}
	if !isStudio {
		return nil, nil, nil
	}
	may, err := permissions.Of(ctx)
	if err != nil {
		return nil, nil, err
	}
	request := &Request{Access: asked.Access, Origin: asked.Origin, Fresh: asked.Fresh, Live: asked.Live}
	card, err := Find(ctx, may, request, ulid, "", false)
	if err != nil || card.Widget.DashboardID != nil { // it needs the filters of a dashboard that is not this one
		return nil, nil, err
	}
	// What is of a customer may be sent to them, and has only what is of them.
	place := c.Widget.CollectionID
	if asked.Dashboard != nil {
		place = asked.Dashboard.CollectionID
	}
	customer, err := customers.Of(ctx, place)
	if err != nil || customer == nil {
		return card, request, err
	}
	other, err := customers.Of(ctx, card.Widget.CollectionID)
	if err != nil || other == nil || other.ID != customer.ID {
		return nil, nil, err
	}

	return card, request, nil
}

// Lenders are the other cards that the reader sees a number of here, as a goal.
func (c *Card) Lenders(ctx context.Context, request *Request) ([]*Card, error) {
	var lenders []*Card
	for _, ulid := range c.Spec.Display.Style.Borrowed() {
		other, _, err := c.beside(ctx, request, ulid)
		_, refused := errors.AsType[*api.Error](err)
		_, broken := errors.AsType[*failure.Error](err)
		switch {
		case refused, broken, db.IsNotFound(err):
		case err != nil:
			return nil, err
		case other != nil:
			lenders = append(lenders, other)
		}
	}

	return lenders, nil
}

// GoalNow is how a goal is doing in the period that today is in.
type GoalNow struct {
	Unit string `json:"unit"`
	// Block is nil when only the parts have a goal.
	Block block.Block `json:"block"`
	Parts []PartNow   `json:"parts,omitzero"`
}

// GoalCard is a gauge with the metric of a goal, which nobody saved.
func GoalCard(ctx context.Context, goal *models.Goal, source *models.DataSource) (*Card, error) {
	m, err := openFor(ctx, goal.Dataset, source)
	if err != nil {
		return nil, err
	}
	if m.Metric(goal.Metric) == nil {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.WidgetInvalidSpec, "The model does not have the metric of this goal any more.",
			map[string]string{"field": "metric", "reason": "metric_missing"})
	}

	return &Card{
		Widget: &models.Widget{CollectionID: goal.Dataset.CollectionID, DataSourceID: goal.Dataset.DataSourceID},
		Kind:   widget.Model, Dataset: goal.Dataset, Model: m, Source: source,
		Spec: &widget.Spec{
			Kind: widget.Model, Query: &sqlgen.Question{Metrics: []string{goal.Metric}}, Display: widget.Display{Type: widget.Gauge},
		},
	}, nil
}

// Wanted is what a goal asks for in the period of a unit that begins in a day, for everything
// together.
func Wanted(ctx context.Context, goal *models.Goal, card *Card, unit string, start time.Time) (float64, bool, error) {
	values, err := GoalValues(ctx, goal.ID)
	if err != nil {
		return 0, false, err
	}
	size, ok := values[goal.ID][""].For(unit, start, card.Model.Metric(goal.Metric).Adds())

	return size, ok && size > 0, nil
}

// Ended draws a gauge of a goal in a period that is over, with the numbers of now.
func Ended(ctx context.Context, goal *models.Goal, card *Card, wanted float64, span target.Span) (*Drawing, error) {
	card.Spec.Goal = &widget.Goal{
		Field: goal.Field, From: span.From.Format(time.DateOnly), To: span.To.Format(time.DateOnly),
		Kind: target.Kind(goal.Kind), Target: wanted,
	}

	return card.Draw(ctx, &Request{Origin: "render", Access: dashboard.Access{Studio: true}, Fresh: true, Live: true})
}

// Now draws a gauge of a goal, of the month if it has one for this month, or of the year or the
// day. It is nil when nothing is wanted now.
func Now(ctx context.Context, goal *models.Goal, source *models.DataSource) (*GoalNow, error) {
	card, err := GoalCard(ctx, goal, source)
	if err != nil {
		return nil, err
	}
	m, metric := card.Model, card.Model.Metric(goal.Metric)
	values, err := GoalValues(ctx, goal.ID)
	if err != nil {
		return nil, err
	}
	today, err := tenant.Today(ctx)
	if err != nil {
		return nil, err
	}
	for _, unit := range []string{"month", "year", "day"} {
		size, ok := values[goal.ID][""].For(unit, target.Of(unit, today.Time).From, metric.Adds())
		now := &GoalNow{Unit: unit}
		card.Spec.Goal = &widget.Goal{Set: goal.ULID, Unit: unit}
		if goal.By != nil && *goal.By != EachCustomer && m.Field(*goal.By) != nil {
			if now.Parts, err = card.partsNow(ctx, goal, values[goal.ID], unit, today); err != nil {
				return nil, err
			}
		}
		if ok && size > 0 {
			drawing, err := card.Draw(ctx, &Request{Origin: "render", Access: dashboard.Access{Studio: true}})
			if err != nil {
				return nil, err
			}
			now.Block = drawing.Block
		}
		if now.Block != nil || len(now.Parts) > 0 {
			return now, nil
		}
	}

	return nil, nil
}

func (d *drawer) readGoals(ctx context.Context, ulids []string) error {
	d.goals = map[string]*goal{}
	if d.Dataset == nil || d.Kind != widget.Model {
		return nil
	}
	found, err := tenant.Query[models.Goal](ctx).WhereIn("ulid", ulids).WhereEq("dataset_id", d.Dataset.ID).Get(ctx)
	if err != nil || len(found) == 0 {
		return err
	}
	ids := make([]int64, len(found))
	for i := range found {
		ids[i] = found[i].ID
	}
	values, err := GoalValues(ctx, ids...)
	if err != nil {
		return err
	}
	for _, one := range found {
		// The metric may be hidden from the reader, or not be in the model any more.
		if metric := d.Model.Metric(one.Metric); metric != nil {
			var field *model.Field
			if one.By != nil {
				field = d.unveiled.Field(*one.By)
			}
			theirs, err := d.theirs(ctx, one.By)
			if err != nil {
				return err
			}
			d.goals[one.ULID] = &goal{one, values[one.ID], metric.Adds(), theirs, field}
		}
	}

	return nil
}

// showsGoal tells whether a goal is about the numbers of the card, as this reader sees them.
// Next to a part of the rows that has no goal of its own, it would say something false.
func (d *drawer) showsGoal(ctx context.Context, set *goal, metrics []string) bool {
	if set == nil || set.theirs.none() || !slices.Contains(metrics, set.Metric) {
		return false
	}
	access := d.request.Access
	// The people of a customer have the goal that is only of them.
	if !access.Studio && !access.Goals && (set.theirs.every || !tenant.External(ctx)) {
		return false
	}
	isOther := func(field string) bool { return field != set.Field && (set.By == nil || field != *set.By) }

	return !slices.ContainsFunc(d.applied.Conditions, func(f model.Filter) bool { return isOther(f.Field) }) &&
		// A click left only the rows of one point.
		!slices.ContainsFunc(d.pinned, isOther)
}

func (d *drawer) withoutGoal(count int) {
	// A visitor who was not given the goals does not hear that there are any.
	if access := d.request.Access; count > 0 && (access.Studio || access.Goals) {
		d.notices = append(d.notices, block.Notice{Reason: block.NoGoal, Count: count})
	}
}

// lines gives each goal of the organization a column with its number in the period of every
// row, and from there on it is like any other goal of a column.
func (d *drawer) lines(ctx context.Context, question sqlgen.Question, data *block.Data) error {
	if d.goals == nil {
		return nil
	}
	style := &d.Spec.Display.Style
	kept, left := []widget.GoalLine{}, 0
	rows := slices.Clone(data.Rows)
	for _, line := range style.Goals {
		if line.Set == "" {
			kept = append(kept, line)
			continue
		}
		set := d.goals[line.Set]
		var numbers []any
		if d.showsGoal(ctx, set, question.Metrics) && (line.Of == "" || line.Of == set.Metric) {
			var err error
			if numbers, err = d.numbers(set, question, rows); err != nil {
				return err
			}
		}
		if numbers == nil {
			left++
			continue
		}
		name := "md_goal_" + strconv.Itoa(len(data.Columns))
		of := slices.IndexFunc(data.Columns, func(c block.Column) bool { return c.Name == set.Metric })
		data.Columns = append(data.Columns, block.Column{Name: name, Type: result.Number, Format: data.Columns[of].Format, Hidden: true})
		for i, row := range rows {
			rows[i] = append(slices.Clone(row), numbers[i])
		}
		if line.Label == "" {
			line.Label = set.Name
		}
		line.Set, line.Col, line.Of = "", name, set.Metric
		kept = append(kept, line)
	}
	style.Goals, data.Rows = kept, rows
	d.leftOut(left)

	return nil
}

// numbers are the ones of a goal for the period of each row, or nil when the rows are not
// periods of it.
func (d *drawer) numbers(set *goal, question sqlgen.Question, rows [][]any) ([]any, error) {
	numbers, isAny := make([]any, len(rows)), false
	at := slices.IndexFunc(question.Dimensions, func(by sqlgen.Dimension) bool { return by.Field == set.Field && by.IsCalendar() })
	others := len(question.Dimensions)
	if at >= 0 {
		others--
	}
	of := set.asked(question.Filters)
	// Rows that are each of one part have the goal of that part. A line has room for one goal.
	part := slices.IndexFunc(question.Dimensions, func(by sqlgen.Dimension) bool { return set.By != nil && by.Field == *set.By })
	if part >= 0 && others == 1 && (at < 0 || d.isTable()) {
		others = 0
	} else {
		part = -1
	}
	// Each part of a stack is not the goal, and its height is.
	if others > 0 && (at < 0 || !d.Spec.Display.Style.Stacked) {
		return nil, nil
	}
	var unit string
	var day time.Time
	if at < 0 {
		var ok bool
		var err error
		if unit, day, ok, err = d.single(set, question); err != nil || !ok {
			return nil, err
		}
	} else {
		unit = question.Dimensions[at].Bucket
	}
	for i, row := range rows {
		if at >= 0 {
			text, _ := row[at].(string)
			var err error
			if day, err = time.Parse(time.DateOnly, text[:min(len(text), len(time.DateOnly))]); err != nil {
				continue // the rows without a date
			}
		}
		these := of
		if part >= 0 {
			these = of.only([]string{PartOf(row[part], set.field)})
		}
		if number, ok := set.size(these, unit, day); ok {
			numbers[i], isAny = number, true
		}
	}
	if !isAny {
		return nil, nil
	}

	return numbers, nil
}

// single is the period of a card without them, when its filters leave exactly one.
func (d *drawer) single(set *goal, question sqlgen.Question) (unit string, start time.Time, isOne bool, err error) {
	from, to, err := calculation.Ends(question.Filters, set.Field, d.options)
	if err != nil || from.IsZero() || to.IsZero() {
		return "", from, false, err
	}
	for _, unit := range []string{"day", "week", "month", "quarter", "year"} {
		if span := target.Of(unit, from); span.From.Equal(from) && span.To.Equal(to) {
			return unit, from, true, nil
		}
	}

	return "", from, false, nil
}
