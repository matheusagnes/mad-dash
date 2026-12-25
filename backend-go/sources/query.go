package sources

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"app/engine/guard"
	"app/engine/params"
	"app/engine/result"
	"app/engine/sqlgen"
	"app/engine/sqltext"
	"app/engine/transport"
	"app/models"
	"app/rowaccess"
	"app/tenant"
)

// Origin is what asked for a query, for the history.
type Origin struct {
	Name                             string // preview, widget, test…
	WidgetID, DashboardID, DatasetID *int64
}

// Question is SQL somebody typed. Its :names take their values from Values, and one
// without a value is null.
type Question struct {
	SQL    string
	Values map[string]any
	Limit  int
}

type Column struct {
	Name string      `json:"name"`
	Type result.Type `json:"type"`
}

type Answer struct {
	Columns   []Column
	Rows      [][]any
	Truncated bool // there were more rows than the limit
	Capped    bool // a cell was too long
	Cached    bool // it was given before
	Took      time.Duration
}

// Ask runs SQL that somebody typed, if it only reads and they may read every row.
func (d *Databases) Ask(ctx context.Context, source *models.DataSource, question Question, origin Origin) (*Answer, error) {
	if err := rowaccess.MustReadAll(ctx, source); err != nil {
		return nil, err
	}
	if err := guard.Validate(question.SQL, source.Engine); err != nil {
		return nil, err
	}
	sql, args, err := params.Bind(question.SQL, source.Engine, question.Values)
	if err != nil {
		return nil, err
	}
	if sql, err = sqltext.Limited(sql, source.Engine, question.Limit); err != nil {
		return nil, err
	}

	return d.answer(ctx, source, sql, args, question.Limit, origin)
}

// Read runs a query that the application wrote. Write gets the rows that the member may
// read, and has to use them. The answer may be given again for as long as keep says.
func (d *Databases) Read(ctx context.Context, source *models.DataSource, origin Origin, keep time.Duration, write func(*sqlgen.RowScope) (*sqlgen.Query, error)) (*Answer, error) {
	rows, err := rowaccess.Scope(ctx, source)
	if err != nil {
		return nil, err
	}
	query, err := write(rows)
	if err != nil {
		return nil, err
	}
	if rows != sqlgen.EveryRow && query.Rows != rows {
		return nil, errors.New("sources: the query was written for other rows than the member may read")
	}
	if err := guard.Validate(query.SQL, source.Engine); err != nil {
		return nil, err
	}
	if keep <= 0 {
		return d.answer(ctx, source, query.SQL, query.Args, query.Limit, origin)
	}

	key, err := keepKey(source, query)
	if err != nil {
		return nil, err
	}
	if answer := again(ctx, key); answer != nil {
		return answer, nil
	}
	answer, err := d.answer(ctx, source, query.SQL, query.Args, query.Limit, origin)
	if err == nil {
		keepAnswer(ctx, key, answer, keep)
	}

	return answer, err
}

func (d *Databases) answer(ctx context.Context, source *models.DataSource, sql string, args []any, limit int, origin Origin) (*Answer, error) {
	found, err := d.run(ctx, source, sql, args, origin)
	if err != nil {
		return nil, d.explain(ctx, err)
	}
	kinds := make([]string, len(found.Columns))
	for i, column := range found.Columns {
		kinds[i] = column.Type
	}
	columns := make([]Column, len(found.Columns))
	for i, kind := range result.Normalize(source.Engine, kinds, found.Rows) {
		columns[i] = Column{found.Columns[i].Name, kind}
	}
	rows, truncated := result.Truncate(found.Rows, limit)
	capped := result.CapCells(rows, d.settings.CellBytes)
	if rows == nil {
		rows = [][]any{}
	}

	return &Answer{Columns: columns, Rows: rows, Truncated: truncated, Capped: capped, Took: found.Took}, nil
}

// run sends SQL with ? for its values, and writes it in the history whatever happens.
func (d *Databases) run(ctx context.Context, source *models.DataSource, sql string, args []any, origin Origin) (*transport.Result, error) {
	to, err := d.connection(ctx, source)
	if err != nil {
		return nil, err
	}
	native, values := sql, args
	if source.Engine == transport.ClickHouse {
		native, values, err = params.ClickHouse(sql, args, nil)
	} else {
		native, err = params.Native(sql, source.Engine, len(args))
	}
	if err != nil {
		return nil, err
	}

	found, err := d.pools.Run(ctx, to, native, values...)
	run := models.QueryRun{SQL: sql, BindingsCount: len(args)}
	if err == nil {
		run.RowCount, run.ExecMS = new(len(found.Rows)), new(found.Took.Milliseconds())
	}
	d.record(ctx, source, run, origin, err)

	return found, err
}

// record writes in the history. Failing to is no reason to refuse an answer that is ready.
func (d *Databases) record(ctx context.Context, source *models.DataSource, run models.QueryRun, origin Origin, failed error) {
	ctx = context.WithoutCancel(ctx) // whoever gave up still ran it
	run.DataSourceID, run.Source, run.Status = source.ID, origin.Name, "ok"
	run.WidgetID, run.DashboardID, run.DatasetID = origin.WidgetID, origin.DashboardID, origin.DatasetID
	if user := tenant.UserID(ctx); user != 0 {
		run.UserID = &user
	}
	if failed != nil {
		// PostgreSQL has no zero byte in its text.
		run.Status, run.Error = "error", new(strings.ToValidUTF8(strings.ReplaceAll(failed.Error(), "\x00", ""), "?"))
	}
	fingerprint, err := rowaccess.Fingerprint(source)
	if err == nil {
		run.SourceFingerprint = &fingerprint
		err = tenant.Create(ctx, &run)
	}
	if err != nil {
		slog.ErrorContext(ctx, "A query is missing from the history.", "error", err)
	}
}
