package boards

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"time"

	"app/customers"
	"app/engine/block"
	"app/engine/dashboard"
	"app/engine/model"
	"app/engine/period"
	"app/engine/sqlgen"
	"app/engine/target"
	"app/engine/widget"
	"app/models"
	"app/sources"
	"app/tenant"
)

// EachCustomer is what a goal is by when each customer has its own database: no field of the model
// says whose rows they are.
const EachCustomer = "@customer"

// PartOf is how a value of a field is written in the numbers of a goal. A database may give the
// number 12 as 12, 12.0 or "12.00".
func PartOf(value any, field *model.Field) string {
	if field != nil && field.Type == model.Number {
		if number, ok := block.Number(value); ok {
			return strconv.FormatFloat(number, 'f', -1, 64)
		}

		return ""
	}
	text, _ := value.(string)

	return text
}

// parts are the values that some rows are of. every: they are of all of them. No parts at all is
// for rows that nobody knows whose they are.
type parts struct {
	every bool
	of    []string
}

func (p parts) none() bool { return !p.every && len(p.of) == 0 }

func (p parts) only(values []string) parts {
	if p.every {
		return parts{of: values}
	}

	return parts{of: slices.DeleteFunc(slices.Clone(p.of), func(one string) bool { return !slices.Contains(values, one) })}
}

// theirs are the parts of a goal that the reader has all the rows of.
func (d *drawer) theirs(ctx context.Context, by *string) (parts, error) {
	if sources.ReadsOwn(ctx, d.Source) {
		if by == nil || *by != EachCustomer || tenant.DatabaseOf(ctx) == 0 {
			return parts{}, nil
		}
		customer, err := customers.ByID(ctx, new(tenant.DatabaseOf(ctx)))
		if err != nil {
			return parts{}, err
		}

		return parts{of: []string{customer.ULID}}, nil
	}
	if d.everyRow {
		return parts{every: true}, nil
	}
	if by == nil || *by == EachCustomer || len(d.Feeds()) > 0 {
		return parts{}, nil
	}
	values, _ := d.scope.Confined(d.unveiled, *by)
	of := []string{}
	for _, value := range values {
		of = append(of, PartOf(value, d.unveiled.Field(*by)))
	}

	return parts{of: of}, nil
}

// asked leaves the parts that the conditions of a question are about.
func (g *goal) asked(filters []model.Filter) parts {
	left := g.theirs
	for _, filter := range filters {
		if g.By == nil || filter.Field != *g.By {
			continue
		}
		values := []string{}
		switch value := filter.Value.(type) {
		case []any:
			for _, one := range value {
				values = append(values, PartOf(one, g.field))
			}
		default:
			values = append(values, PartOf(value, g.field))
		}
		if filter.Op != "=" && filter.Op != "in" {
			return parts{}
		}
		left = left.only(values)
	}

	return left
}

// size is what is wanted of some parts together, which is not known when one of them has no number.
func (g *goal) size(of parts, unit string, start time.Time) (float64, bool) {
	if of.every {
		return g.values[""].For(unit, start, g.adds)
	}
	if len(of.of) > 1 && !g.adds {
		return 0, false
	}
	sum := 0.0
	for _, part := range of.of {
		number, ok := g.values[part].For(unit, start, g.adds)
		if part == "" || !ok {
			return 0, false
		}
		sum += number
	}

	return sum, !of.none()
}

// PartNow is how one of the parts of a goal is doing.
type PartNow struct {
	Part   string  `json:"part"`
	Value  float64 `json:"value"`
	Target float64 `json:"target"`
	target.Progress
}

// mostParts are the ones that a page shows.
const mostParts = 200

// partsNow compares each part with its goal, for who reads all the rows.
func (c *Card) partsNow(ctx context.Context, goal *models.Goal, values map[string]target.Values, unit string, today period.Day) ([]PartNow, error) {
	metric, by := c.Model.Metric(goal.Metric), c.Model.Field(*goal.By)
	span, wanted := target.Of(unit, today.Time), map[string]float64{}
	var asked []any
	for _, part := range sortedParts(values) {
		size, ok := values[part].For(unit, span.From, metric.Adds())
		if part == "" || !ok || size <= 0 || len(asked) == mostParts {
			continue
		}
		wanted[part] = size
		if by.Type != model.Number {
			asked = append(asked, part)
		} else if number, err := strconv.ParseFloat(part, 64); err == nil {
			asked = append(asked, number)
		}
	}
	if len(asked) == 0 {
		return nil, nil
	}
	card := *c
	card.Spec = &widget.Spec{Kind: widget.Model, Display: widget.Display{Type: widget.Table}, Query: &sqlgen.Question{
		Dimensions: []sqlgen.Dimension{{Field: *goal.By}}, Metrics: []string{goal.Metric},
		Filters: []model.Filter{
			{Field: goal.Field, Op: ">=", Value: span.From.Format(time.DateOnly)}, {Field: goal.Field, Op: "<=", Value: span.To.Format(time.DateOnly)},
			{Field: *goal.By, Op: "in", Value: asked},
		},
	}}
	d, err := card.drawer(ctx, &Request{Origin: "render", Access: dashboard.Access{Studio: true}})
	if err != nil {
		return nil, err
	}
	question, err := d.question()
	if err != nil {
		return nil, err
	}
	answer, err := d.askModel(ctx, question, nil)
	if err != nil {
		return nil, err
	}
	now := []PartNow{}
	for _, row := range answer.Rows {
		number, ok := block.Number(row[1])
		part := PartOf(row[0], by)
		if size, isWanted := wanted[part]; ok && isWanted {
			now = append(now, PartNow{part, number, size, target.Look(target.Kind(goal.Kind), number, size, span, today.Time, metric.Adds())})
			delete(wanted, part)
		}
	}
	// A sum of no rows is zero. Of an average nobody knows.
	if metric.Agg == model.Sum || metric.Agg == model.Count {
		for part, size := range wanted {
			now = append(now, PartNow{part, 0, size, target.Look(target.Kind(goal.Kind), 0, size, span, today.Time, metric.Adds())})
		}
	}
	slices.SortFunc(now, func(a, b PartNow) int { return cmp.Compare(a.Part, b.Part) })

	return now, nil
}

func sortedParts(values map[string]target.Values) []string {
	all := make([]string, 0, len(values))
	for part := range values {
		all = append(all, part)
	}
	slices.Sort(all)

	return all
}
