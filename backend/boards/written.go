package boards

import (
	"context"

	"app/engine/calculation"
	"app/engine/dashboard"
	enginemodel "app/engine/model"
	"app/engine/pivot"
	"app/engine/sqlgen"
	"app/engine/widget"
	"app/rowaccess"
)

// Written is the SQL of a question, for whoever may write SQL on its data source.
type Written struct {
	SQL    string              `json:"sql"`
	Params []enginemodel.Param `json:"params"`
	// Columns are the ones that it answers with, and what people call them.
	Columns []sqlgen.Column `json:"columns"`
	// Whole is false when the card does something else with the answer: the calculations over
	// it, or the axes of a pivot table.
	Whole bool `json:"whole"`
}

// Write gives the SQL that asks the data source what the card asks, on this day. It does not
// run it. Whoever has rules about rows gets a refusal, as with any SQL.
func (c *Card) Write(ctx context.Context) (*Written, error) {
	if err := rowaccess.MustReadAll(ctx, c.Source); err != nil {
		return nil, err
	}
	d, err := c.drawer(ctx, &Request{Origin: "preview", Access: dashboard.Access{Studio: true}})
	if err != nil {
		return nil, err
	}
	options := d.options
	options.Rows, options.Whole = sqlgen.EveryRow, true
	written := &Written{Whole: true}
	var query *sqlgen.Query
	if c.Kind == widget.Pivot {
		table := *d.Spec.Pivot
		table.Filters = d.filters(table.Filters)
		plan, err := pivot.New(d.Model, table, d.Source.Engine, options)
		if err != nil {
			return nil, err
		}
		query, written.Whole = plan.Query, false
	} else {
		question, err := d.question()
		if err != nil {
			return nil, err
		}
		if len(question.Calculations) > 0 {
			plan, err := calculation.New(d.Model, question, options)
			if err != nil {
				return nil, err
			}
			question, written.Whole = plan.Questions[0], false
		}
		if query, err = sqlgen.Build(d.Model, question, d.Source.Engine, options); err != nil {
			return nil, err
		}
	}
	written.Columns = query.Columns
	written.SQL, written.Params, err = query.Spelled(d.Source.Engine)

	return written, err
}
