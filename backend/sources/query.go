package sources

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"go.laravel.com/date"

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
	EmbedJTI                         string // of the token that a visitor came with
}

// Clock are the options of a query that somebody typed: what time it is, and the zone where
// the days of the organization begin.
func Clock(ctx context.Context) sqlgen.Options {
	options := sqlgen.Options{Now: date.Now(ctx), Week: tenant.Organization(ctx).Formats().Week()}
	if chosen := tenant.Organization(ctx).Timezone; chosen != nil {
		options.Timezone = *chosen
	}

	return options
}

// Question is SQL somebody typed. Its :names take their values from Values, as
// sqlgen.ResolveParams gives them, and one without a value is null.
type Question struct {
	SQL    string
	Values map[string]any
	// Options tell where the days of a condition begin.
	Options sqlgen.Options
	Limit   int
	// Page, when not nil, reads the answer as a table with more rows than a page.
	Page *Page
}

// Page is a part of a table, or its totals. Columns are the ones that the SQL answers with.
type Page struct {
	sqlgen.Options
	Columns []sqlgen.Listed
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
	At        time.Time // when the database answered
}

// Keep is for how long an answer may be given again. Its zero value is never.
type Keep struct {
	For time.Duration
	// Times, when it is not zero, keeps it for as many times what the question took, and at
	// most For: what is slow is not asked again soon, and what is quick is always new.
	Times int64
	// After leaves aside the answers from before a moment, when somebody cleared them.
	After *time.Time
	// Fresh leaves aside the one that is kept, for somebody who wants the numbers of now.
	Fresh bool
}

// Ask runs SQL that somebody typed, if it only reads and they may read every row.
func (d *Databases) Ask(ctx context.Context, source *models.DataSource, question Question, origin Origin, keep Keep) (*Answer, error) {
	query, err := typed(ctx, source, question)
	if err != nil {
		return nil, err
	}

	return d.give(ctx, source, query, origin, keep)
}

func typed(ctx context.Context, source *models.DataSource, question Question) (query asked, err error) {
	if err := rowaccess.MustReadAll(ctx, source); err != nil {
		return query, err
	}
	question.Options.Rows = sqlgen.EveryRow
	sql, args, err := sqlgen.Bind(question.SQL, source.Engine, question.Values, question.Options)
	if err != nil {
		return query, err
	}
	if page := question.Page; page != nil {
		sql, args, err = sqlgen.List(sql, args, page.Columns, source.Engine, page.Options)
		question.Limit = page.Size()
	} else {
		sql, err = sqltext.Limited(sql, source.Engine, question.Limit)
	}

	return asked{sql: sql, args: args, limit: question.Limit}, err
}

// Read runs a query that the application wrote. Write gets the rows that the member may
// read, and has to use them.
func (d *Databases) Read(ctx context.Context, source *models.DataSource, origin Origin, keep Keep, write Write) (*Answer, error) {
	query, err := written(ctx, source, write)
	if err != nil {
		return nil, err
	}

	return d.give(ctx, source, query, origin, keep)
}

// Write gives a query for the rows that a member may read.
type Write func(*sqlgen.RowScope) (*sqlgen.Query, error)

func written(ctx context.Context, source *models.DataSource, write Write) (asked, error) {
	rows, err := rowaccess.Scope(ctx, source)
	if err != nil {
		return asked{}, err
	}
	query, err := write(rows)
	if err != nil {
		return asked{}, err
	}
	if rows != sqlgen.EveryRow && query.Rows != rows {
		return asked{}, errors.New("sources: the query was written for other rows than the member may read")
	}

	return asked{sql: query.SQL, args: query.Args, limit: query.Limit}, guard.Validate(query.SQL, source.Engine)
}

// asked is a query ready to be sent, with ? for its values.
type asked struct {
	sql   string
	args  []any
	limit int
	// copied: it reads a table made from the source, and not the source.
	copied bool
}

func (d *Databases) give(ctx context.Context, source *models.DataSource, query asked, origin Origin, keep Keep) (*Answer, error) {
	source, err := Answering(ctx, source)
	if err != nil {
		return nil, err
	}
	answer, err := d.kept(ctx, source, query, origin, keep)
	if err != nil {
		return nil, d.explain(ctx, err)
	}

	return answer, nil
}

func (d *Databases) answer(ctx context.Context, source *models.DataSource, query asked, origin Origin) (*Answer, error) {
	engine, run := source.Engine, d.run
	if query.copied {
		engine, run = transport.SQLite, d.runCopy
	}
	found, err := run(ctx, source, query.sql, query.args, origin)
	if err != nil {
		return nil, err
	}
	kinds := make([]string, len(found.Columns))
	for i, column := range found.Columns {
		kinds[i] = column.Type
	}
	columns := make([]Column, len(found.Columns))
	for i, kind := range result.Normalize(engine, kinds, found.Rows) {
		columns[i] = Column{found.Columns[i].Name, kind}
	}
	rows, truncated := result.Truncate(found.Rows, query.limit)
	capped := result.CapCells(rows, d.settings.CellBytes)
	if rows == nil {
		rows = [][]any{}
	}

	return &Answer{Columns: columns, Rows: rows, Truncated: truncated, Capped: capped, Took: found.Took, At: date.Now(ctx)}, nil
}

// run sends SQL with ? for its values, and writes it in the history whatever happens.
func (d *Databases) run(ctx context.Context, source *models.DataSource, sql string, args []any, origin Origin) (*transport.Result, error) {
	found, run, err := d.execute(ctx, source, sql, args)
	if run.SQL != "" {
		d.record(ctx, source, run, origin, err)
	}

	return found, err
}

// execute gives a run without SQL for a question that did not get to the database.
func (d *Databases) execute(ctx context.Context, source *models.DataSource, sql string, args []any) (*transport.Result, models.QueryRun, error) {
	to, err := d.connection(ctx, source)
	if err != nil {
		return nil, models.QueryRun{}, err
	}
	if to.As, err = rowaccess.Role(ctx, source); err != nil {
		return nil, models.QueryRun{}, err
	}
	native, values, err := native(source.Engine, sql, args)
	if err != nil {
		return nil, models.QueryRun{}, err
	}

	started := time.Now()
	found, err := d.pools.Run(ctx, to, native, values...)
	run := ran(sql, args, found)
	if err != nil {
		run.ExecMS = new(time.Since(started).Milliseconds()) // the ones that ran out of time are the slowest
	}

	return found, run, err
}

// native writes the ? marks and their values as the engine wants them.
func native(engine, sql string, args []any) (string, []any, error) {
	if engine == transport.ClickHouse {
		return params.ClickHouse(sql, args, nil)
	}
	native, err := params.Native(sql, engine, len(args))

	return native, args, err
}

// ran is what the history tells of a query. What it found is nil when it failed.
func ran(sql string, args []any, found *transport.Result) models.QueryRun {
	run := models.QueryRun{SQL: sql, BindingsCount: len(args)}
	if found != nil {
		run.RowCount, run.ExecMS = new(len(found.Rows)), new(found.Took.Milliseconds())
	}

	return run
}

// record writes in the history. Failing to is no reason to refuse an answer that is ready.
func (d *Databases) record(ctx context.Context, source *models.DataSource, run models.QueryRun, origin Origin, failed error) {
	ctx = context.WithoutCancel(ctx) // whoever gave up still ran it
	if d.settings.Observe != nil {
		d.settings.Observe(source.Engine, failed != nil, run.ExecMS)
	}
	run.DataSourceID, run.Source, run.Status = source.ID, origin.Name, "ok"
	run.WidgetID, run.DashboardID, run.DatasetID = origin.WidgetID, origin.DashboardID, origin.DatasetID
	if origin.EmbedJTI != "" {
		run.EmbedJTI = &origin.EmbedJTI
	}
	if user := tenant.UserID(ctx); user != 0 {
		run.UserID = &user
	}
	if failed != nil {
		// PostgreSQL has no zero byte in its text.
		run.Status, run.Error = "error", new(strings.ToValidUTF8(strings.ReplaceAll(failed.Error(), "\x00", ""), "?"))
		told := kind(failed)
		run.ErrorCode = &told.code
		if told.hint != "" {
			run.ErrorHint = &told.hint
		}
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
