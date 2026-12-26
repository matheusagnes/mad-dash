package lakes

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"math"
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
		if err == nil && after == publish {
			after, err = run.Step(fmt.Sprintf("publish %d", part), c.publish, workflow.Tries(5),
				workflow.Backoff(10*time.Second, time.Minute, 5*time.Minute), workflow.Timeout(30*time.Minute))
		}
		if err != nil || after == nothing {
			return err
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
	source, err := tenant.Query[models.DataSource](ctx).WhereEq("id", run.DataSourceID).First(ctx)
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
		if err := end(j.ctx, j.run, models.LakeFailed, db.Values{"error": string(reason)}); err != nil {
			return err
		}
		if err := j.stopped(string(reason)); err != nil {
			slog.ErrorContext(j.ctx, "Nobody was told that a copy to the lake stopped.", "run", j.run.ULID, "error", err)
		}

		return nil
	}
	if j.ctx.Err() != nil {
		return err
	}
	if errors.Is(err, transport.ErrExpired) {
		return j.expired()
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
		case lake.Store:
			return api.LakeStoreOff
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
	if j.engine == nil {
		return nothing, problem(api.LakeEngineOff)
	}
	if empty, err := j.emptied(); err != nil {
		return nothing, err
	} else if empty {
		return j.publishEmpty()
	}
	if j.run.Kind == models.LakeBack {
		if err := j.fits(); err != nil {
			return nothing, err
		}

		return j.publishEmpty()
	}
	if j.source == nil {
		return nothing, problem(api.LakeNoSource)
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
	if j.keyChanged() {
		return nothing, j.beginAgain(api.LakeKeyChanged)
	}
	if opens, err := opens(j.ctx, j.source.ID); err != nil {
		return nothing, err
	} else if opens.After(date.Now(j.ctx)) {
		return nothing, j.pause(opens)
	}

	return j.part(progress)
}

// keyChanged is for a run that has codes of two keys, which are not the same for the same value.
func (j *job) keyChanged() bool {
	return hasCodes(j.table) && j.run.Progress.V.Print != hider(j.ctx).Prints()[0]
}

// beginAgain gives the place of the run to another one, which copies everything.
func (j *job) beginAgain(reason string) error {
	if err := end(j.ctx, j.run, models.LakeFailed, db.Values{"error": reason}); err != nil {
		return err
	}

	return j.follow(models.LakeWhole)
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

func (j *job) fits() error {
	used, err := j.engine.Size(tenant.Organization(j.ctx).ULID)
	if err != nil {
		return err
	}
	if used >= services.From(j.ctx).Settings.Lake.Space && j.run.Kind != models.LakeForget {
		return problem(api.LakeNoSpace)
	}

	return nil
}

// plan decides what to read, and until where.
func (j *job) plan(progress *models.LakeProgress) error {
	if err := j.fits(); err != nil {
		return err
	}
	now, err := j.described(structureAge)
	if err != nil {
		return err
	}
	if j.mustDecide() {
		return problem(api.LakeTypesChanged)
	}
	*progress = models.LakeProgress{Planned: true, Print: hider(j.ctx).Prints()[0], Columns: slices.Clone(j.table.Columns.V)}
	for i := range progress.Columns {
		column := &progress.Columns[i]
		if field := now[column.Source()]; field != nil {
			if kind, ok := lake.TypeOf(j.source.Engine, field.Type); ok {
				column.Native, column.Type = field.Type, kind
			}
		}
	}
	if err := j.reads(progress); err != nil {
		return err
	}
	if j.run.Kind == models.LakeKeys {
		progress.Range.KeysOnly = true
		progress.Range.Dated = lake.KeyIsFree(j.source.Engine) && j.table.ChangedColumn != nil

		return nil
	}
	if j.run.Account != nil {
		progress.Range.Only = &lake.Owner{Column: AccountColumn, Value: *j.run.Account}

		return nil
	}
	if j.run.Period != nil {
		within := j.run.Period.V
		if column := columnOf(j.table, within.Column); column == nil || now[column.Source()] == nil {
			return problem(api.LakeSourceChanged)
		}
		progress.Range.Within = &within

		return nil
	}
	if j.table.ChangedColumn == nil {
		return nil
	}

	// What is written from here on is for the next time.
	latest, err := j.latest()
	if err != nil {
		j.look(err)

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

// structureAge is how old what is remembered of a source may be when a copy begins. Without a limit
// nobody would hear of a new column, because nothing fails.
const structureAge = 24 * time.Hour

func sourceGone(err error) bool {
	return errors.Is(err, problem(api.LakeSourceChanged)) || errors.Is(err, problem(api.LakeTableGone))
}

// described are the columns that the table has now. The run ends when what it needs is gone.
func (j *job) described(oldest time.Duration) (map[string]*transport.Field, error) {
	columns, err := j.columns(oldest)
	if sourceGone(err) {
		// What is remembered may be from before it came back.
		return j.columns(0)
	}

	return columns, err
}

// look is for after a reading that failed: the next try sees the table as it is now.
func (j *job) look(failure error) {
	if _, ok := errors.AsType[problem](failure); ok || j.ctx.Err() != nil {
		return
	}
	if err := services.From(j.ctx).Databases.Remember(j.ctx, j.source); err != nil {
		slog.WarnContext(j.ctx, "The tables of a source could not be read.", "source", j.source.ULID, "error", err)
	}
}

func (j *job) columns(oldest time.Duration) (map[string]*transport.Field, error) {
	table, err := described(j.ctx, j.source, j.table.SourceTable, oldest)
	if refused, ok := errors.AsType[*api.Error](err); ok && refused.Code == api.LakeInvalid {
		return nil, problem(api.LakeTableGone)
	}
	if err != nil {
		return nil, err
	}
	columns := map[string]*transport.Field{}
	for i := range table.Columns {
		columns[table.Columns[i].Name] = &table.Columns[i]
	}
	if err := j.notice(columns); err != nil {
		return nil, err
	}
	for _, name := range j.needed() {
		if columns[name] == nil {
			return nil, problem(api.LakeSourceChanged)
		}
	}

	return columns, nil
}

// needed are the columns that there is no copy without, by their names in the source. One that is
// not there any more would be empty in the lake, and nobody chose that.
func (j *job) needed() []string {
	var names []string
	for _, column := range j.table.Columns.V {
		if j.table.Needs(column.Name) || column.Treatment != lake.LeaveOut && !column.Gone && !j.takesAway() {
			names = append(names, column.Source())
		}
	}

	return names
}

func (j *job) reading(columns []lake.Column) *lake.Table {
	table := &lake.Table{Engine: j.source.Engine, Name: j.table.SourceTable, Columns: columns, Key: j.table.Key.V, Reading: j.run.Progress.V.Reading}
	if j.table.ChangedColumn != nil {
		table.Changed = *j.table.ChangedColumn
	}

	return table
}

// part reads for a minute, and leaves the rows in a file.
func (j *job) part(progress *models.LakeProgress) (next, error) {
	limits := services.From(j.ctx).Settings.Lake
	home := tenant.Organization(j.ctx).ULID
	now, err := j.described(math.MaxInt64)
	if err != nil {
		return nothing, err
	}
	// The ones that are not there are empty in the rows that come from now on, as somebody chose.
	there := slices.DeleteFunc(slices.Clone(progress.Columns), func(column lake.Column) bool { return now[column.Source()] == nil })
	table := j.reading(there)
	pace, err := Of(j.ctx, j.source.ID)
	if err != nil {
		return nothing, err
	}

	hide, err := hiderOf(j.ctx, j.source, j.table)
	if err != nil {
		return nothing, err
	}
	folder := j.engine.Arrivals(home, j.name())
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return nothing, err
	}
	// Another name each time: a server that was thought dead may still be writing the last one.
	name := strings.ToLower(rand.Text()) + ".json.gz"
	file, err := lake.Create(filepath.Join(folder, name), table.Copied(progress.Range), hide)
	if err != nil {
		return nothing, err
	}
	defer file.Discard()

	started := time.Now()
	read := j.pages
	switch {
	case progress.Missing > 0:
		read = j.missing
	case transport.Keeps(j.source.Engine):
		read = j.kept
	}
	at, done, err := read(table, *progress, file, &lake.Pace{PerSecond: int(pace.RowsPerSecond)})
	if err != nil {
		j.look(err)

		return nothing, err
	}
	*progress = at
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
	} else if used > limits.Space && j.run.Kind != models.LakeForget {
		return nothing, problem(api.LakeNoSpace)
	}
	progress.Ready = done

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
func (j *job) pages(table *lake.Table, at models.LakeProgress, file *lake.File, pace *lake.Pace) (_ models.LakeProgress, done bool, err error) {
	databases, partRows := services.From(j.ctx).Databases, services.From(j.ctx).Settings.Lake.PartRows
	limit, marks := min(pageRows, partRows), table.Marks(at.Range)
	if marks == 0 {
		limit = keylessRows + 1
	}
	for started := time.Now(); ; {
		query, args := table.Page(at.Range, at.Walk.After, limit)
		count := 0
		var last []lake.Mark
		err := databases.Extract(j.ctx, j.source, query, args, func(row []any) error {
			if count++; count > limit+keylessRows {
				return problem(api.LakeTooAlike)
			}
			var ok bool
			if last, ok = table.MarksOf(at.Range, row); !ok {
				return problem(api.LakeNoKey)
			}

			return file.Add(row[marks:])
		})
		if err != nil {
			return at, false, err
		}
		if marks == 0 {
			if count > keylessRows {
				return at, false, problem(api.LakeNoKey)
			}

			return at, true, nil
		}
		if count > 0 && !at.Walk.To(last) {
			return at, false, problem(api.LakeOutOfOrder)
		}
		if count < limit {
			return at, true, nil
		}
		if err := pace.After(j.ctx, count); err != nil {
			return at, false, err
		}
		if time.Since(started) > partTime || file.Rows >= int64(partRows) {
			return at, false, nil
		}
	}
}

const (
	missingRows = 500  // by one query, which says the key of each one
	mostValues  = 2000 // SQL Server takes no more than 2100 parameters
)

// missing brings the rows of the keys that the lake did not have.
func (j *job) missing(table *lake.Table, at models.LakeProgress, file *lake.File, pace *lake.Pace) (_ models.LakeProgress, done bool, err error) {
	keys, err := lake.OpenMissing(filepath.Join(j.engine.Arrivals(tenant.Organization(j.ctx).ULID, j.name()), lake.MissingFile), table)
	if err != nil {
		return at, false, err
	}
	defer keys.Close()
	if err := keys.Skip(at.Fetched); err != nil {
		return at, false, err
	}
	databases, partRows := services.From(j.ctx).Databases, services.From(j.ctx).Settings.Lake.PartRows
	for started := time.Now(); ; {
		some, err := keys.Next(min(missingRows, partRows, mostValues/len(table.Key)))
		if err != nil || len(some) == 0 {
			return at, true, err
		}
		query, args := table.Rows(some)
		if err := databases.Extract(j.ctx, j.source, query, args, file.Add); err != nil {
			return at, false, err
		}
		at.Fetched += len(some)
		if err := pace.After(j.ctx, len(some)); err != nil {
			return at, false, err
		}
		if time.Since(started) > partTime || file.Rows >= int64(partRows) {
			return at, false, nil
		}
	}
}

// name is the one of the delivery. A run of the keys may make two.
func (j *job) name() string {
	if j.run.Progress.V.Missing > 0 {
		return j.run.ULID + rowsOfKeys
	}

	return j.run.ULID
}

const rowsOfKeys = "-rows"

func discardFiles(engine *lake.Client, home, run string) error {
	return errors.Join(engine.Discard(home, run), engine.Discard(home, run+rowsOfKeys))
}

func (c Copy) publish(ctx context.Context) (next, error) {
	j, err := c.open(ctx)
	if err != nil || j == nil {
		return nothing, err
	}
	after, err := j.publish()
	if err != nil {
		return nothing, j.fail(err)
	}

	return after, nil
}

func (j *job) publish() (next, error) {
	if j.engine == nil {
		return nothing, problem(api.LakeEngineOff)
	}
	if j.keyChanged() {
		return nothing, j.beginAgain(api.LakeKeyChanged)
	}
	if count, err := j.running().Update(j.ctx, db.Values{"status": models.LakePublishing}); err != nil || count == 0 {
		return nothing, err
	}
	home, progress := tenant.Organization(j.ctx).ULID, j.run.Progress.V
	delivery := j.delivery(&progress)
	receipt, err := j.engine.Deliver(j.ctx, home, delivery)
	if said, ok := errors.AsType[*lake.Failure](err); ok && !said.Passing() {
		slog.WarnContext(j.ctx, "The lake refused a delivery.", "run", j.run.ULID, "code", said.Code, "message", said.Message)
		switch said.Code {
		case lake.Lost:
			if j.run.Kind == models.LakeWhole && j.run.Account == nil {
				return nothing, problem(api.LakeFilesLost)
			}

			return nothing, j.beginAgain(api.LakeFilesLost)
		case lake.Changed:
			return nothing, problem(api.LakeTypesChanged)
		case lake.Memory:
			return nothing, problem(api.LakeEngineMemory)
		case lake.Repeated:
			return nothing, problem(api.LakeKeyRepeated)
		case lake.Gone:
			return nothing, problem(api.LakeVersionGone)
		}

		return nothing, problem(api.LakeEngineFailed)
	}
	if err != nil {
		return nothing, err
	}
	if progress.Missing > 0 {
		receipt.Missing = progress.Missing
	}
	stored := new(db.NewJSON(*receipt))
	if !receipt.Published {
		return nothing, end(j.ctx, j.run, models.LakeHeld, db.Values{"receipt": stored, "error": nil})
	}
	if receipt.Missing > 0 && progress.Missing == 0 && !j.coded() && !j.keeps() {
		return readMore, j.fetch(receipt.Missing)
	}

	if j.run.Kind == models.LakeBack {
		return nothing, j.wentBack(receipt)
	}

	now, isPart := date.Now(j.ctx), j.run.Account != nil || j.run.Period != nil
	values := db.Values{"rows": receipt.Rows, "bytes": receipt.Bytes, "published_at": now}
	if delivery.Mode == lake.ModeReplace && !isPart {
		values["coded_with"] = nil
		if hasCodes(j.table) {
			values["coded_with"] = progress.Print
		}
	}
	if j.run.Kind != models.LakeKeys {
		values["fields"] = db.NewJSON(j.fields(delivery))
	}
	if j.run.Kind != models.LakeKeys && !isPart {
		values["mark"] = nil
		if progress.Until != nil {
			values["mark"] = db.NewJSON(*progress.Until)
		}
	}
	if j.run.Kind != models.LakeChanged && !isPart {
		values["keys_checked_at"] = now
	}
	if j.run.Kind == models.LakeWhole {
		values["kept"] = nil
	}
	if !j.takesAway() {
		values["told"] = nil
	}
	if j.table.ForgetPast || j.run.Kind == models.LakeForget {
		made, err := retire(j.ctx, j.engine, []int64{j.table.DataSourceID}, nil)
		if err != nil {
			return nothing, err
		}
		if err := j.engine.Tidy(j.ctx, home, lake.Tidying{Grace: int64(grace)}); err != nil {
			return nothing, err
		}
		if err := pastGone(j.ctx); err != nil {
			return nothing, err
		}
		if err := remake(j.ctx, made); err != nil {
			return nothing, err
		}
		// The other accounts may still have what the table must forget.
		values["forget_past"] = j.table.ForgetPast && isPart
	}
	if err := model.Update(j.ctx, j.table, values); err != nil {
		return nothing, err
	}
	// What a person did not decide about is older than this now.
	if err := forgetHeld(j.ctx, j.table); err != nil {
		return nothing, err
	}
	if err := end(j.ctx, j.run, models.LakePublished, db.Values{"receipt": stored, "fields": j.table.Fields, "error": nil}); err != nil {
		return nothing, err
	}
	tell(j.ctx)
	switch {
	case receipt.Missing > 0 && progress.Missing == 0:
		return nothing, j.follow(models.LakeWhole)
	case j.run.Kind == models.LakeChanged && (j.table.KeysCheckedAt == nil || now.Sub(*j.table.KeysCheckedAt) >= keysEvery):
		return nothing, j.follow(models.LakeKeys)
	}

	return nothing, nil
}

// fields are the columns of the table after a delivery. Only a whole one takes any away.
func (j *job) fields(delivery *lake.Delivery) []lake.Field {
	if delivery.Mode == lake.ModeReplace && len(delivery.Of) == 0 || j.table.Fields == nil {
		return delivery.Columns
	}
	fields := slices.Clone(j.table.Fields.V)
	for _, field := range delivery.Columns {
		if i := slices.IndexFunc(fields, func(had lake.Field) bool { return had.Name == field.Name }); i >= 0 {
			if fields[i].From != field.From || fields[i].As != field.As {
				field.From = "" // the rows that stay came from somewhere else
			}
			fields[i] = field
		} else {
			fields = append(fields, field)
		}
	}

	return fields
}

// coded tells whether the keys of the lake are codes, by which the database finds nothing.
func (j *job) coded() bool {
	return slices.ContainsFunc(j.table.Columns.V, func(column lake.Column) bool {
		return column.Treatment != lake.Keep && slices.Contains(j.table.Key.V, column.Name)
	})
}

// fetch goes on with the rows that are in the database and not in the lake: the ones that were
// written without a date of change, or by somebody who took long to finish.
func (j *job) fetch(missing int64) error {
	progress := &j.run.Progress.V
	*progress = models.LakeProgress{Planned: true, Print: progress.Print, Columns: progress.Columns, Seconds: progress.Seconds, Missing: missing}
	_, err := j.running().Update(j.ctx, db.Values{"status": models.LakeReading, "progress": j.run.Progress, "error": nil})

	return err
}

func field(column lake.Column) lake.Field {
	field := lake.Field{Name: column.Name, Type: column.Stored(), From: column.Source(), As: column.Treatment}
	if column.Treatment == lake.Keep {
		field.Open = column.Personal
	}

	return field
}

func (j *job) delivery(progress *models.LakeProgress) *lake.Delivery {
	if j.run.Version != nil {
		return &lake.Delivery{Run: j.name(), Table: j.table.Name, Mode: lake.ModeBack, Version: j.run.Version.V.Run}
	}
	delivery := &lake.Delivery{
		Run: j.name(), Table: j.table.Name, Mode: lake.ModeReplace, Files: progress.Files, Key: j.table.Key.V,
		Checks: j.table.Checks.V, Anyway: j.run.Anyway, Strict: progress.Strict,
	}
	of := &lake.Table{Columns: progress.Columns, Key: j.table.Key.V}
	if j.table.ChangedColumn != nil {
		of.Changed = *j.table.ChangedColumn
	}
	for _, column := range of.Copied(progress.Range) {
		delivery.Columns = append(delivery.Columns, field(column))
	}
	switch j.run.Kind {
	case models.LakeChanged:
		delivery.Mode = lake.ModeUpdate
	case models.LakeKeys:
		delivery.Mode, delivery.Missing = lake.ModeKeep, j.run.ULID+rowsOfKeys
		if progress.Missing > 0 {
			delivery.Mode, delivery.Missing = lake.ModeUpdate, ""
		}
	}
	if j.run.Period != nil {
		delivery.Mode, delivery.Period = lake.ModeWindow, &j.run.Period.V
	}
	if j.run.Account != nil {
		delivery.Of = map[string]string{AccountColumn: *j.run.Account}
	}
	// Nobody would want to keep them because there are many.
	delivery.Anyway = delivery.Anyway || j.run.Kind == models.LakeForget
	if j.table.ChangedColumn != nil && (delivery.Mode != lake.ModeKeep || progress.Range.Dated) {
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

// follow asks for another run of the table after this one. The keys are looked at once a week:
// what was deleted does not say that it changed, and neither does what has no date.
func (j *job) follow(kind string) error {
	err := db.Transaction(j.ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}

		return add(ctx, j.table, nil, kind)
	})
	if refused, ok := errors.AsType[*api.Error](err); ok && refused.Code == api.LakeRunning {
		return nil // somebody asked for another meanwhile, and the next one does it
	}
	if err != nil {
		return err
	}

	return StartWaiting(j.ctx)
}
