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
