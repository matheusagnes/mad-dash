package sources

import (
	"context"
	"time"

	"app/engine/transport"
	"app/models"
	"app/rowaccess"
)

// Extract gives each row of a query that package lake wrote, as the database sent it. The run
// of the copy is its history: a large table takes thousands of these.
func (d *Databases) Extract(ctx context.Context, source *models.DataSource, sql string, args []any, row func(row []any) error) error {
	if source.RowSecurityEnabled {
		return rowaccess.Refused("row_scope_not_copied")
	}
	to, err := d.connection(ctx, source)
	if err != nil {
		return err
	}
	sql, args, err = native(source.Engine, sql, args)
	if err != nil {
		return err
	}
	var refused error // by who takes the rows, and it is not news about the database
	started := time.Now()
	_, err = d.files.Stream(ctx, to, sql, args, func(_ []transport.Column, cells []any) error {
		refused = row(cells)

		return refused
	})
	if refused != nil {
		return refused
	}
	if d.settings.Observe != nil {
		d.settings.Observe(source.Engine, err != nil, new(time.Since(started).Milliseconds()))
	}
	if err != nil {
		return d.explain(ctx, err)
	}

	return nil
}

// Produce gives each row of a query that somebody wrote, as the database sent it, for a table that
// is made of them. It returns the columns even when there is no row, and whether there were more
// than the limit.
func (d *Databases) Produce(ctx context.Context, source *models.DataSource, question Question, origin Origin, row func(columns []transport.Column, row []any) error) (columns []transport.Column, more bool, err error) {
	if source.RowSecurityEnabled {
		return nil, false, rowaccess.Refused("row_scope_not_copied")
	}
	query, err := typed(ctx, source, question)
	if err != nil {
		return nil, false, err
	}
	to, err := d.connection(ctx, source)
	if err != nil {
		return nil, false, err
	}
	sql, args, err := native(source.Engine, query.sql, query.args)
	if err != nil {
		return nil, false, err
	}
	var refused error // by who takes the rows
	count, started := 0, time.Now()
	found, err := d.files.Stream(ctx, to, sql, args, func(found []transport.Column, cells []any) error {
		if count == query.limit {
			more = true

			return nil
		}
		count++
		refused = row(found, cells)

		return refused
	})
	run := ran(query.sql, query.args, nil)
	run.RowCount, run.ExecMS = &count, new(time.Since(started).Milliseconds())
	if refused != nil {
		d.record(ctx, source, run, origin, nil)

		return nil, false, refused
	}
	d.record(ctx, source, run, origin, err)
	if err != nil {
		return nil, false, d.explain(ctx, err)
	}

	return found.Columns, more, nil
}
