package lakes

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/workflow"

	"app/api"
	"app/engine/failure"
	"app/engine/lake"
	"app/engine/transport"
	"app/models"
	"app/services"
	"app/tenant"
)

// Copy does a run. It reads a part of the table at a time, each in a job of its own, and writes
// down in the run where it is. So a server that stops loses one part, and an alert never waits
// for more than that.
type Copy struct {
	RunID int64 `json:"run_id"`
}

func (Copy) WorkflowName() string { return "lakes.copy" }

const (
	partTime    = time.Minute
	pageRows    = 10_000 // by one query
	keylessRows = 1_000_000
	keysEvery   = 7 * 24 * time.Hour
	// A file waits this long after its version is gone, for the queries that were reading it.
	grace = time.Hour
)

// next is what there is to do after a part.
type next string

const (
	readMore next = "read"
	publish  next = "publish"
	nothing  next = "nothing"
)

func (c Copy) Handle(run *workflow.Run) error {
	for part := 1; ; part++ {
		after, err := run.Step(fmt.Sprintf("read %d", part), c.read, workflow.Tries(5),
			workflow.Backoff(10*time.Second, time.Minute, 5*time.Minute), workflow.Timeout(services.ExportJob))
		switch {
		case err != nil || after == nothing:
			return err
		case after == publish:
			return run.Do("publish", c.publish, workflow.Tries(5), workflow.Backoff(10*time.Second, time.Minute, 5*time.Minute), workflow.Timeout(30*time.Minute))
		}
		// The worker takes something else in between.
		if err := run.Sleep(time.Second); err != nil {
			return err
		}
	}
}

// Failed is for what no other try would change.
func (c Copy) Failed(ctx context.Context, _ error) error {
	job, err := c.open(ctx)
	if err != nil || job == nil {
		return err
	}

	return end(job.ctx, job.run, models.LakeFailed, db.Values{"error": cmpOr(job.run.Error, api.InternalUnexpected)})
}

func cmpOr(text *string, otherwise string) string {
	if text != nil && *text != "" {
		return *text
	}

	return otherwise
}

// job is a run with all that it needs.
type job struct {
	ctx    context.Context
	run    *models.LakeRun
	table  *models.LakeTable
	source *models.DataSource // or nil when it may not be copied any more
	engine *lake.Client
}

// open gives nothing when the run is over: somebody cancelled it, or deleted the table.
func (c Copy) open(ctx context.Context) (*job, error) {
	run, err := tenant.Unscoped[models.LakeRun]("a workflow only knows the id, and works in the organization of the row").WhereEq("id", c.RunID).First(ctx)
	if err != nil {
		return nil, ignoreMissing(err)
	}
	if run.Status != models.LakeReading && run.Status != models.LakePublishing {
		return nil, nil
	}
	if ctx, err = within(ctx, run.OrganizationID); err != nil {
		return nil, ignoreMissing(err)
	}
	table, err := tenant.Query[models.LakeTable](ctx).WhereEq("id", run.LakeTableID).First(ctx)
	if err != nil {
		return nil, ignoreMissing(err)
	}
	found := &job{ctx: ctx, run: &run, table: &table, engine: services.From(ctx).Lake}
	source, err := tenant.Query[models.DataSource](ctx).WhereEq("id", run.DataSourceID).WhereEq("row_security_enabled", false).First(ctx)
	if err == nil {
		found.source = &source
	}

	return found, ignoreMissing(err)
}

func ignoreMissing(err error) error {
	if db.IsNotFound(err) {
		return nil
	}

	return err
}

// problem ends a run with a reason that a person can do something about.
type problem string

func (p problem) Error() string { return string(p) }

func (c Copy) read(ctx context.Context) (next, error) {
	j, err := c.open(ctx)
	if err != nil || j == nil {
		return nothing, err
	}
	after, err := j.read()
	if err == nil {
		return after, nil
	}

	return nothing, j.fail(err)
}

// fail ends the run when trying again would be the same, and otherwise gives the error for the
// workflow to try again.
func (j *job) fail(err error) error {
	if reason, ok := errors.AsType[problem](err); ok {
		return end(j.ctx, j.run, models.LakeFailed, db.Values{"error": string(reason)})
	}
	if j.ctx.Err() != nil {
		return err
	}
	// The person sees why it is taking long.
	if _, saveErr := j.running().Update(j.ctx, db.Values{"error": codeOf(err)}); saveErr != nil {
		return errors.Join(err, saveErr)
	}

	return err
}

func (j *job) running() *model.Builder[models.LakeRun] {
	return tenant.Query[models.LakeRun](j.ctx).WhereEq("id", j.run.ID).WhereIn("status", []string{models.LakeReading, models.LakePublishing})
}

func codeOf(err error) string {
	if refused, ok := errors.AsType[*api.Error](err); ok {
		return refused.Code
	}
	if refused, ok := errors.AsType[*failure.Error](err); ok {
		return refused.Code
	}
	if said, ok := errors.AsType[*lake.Failure](err); ok {
		switch said.Code {
		case lake.Memory:
			return api.LakeEngineMemory
		case lake.Off:
			return api.LakeEngineOff
		}

		return api.LakeEngineFailed
	}

	return api.InternalUnexpected
}

func (j *job) read() (next, error) {
	progress := &j.run.Progress.V
	if progress.Ready {
		return publish, nil // a person let it through
	}
	if j.source == nil {
		return nothing, problem(api.LakeNoSource)
	}
	if j.engine == nil {
		return nothing, problem(api.LakeEngineOff)
	}
	if !progress.Planned {
		if err := j.plan(progress); err != nil {
			return nothing, err
		}
		if progress.Ready {
			// Nothing changed since the last time.
			return nothing, end(j.ctx, j.run, models.LakePublished, nil)
		}
	}
	if opens, err := opens(j.ctx, j.source.ID); err != nil {
		return nothing, err
	} else if opens.After(date.Now(j.ctx)) {
		return nothing, j.pause(opens)
	}

	return j.part(progress)
}

// opens is when a database may be read: now, or later.
func opens(ctx context.Context, source int64) (time.Time, error) {
	limits, err := Of(ctx, source)
	if err != nil || limits.Hours == nil {
		return date.Now(ctx), err
	}

	return limits.Hours.V.Opens(date.Now(ctx))
}

// pause gives the place to another run, and goes on from here when the hours come.
func (j *job) pause(until time.Time) error {
	_, err := j.running().Update(j.ctx, db.Values{
		"status": models.LakeWaiting, "ready_at": until, "slot": nil, "reading_source_id": nil, "progress": j.run.Progress,
	})
	if err != nil {
		return err
	}

	return StartWaiting(j.ctx)
}

// plan decides what to read, and until where.
func (j *job) plan(progress *models.LakeProgress) error {
	used, err := j.engine.Size(tenant.Organization(j.ctx).ULID)
	if err != nil {
		return err
	}
	if used >= services.From(j.ctx).Settings.Lake.Space {
		return problem(api.LakeNoSpace)
	}
	now, err := j.described()
	if err != nil {
		return err
	}
	*progress = models.LakeProgress{Planned: true, Columns: slices.Clone(j.table.Columns.V)}
	for i := range progress.Columns {
		column := &progress.Columns[i]
		if field := now[column.Name]; field != nil {
			if kind, ok := lake.TypeOf(j.source.Engine, field.Type); ok {
				column.Native, column.Type = field.Type, kind
			}
		}
	}
	if j.run.Kind == models.LakeKeys {
		progress.Range.KeysOnly = true

		return nil
	}
	if j.table.ChangedColumn == nil {
		return nil
	}

	// What is written from here on is for the next time.
	latest, err := j.latest()
	if err != nil {
		return err
	}
	progress.Until = latest
	if j.run.Kind != models.LakeChanged || j.table.Mark == nil {
		return nil
	}
	if latest == nil {
		progress.Ready = true

		return nil
	}
	progress.Range.Since, progress.Range.Until = new(overlap(progress.Columns, *j.table.ChangedColumn, j.table.Mark.V)), latest

	return nil
}

// overlap reads again a little of what came last time: whoever was writing then may have
// finished after. Two rows that are the same change nothing.
func overlap(columns []lake.Column, name string, mark lake.Mark) lake.Mark {
	if !mark.IsText {
		// It counts rows, seconds or milliseconds.
		back := int64(10_000)
		if mark.Number > 1e12 {
			back = 600_000
		}
		mark.Number -= back

		return mark
	}
	i := slices.IndexFunc(columns, func(column lake.Column) bool { return column.Name == name })
	if i >= 0 && columns[i].Type == lake.Moment {
		return mark.Back(10 * time.Minute)
	}

	// Without a zone, the clocks may have gone back an hour.
	return mark.Back(70 * time.Minute)
}

func (j *job) latest() (*lake.Mark, error) {
	table := j.reading(j.table.Columns.V)
	var found *lake.Mark
	err := services.From(j.ctx).Databases.Extract(j.ctx, j.source, table.Latest(), nil, func(row []any) error {
		if mark, ok := lake.MarkOf(row[0]); ok {
			found = &mark
		}

		return nil
	})

	return found, err
}

// described are the columns that the table has now. The run ends when what it needs is gone.
func (j *job) described() (map[string]*transport.Field, error) {
	columns, err := j.columns(false)
	if errors.Is(err, problem(api.LakeSourceChanged)) {
		// What is remembered may be from before it came back.
		return j.columns(true)
	}

	return columns, err
}

func (j *job) columns(refresh bool) (map[string]*transport.Field, error) {
	table, err := described(j.ctx, j.source, j.table.SourceTable, refresh)
	if refused, ok := errors.AsType[*api.Error](err); ok && refused.Code == api.LakeInvalid {
		return nil, problem(api.LakeSourceChanged)
	}
	if err != nil {
		return nil, err
	}
	columns := map[string]*transport.Field{}
	for i := range table.Columns {
		columns[table.Columns[i].Name] = &table.Columns[i]
	}
	for _, name := range j.needed() {
		if columns[name] == nil {
			return nil, problem(api.LakeSourceChanged)
		}
	}

	return columns, nil
}

func (j *job) needed() []string {
	needed := slices.Clone(j.table.Key.V)
	if j.table.ChangedColumn != nil {
		needed = append(needed, *j.table.ChangedColumn)
	}

	return needed
}

func (j *job) reading(columns []lake.Column) *lake.Table {
	table := &lake.Table{Engine: j.source.Engine, Name: j.table.SourceTable, Columns: columns, Key: j.table.Key.V}
	if j.table.ChangedColumn != nil {
		table.Changed = *j.table.ChangedColumn
	}

	return table
}

// part reads for a minute, and leaves the rows in a file.
func (j *job) part(progress *models.LakeProgress) (next, error) {
	limits := services.From(j.ctx).Settings.Lake
	home := tenant.Organization(j.ctx).ULID
	now, err := j.described()
	if err != nil {
		return nothing, err
	}
	// A column that went away stays in the lake, and is empty in the rows that come from now on.
	there := slices.DeleteFunc(slices.Clone(progress.Columns), func(column lake.Column) bool { return now[column.Name] == nil })
	table := j.reading(there)
	pace, err := Of(j.ctx, j.source.ID)
	if err != nil {
		return nothing, err
	}

	folder := j.engine.Arrivals(home, j.run.ULID)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return nothing, err
	}
	// Another name each time: a server that was thought dead may still be writing the last one.
	name := strings.ToLower(rand.Text()) + ".json.gz"
	file, err := lake.Create(filepath.Join(folder, name), table.Copied(progress.Range), hider(j.ctx))
	if err != nil {
		return nothing, err
	}
	defer file.Discard()

	started := time.Now()
	after, done, err := j.pages(table, progress, file, &lake.Pace{PerSecond: int(pace.RowsPerSecond)})
	if err != nil {
		if _, ok := errors.AsType[problem](err); !ok && j.ctx.Err() == nil {
			// The next try sees the table as it is now.
			if err := services.From(j.ctx).Databases.Remember(j.ctx, j.source); err != nil {
				slog.WarnContext(j.ctx, "The tables of a source could not be read.", "source", j.source.ULID, "error", err)
			}
		}

		return nothing, err
	}
	progress.Seconds += time.Since(started).Seconds()
	switch rows := j.run.RowsRead + file.Rows; {
	case rows > limits.Rows:
		return nothing, problem(api.LakeTooManyRows)
	case !done && progress.Seconds > limits.Time.Seconds():
		return nothing, problem(api.LakeTooLong)
	default:
		j.run.RowsRead = rows
	}
	if file.Rows > 0 {
		if err := file.Done(); err != nil {
			return nothing, err
		}
		progress.Files = append(progress.Files, name)
	}
	if used, err := j.engine.Size(home); err != nil {
		return nothing, err
	} else if used > limits.Space {
		return nothing, problem(api.LakeNoSpace)
	}
	progress.After, progress.Ready = after, done

	// Another server that went on from the same place does not count twice.
	count, err := j.running().WhereEq("rows_read", j.run.RowsRead-file.Rows).Update(j.ctx, db.Values{
		"progress": j.run.Progress, "rows_read": j.run.RowsRead, "error": nil,
	})
	switch {
	case err != nil:
		return nothing, err
	case count == 0:
		return nothing, os.RemoveAll(filepath.Join(folder, name))
	case done:
		return publish, nil
	}

	return readMore, nil
}

// pages reads until there is no more, or the part is large enough.
func (j *job) pages(table *lake.Table, progress *models.LakeProgress, file *lake.File, pace *lake.Pace) (after []lake.Mark, done bool, err error) {
	databases, partRows := services.From(j.ctx).Databases, services.From(j.ctx).Settings.Lake.PartRows
	after = progress.After
	limit, marks := min(pageRows, partRows), table.Marks(progress.Range)
	if marks == 0 {
		limit = keylessRows + 1
	}
	for started := time.Now(); ; {
		query, args := table.Page(progress.Range, after, limit)
		count := 0
		var last []lake.Mark
		err := databases.Extract(j.ctx, j.source, query, args, func(row []any) error {
			count++
			var ok bool
			if last, ok = table.MarksOf(progress.Range, row); !ok {
				return problem(api.LakeNoKey)
			}

			return file.Add(row[marks:])
		})
		if err != nil {
			return nil, false, err
		}
		if marks == 0 {
			if count > keylessRows {
				return nil, false, problem(api.LakeNoKey)
			}

			return nil, true, nil
		}
		if count > 0 {
			after = last
		}
		if count < limit {
			return after, true, nil
		}
		if err := pace.After(j.ctx, count); err != nil {
			return nil, false, err
		}
		if time.Since(started) > partTime || file.Rows >= int64(partRows) {
			return after, false, nil
		}
	}
}

func (c Copy) publish(ctx context.Context) error {
	j, err := c.open(ctx)
	if err != nil || j == nil {
		return err
	}
	if err := j.publish(); err != nil {
		return j.fail(err)
	}

	return nil
}

func (j *job) publish() error {
	if j.engine == nil {
		return problem(api.LakeEngineOff)
	}
	if count, err := j.running().Update(j.ctx, db.Values{"status": models.LakePublishing}); err != nil || count == 0 {
		return err
	}
	home, progress := tenant.Organization(j.ctx).ULID, j.run.Progress.V
	receipt, err := j.engine.Deliver(j.ctx, home, j.delivery(&progress))
	if said, ok := errors.AsType[*lake.Failure](err); ok && !said.Passing() {
		slog.WarnContext(j.ctx, "The lake refused a delivery.", "run", j.run.ULID, "code", said.Code, "message", said.Message)
		switch said.Code {
		case lake.Changed:
			return problem(api.LakeTypesChanged)
		case lake.Memory:
			return problem(api.LakeEngineMemory)
		}

		return problem(api.LakeEngineFailed)
	}
	if err != nil {
		return err
	}
	stored := new(db.NewJSON(*receipt))
	if !receipt.Published {
		return end(j.ctx, j.run, models.LakeHeld, db.Values{"receipt": stored, "error": nil})
	}

	now := date.Now(j.ctx)
	values := db.Values{"rows": receipt.Rows, "bytes": receipt.Bytes, "published_at": now}
	if j.run.Kind != models.LakeKeys {
		values["mark"] = nil
		if progress.Until != nil {
			values["mark"] = db.NewJSON(*progress.Until)
		}
	}
	if j.run.Kind != models.LakeChanged {
		values["keys_checked_at"] = now
	}
	if j.table.ForgetPast {
		if err := j.engine.Tidy(j.ctx, home, lake.Tidying{Grace: int64(grace)}); err != nil {
			return err
		}
		values["forget_past"] = false
	}
	if err := model.Update(j.ctx, j.table, values); err != nil {
		return err
	}
	// What a person did not decide about is older than this now.
	if err := forgetHeld(j.ctx, j.table); err != nil {
		return err
	}
	if err := end(j.ctx, j.run, models.LakePublished, db.Values{"receipt": stored, "error": nil}); err != nil {
		return err
	}

	return j.checkKeys(now)
}

func (j *job) delivery(progress *models.LakeProgress) *lake.Delivery {
	delivery := &lake.Delivery{
		Run: j.run.ULID, Table: j.table.Name, Mode: lake.ModeReplace, Files: progress.Files, Key: j.table.Key.V,
		Checks: j.table.Checks.V, Anyway: j.run.Anyway,
	}
	for _, column := range (&lake.Table{Columns: progress.Columns, Key: j.table.Key.V}).Copied(progress.Range) {
		delivery.Columns = append(delivery.Columns, lake.Field{Name: column.Name, Type: column.Stored()})
	}
	switch j.run.Kind {
	case models.LakeChanged:
		delivery.Mode = lake.ModeUpdate
	case models.LakeKeys:
		delivery.Mode = lake.ModeKeep
	}
	if j.table.ChangedColumn != nil && j.run.Kind != models.LakeKeys {
		delivery.Newest = *j.table.ChangedColumn
	}

	return delivery
}

func forgetHeld(ctx context.Context, table *models.LakeTable) error {
	held, err := tenant.Query[models.LakeRun](ctx).WhereEq("lake_table_id", table.ID).WhereEq("status", models.LakeHeld).Get(ctx)
	if err != nil {
		return err
	}
	for i := range held {
		if err := model.Update(ctx, &held[i], db.Values{"status": models.LakeDiscarded}); err != nil {
			return err
		}
		if err := discard(ctx, &held[i]); err != nil {
			return err
		}
	}

	return nil
}

// checkKeys asks once a week which rows are not there any more: what was deleted does not say
// that it changed.
func (j *job) checkKeys(now time.Time) error {
	if j.run.Kind != models.LakeChanged || j.table.KeysCheckedAt != nil && now.Sub(*j.table.KeysCheckedAt) < keysEvery {
		return nil
	}
	err := db.Transaction(j.ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}

		return add(ctx, j.table, nil, models.LakeKeys)
	})
	if refused, ok := errors.AsType[*api.Error](err); ok && refused.Code == api.LakeRunning {
		return nil // somebody asked for another meanwhile, and the next one does it
	}
	if err != nil {
		return err
	}

	return StartWaiting(j.ctx)
}
