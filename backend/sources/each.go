package sources

import (
	"context"
	"time"

	"app/engine/result"
	"app/engine/transport"
	"app/models"
	"app/rowaccess"
)

// Give takes some rows of an answer. The columns are always the ones of the first call,
// which comes even when there is no row.
type Give func(columns []Column, rows [][]any) error

// AskEach is Ask for an answer that does not fit in memory. It says whether there were more
// rows than the limit. Nothing of it is kept.
func (d *Databases) AskEach(ctx context.Context, source *models.DataSource, question Question, origin Origin, give Give) (more bool, err error) {
	query, err := typed(ctx, source, question)
	if err != nil {
		return false, err
	}

	return d.each(ctx, source, query, origin, give)
}

// ReadEach is Read for an answer that does not fit in memory, as AskEach is.
func (d *Databases) ReadEach(ctx context.Context, source *models.DataSource, origin Origin, write Write, give Give) (more bool, err error) {
	query, err := written(ctx, source, write)
	if err != nil {
		return false, err
	}

	return d.each(ctx, source, query, origin, give)
}

// batch is how many rows are in memory at a time.
const batch = 500

func (d *Databases) each(ctx context.Context, source *models.DataSource, query asked, origin Origin, give Give) (more bool, err error) {
	if source, err = Answering(ctx, source); err != nil {
		return false, err
	}
	to, err := d.connection(ctx, source)
	if err != nil {
		return false, err
	}
	if to.As, err = rowaccess.Role(ctx, source); err != nil {
		return false, err
	}
	sql, args, err := native(source.Engine, query.sql, query.args)
	if err != nil {
		return false, err
	}

	var columns []Column
	var refused error // by who takes the rows, and it is not news about the database
	rows, count := make([][]any, 0, batch), 0
	flush := func(found []transport.Column) error {
		kinds := make([]string, len(found))
		for i, column := range found {
			kinds[i] = column.Type
		}
		types := result.Normalize(source.Engine, kinds, rows)
		if columns == nil {
			columns = make([]Column, len(found))
			for i, column := range found {
				columns[i] = Column{column.Name, types[i]}
			}
		}
		refused = give(columns, rows)
		count += len(rows)
		rows = rows[:0]

		return refused
	}

	started := time.Now()
	found, err := d.files.Stream(ctx, to, sql, args, func(found []transport.Column, row []any) error {
		if count+len(rows) == query.limit {
			more = true

			return nil
		}
		if rows = append(rows, row); len(rows) < batch {
			return nil
		}

		return flush(found)
	})
	if err == nil && (len(rows) > 0 || columns == nil) {
		err = flush(found.Columns)
	}
	run := ran(query.sql, query.args, nil)
	run.RowCount, run.ExecMS = &count, new(time.Since(started).Milliseconds())
	if refused != nil {
		d.record(ctx, source, run, origin, nil)

		return false, refused
	}
	d.record(ctx, source, run, origin, err)
	if err != nil {
		return false, d.explain(ctx, err)
	}

	return more, nil
}
