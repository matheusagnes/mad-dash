package sources

import (
	"context"
	"errors"
	"time"

	"app/engine/transport"
	"app/models"
	"app/rowaccess"
)

// Extract gives each row of a query that package lake wrote, as the database sent it. The run
// of the copy is its history: a large table takes thousands of these.
func (d *Databases) Extract(ctx context.Context, source *models.DataSource, sql string, args []any, row func(row []any) error) error {
	to, sql, args, err := d.toCopy(ctx, source, sql, args)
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

// toCopy is where a query of a copy goes, and how it is written there.
func (d *Databases) toCopy(ctx context.Context, source *models.DataSource, sql string, args []any) (transport.Source, string, []any, error) {
	if source.RowSecurityEnabled {
		return transport.Source{}, "", nil, rowaccess.Refused("row_scope_not_copied")
	}
	to, err := d.connection(ctx, source)
	if err != nil {
		return to, "", nil, err
	}
	sql, args, err = native(source.Engine, sql, args)

	return to, sql, args, err
}

// Keep begins a query of a copy in a database that keeps the answer, and Part reads some of it.
// The name is of this query only, and most is how many bytes the database may charge for.
func (d *Databases) Keep(ctx context.Context, source *models.DataSource, sql string, args []any, name string, most int64) (transport.Kept, error) {
	to, sql, args, err := d.toCopy(ctx, source, sql, args)
	if err != nil {
		return transport.Kept{}, err
	}
	to.MaxBytes = most
	kept, err := d.files.Keep(ctx, to, sql, args, name)
	if err != nil {
		return kept, d.explain(ctx, err)
	}

	return kept, nil
}

func (d *Databases) Part(ctx context.Context, source *models.DataSource, kept transport.Kept, row func(row []any) error) (next transport.Kept, more bool, err error) {
	to, _, _, err := d.toCopy(ctx, source, "", nil)
	if err != nil {
		return kept, false, err
	}
	var refused error // by who takes the rows
	started := time.Now()
	next, more, err = d.files.Part(ctx, to, kept, func(_ []transport.Column, cells []any) error {
		refused = row(cells)

		return refused
	})
	if refused != nil {
		return kept, false, refused
	}
	if d.settings.Observe != nil {
		d.settings.Observe(source.Engine, err != nil, new(time.Since(started).Milliseconds()))
	}
	if err != nil && !errors.Is(err, transport.ErrExpired) {
		err = d.explain(ctx, err)
	}

	return next, more, err
}

// Charge is about how many bytes a database would charge for, and how many it may in one query.
// Only BigQuery does it by them, and the others are zero.
func (d *Databases) Charge(ctx context.Context, source *models.DataSource, sql string, args []any) (bytes, most int64, err error) {
	if source.Engine != transport.BigQuery {
		return 0, 0, nil
	}
	to, sql, args, err := d.toCopy(ctx, source, sql, args)
	if err != nil {
		return 0, 0, err
	}
	found, err := d.files.Explain(ctx, to, sql, args...)
	if err != nil {
		return 0, 0, d.explain(ctx, err)
	}
	bytes, _ = found.Rows[0][0].(int64)

	return bytes, to.MaxBytes, nil
}

// Peek gives some rows of a table, from a database that charges for reading all of it when a query
// asks for a few.
func (d *Databases) Peek(ctx context.Context, source *models.DataSource, table string, columns []string, rows int) ([][]any, error) {
	to, _, _, err := d.toCopy(ctx, source, "", nil)
	if err != nil {
		return nil, err
	}
	found, err := d.files.Peek(ctx, to, table, columns, rows)
	if err != nil {
		return nil, d.explain(ctx, err)
	}

	return found, nil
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
