package transforms

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/workflow"

	"app/api"
	"app/engine/failure"
	"app/engine/lake"
	"app/engine/ordered"
	"app/engine/runner"
	"app/engine/transform"
	"app/engine/transport"
	"app/lakes"
	"app/models"
	"app/services"
	"app/sources"
	"app/tenant"
)

func decode(text string) (any, error) { return ordered.Decode([]byte(text)) }

// Ask leaves a run in the queue: of all the rows, or of the ones that changed when that is enough.
func Ask(ctx context.Context, made *models.Transform, by *int64, whole bool) error {
	kind := models.TransformWhole
	if !whole && made.Mode == models.TransformChanged {
		kind = models.TransformChanged
	}
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}

		return lakes.Queue(ctx, made, by, kind)
	})
	if err != nil {
		return err
	}

	return StartNext(ctx)
}

// Cancel stops a run. The table stays as it was.
func Cancel(ctx context.Context, run *models.TransformRun) error {
	if err := lakes.StopRun(ctx, run); err != nil {
		return err
	}

	return StartNext(ctx)
}

// StartNext begins the run that has waited the longest. An organization makes one table at a time:
// so each one is made of what the ones before it left.
func StartNext(ctx context.Context) error {
	organization := tenant.Organization(ctx).ID
	var next *models.TransformRun
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		busy, err := tenant.Query[models.TransformRun](ctx).WhereEq("working_organization", organization).Exists(ctx)
		if err != nil || busy {
			return err
		}
		if erasing, err := lakes.Erasing(ctx); err != nil || erasing {
			return err // Tick begins it later
		}
		run, err := tenant.Query[models.TransformRun](ctx).WhereEq("status", models.TransformWaiting).OrderBy("id").First(ctx)
		if err != nil {
			return ignoreMissing(err)
		}
		next = &run

		return model.Update(ctx, next, db.Values{
			"status": models.TransformReading, "working_organization": organization, "started_at": date.Now(ctx),
		})
	})
	if err != nil || next == nil {
		return err
	}

	return launch(ctx, next)
}

// launch gives a run to the queue. Doing it again changes nothing while it is there.
func launch(ctx context.Context, run *models.TransformRun) error {
	_, err := workflow.Attribute("organization", tenant.Organization(ctx).ULID).Attribute("run", run.ULID).
		StartOnce(ctx, "transforms."+run.ULID, Make{RunID: run.ID})

	return err
}

// Tick goes on with whatever a server left in the middle.
func Tick(ctx context.Context) error {
	open, err := tenant.Unscoped[models.TransformRun]("each one goes on in its organization").
		WhereIn("status", lakes.OpenRuns).OrderBy("id").Get(ctx)
	if err != nil {
		return err
	}
	var failed []error
	var seen []int64
	for i := range open {
		run := &open[i]
		if run.WorkingOrganization == nil && slices.Contains(seen, run.OrganizationID) {
			continue
		}
		seen = append(seen, run.OrganizationID)
		ctx, err := within(ctx, run.OrganizationID)
		if err == nil && run.WorkingOrganization != nil {
			err = launch(ctx, run)
		} else if err == nil {
			err = StartNext(ctx)
		}
		if ignoreMissing(err) != nil {
			failed = append(failed, err)
		}
	}

	return errors.Join(failed...)
}

// Prune forgets the runs that are too old to matter.
func Prune(ctx context.Context) error {
	_, err := tenant.Unscoped[models.TransformRun]("only by their age").WhereNull("open_transform_id").
		Where("created_at", "<", date.Now(ctx).Add(-services.From(ctx).Settings.HistoryAge)).Delete(ctx)

	return err
}

func ignoreMissing(err error) error {
	if db.IsNotFound(err) {
		return nil
	}

	return err
}

// within is the organization without a person. Whoever wrote the query could read all of its rows,
// and that is asked when they save it.
func within(ctx context.Context, organization int64) (context.Context, error) {
	found, err := model.Query[models.Organization]().WhereEq("id", organization).WhereNull("deleted_at").First(ctx)
	if err != nil {
		return nil, err
	}

	return tenant.WithMembership(ctx, &models.Membership{OrganizationID: found.ID, Organization: &found, Role: models.Admin}), nil
}

// Make does a run: it reads what the query answers, and then changes the table at once.
type Make struct {
	RunID int64 `json:"run_id"`
}

func (Make) WorkflowName() string { return "transforms.make" }

type next string

const (
	publish next = "publish"
	again   next = "again" // all of the rows, because the ones that changed do not fit
	nothing next = "nothing"
)

func (m Make) Handle(run *workflow.Run) error {
	for _, once := range []string{"", " again"} {
		after, err := run.Step("read"+once, m.step((*job).read), tries(services.ExportJob)...)
		if err != nil || after == nothing {
			return err
		}
		if after, err = run.Step("publish"+once, m.step((*job).publish), tries(30*time.Minute)...); err != nil || after != again {
			return err
		}
	}

	return nil
}

func tries(limit time.Duration) []workflow.StepOption {
	return []workflow.StepOption{workflow.Tries(4), workflow.Backoff(10*time.Second, time.Minute, 5*time.Minute), workflow.Timeout(limit)}
}

// Failed is for what no other try would change.
func (m Make) Failed(ctx context.Context, _ error) error {
	j, err := m.open(ctx)
	if err != nil || j == nil {
		return err
	}
	reason := api.InternalUnexpected
	if j.run.Error != nil {
		reason = *j.run.Error
	}

	return j.end(models.TransformFailed, db.Values{"error": reason})
}

type job struct {
	ctx    context.Context
	run    *models.TransformRun
	made   *models.Transform
	source *models.DataSource // or nil when nothing is made of it any more
	table  *models.LakeTable
	seen   models.Inspection
}

// open gives nothing when the run is over: somebody cancelled it, or deleted the table.
func (m Make) open(ctx context.Context) (*job, error) {
	run, err := tenant.Unscoped[models.TransformRun]("a workflow only knows the id, and works in the organization of the row").WhereEq("id", m.RunID).First(ctx)
	if err != nil || run.WorkingOrganization == nil {
		return nil, ignoreMissing(err)
	}
	if ctx, err = within(ctx, run.OrganizationID); err != nil {
		return nil, ignoreMissing(err)
	}
	made, err := tenant.Query[models.Transform](ctx).WhereEq("id", run.TransformID).First(ctx)
	if err != nil {
		return nil, ignoreMissing(err)
	}
	table, err := tenant.Query[models.LakeTable](ctx).WhereEq("id", made.LakeTableID).First(ctx)
	if err != nil {
		return nil, ignoreMissing(err)
	}
	j := &job{ctx: ctx, run: &run, made: &made, table: &table}
	source, err := tenant.Query[models.DataSource](ctx).WhereEq("id", made.DataSourceID).WhereEq("row_security_enabled", false).First(ctx)
	if err == nil {
		j.source = &source
	}

	return j, ignoreMissing(err)
}

func (m Make) step(do func(*job) (next, error)) func(context.Context) (next, error) {
	return func(ctx context.Context) (next, error) {
		j, err := m.open(ctx)
		if err != nil || j == nil {
			return nothing, err
		}
		after, err := do(j)
		if err != nil {
			return nothing, j.fail(err)
		}

		return after, nil
	}
}

// fail ends the run when trying again would be the same, and otherwise gives the error for the
// workflow to try again.
func (j *job) fail(err error) error {
	if j.ctx.Err() != nil {
		return err
	}
	code, said, passing := reasonOf(err)
	if !passing {
		values := db.Values{"error": code, "said": said, "inspection": new(db.NewJSON(j.seen))}
		if failed, ok := errors.AsType[*runner.Failure](err); ok {
			values["output"] = printed(failed.Message, failed.Line, failed.Said)
		}

		return j.end(models.TransformFailed, values)
	}
	// The person sees why it is taking long.
	_, saveErr := j.going().Update(j.ctx, db.Values{"error": code, "said": said})

	return errors.Join(err, saveErr)
}

// reasonOf tells what a person reads of an error, what the database said, and whether trying again
// may work.
func reasonOf(err error) (code string, said *string, passing bool) {
	if problem, ok := errors.AsType[lakes.Problem](err); ok {
		return string(problem), nil, false
	}
	if failed, ok := errors.AsType[*runner.Failure](err); ok {
		return codeOf(failed), nil, failed.Passing()
	}
	if refused, ok := errors.AsType[*failure.Error](err); ok {
		return refused.Code, new(refused.Message), false
	}
	if refused, ok := errors.AsType[*api.Error](err); ok {
		if details, ok := refused.Details.(*ordered.Map); ok {
			if text, ok := details.Get("driverMessage"); ok {
				if text, ok := text.(string); ok {
					said = &text
				}
			}
		}

		return refused.Code, said, refused.Status >= http.StatusInternalServerError && refused.Code != api.QueryTimeout
	}
	if failed, ok := errors.AsType[*lake.Failure](err); ok {
		switch failed.Code {
		case lake.Changed:
			return api.LakeTypesChanged, nil, false
		case lake.Memory:
			return api.LakeEngineMemory, nil, false
		case lake.Off:
			return api.LakeEngineOff, nil, true
		}

		return api.LakeEngineFailed, nil, failed.Passing()
	}

	return api.InternalUnexpected, nil, true
}

func (j *job) going() *model.Builder[models.TransformRun] {
	return tenant.Query[models.TransformRun](j.ctx).WhereEq("id", j.run.ID).WhereNotNull("working_organization")
}

func (j *job) read() (next, error) {
	if j.source == nil {
		return nothing, lakes.Problem(api.TransformNoSource)
	}
	if j.run.Status == models.TransformPublishing {
		return publish, nil // the server stopped between the two
	}
	var question sources.Question
	var err error
	if j.made.Code == nil {
		if question, err = compile(j.ctx, j.source, j.made); err != nil {
			return nothing, err
		}
	}
	found := models.TransformFound{}
	tables, keys, err := j.origins(question.SQL, &found)
	if err != nil {
		return nothing, err
	}
	if found.MadeOf, err = madeOf(j.ctx, j.made, keys); err != nil {
		return nothing, err
	}
	kind := j.run.Kind
	if j.made.Mark == nil || j.made.MadeOf != found.MadeOf || j.table.PublishedAt == nil {
		kind = models.TransformWhole
	}
	if kind == models.TransformChanged {
		if question.SQL, err = transform.Since(question.SQL, j.source.Engine, *j.made.ChangedColumn); err != nil {
			return nothing, err
		}
		if question.Values == nil {
			question.Values = map[string]any{}
		}
		question.Values[transform.SinceParam] = since(j.made).Value()
	}
	question.Limit = int(services.From(j.ctx).Settings.Lake.Rows)

	arrival, err := lakes.Expect(j.ctx, j.source, j.table, j.run.ULID)
	if err != nil {
		return nothing, err
	}
	defer arrival.Discard()
	marked, begun, count := -1, false, int64(0)
	begin := func(columns []transport.Column) error {
		begun = true
		names := make([]string, len(columns))
		for i, column := range columns {
			names[i] = column.Name
		}
		if repeated(names) != "" {
			return lakes.Problem(api.TransformColumnMissing)
		}
		needed := slices.Clone(j.made.Key.V)
		if j.made.ChangedColumn != nil {
			needed = append(needed, *j.made.ChangedColumn)
			marked = slices.Index(names, *j.made.ChangedColumn)
		}
		for _, name := range needed {
			if !slices.Contains(names, name) {
				return lakes.Problem(api.TransformColumnMissing)
			}
		}
		if marked >= 0 {
			// One with decimals is a text, which is in another order.
			if kind, _ := lake.TypeOf(transport.Lake, columns[marked].Type); !slices.Contains(marks, kind) {
				return lakes.Problem(api.TransformColumnMark)
			}
		}

		j.seen.Made = make([]models.InspectedColumn, len(columns))
		for i, column := range columns {
			j.seen.Made[i] = models.InspectedColumn{Name: column.Name, Type: column.Type}
		}

		return arrival.Columns(columns)
	}
	take := func(columns []transport.Column, row []any) error {
		if !begun {
			if err := begin(columns); err != nil {
				return err
			}
		}
		if marked >= 0 {
			if mark, ok := lake.MarkOf(row[marked]); ok && (found.Until == nil || found.Until.Less(mark)) {
				found.Until = &mark
			}
		}
		count++
		for i, cell := range row {
			if cell == nil {
				j.seen.Made[i].Empty++
			}
		}

		return arrival.Add(row)
	}
	var columns []transport.Column
	var more bool
	if j.made.Code != nil {
		columns, err = j.python(take)
	} else {
		columns, more, err = services.From(j.ctx).Databases.Produce(j.ctx, j.source, question, sources.Origin{Name: origin}, take)
	}
	if err == nil && more {
		err = lakes.Problem(api.TransformTooManyRows)
	}
	if err == nil && !begun {
		err = begin(columns)
	}
	if err != nil {
		return nothing, err
	}
	var personal map[string]lake.Personal
	var touches lake.Personal
	if j.made.Code == nil { // the code does not get what is personal
		if personal, touches, err = j.personal(question, tables); err != nil {
			return nothing, err
		}
	}
	if found.Files, err = arrival.Done(personal, touches); err != nil {
		return nothing, err
	}
	found.Columns = arrival.Fields
	changed, err := j.going().WhereEq("status", models.TransformReading).Update(j.ctx, db.Values{
		"status": models.TransformPublishing, "kind": kind, "found": new(db.NewJSON(found)), "rows_read": count, "inspection": new(db.NewJSON(j.seen)), "error": nil, "said": nil,
	})
	if err != nil || changed == 0 {
		return nothing, err
	}

	return publish, nil
}

// marks are the types of a column that tells which rows are new.
var marks = []string{lake.Integer, lake.Bigint, lake.Date, lake.Timestamp, lake.Moment}

// since is where to begin to read again.
func since(made *models.Transform) lake.Mark {
	mark := made.Mark.V
	switch {
	case !mark.IsText:
		mark.Number -= made.Overlap
	case made.Overlap > 0:
		mark = mark.Back(time.Duration(made.Overlap) * time.Hour)
	}

	return mark
}

// origins finds the tables that the query may read, which keys made the codes in them, and the data
// sources that their rows came from.
func (j *job) origins(sql string, found *models.TransformFound) (tables, keys []string, err error) {
	all, err := tenant.Query[models.LakeTable](j.ctx).Get(j.ctx)
	if err != nil {
		return nil, nil, err
	}
	names, from := make([]string, len(all)), map[string][]int64{}
	for i := range all {
		names[i], from[all[i].Name] = all[i].Name, all[i].From()
	}
	if j.made.Code != nil {
		tables = j.made.Reads.V
	} else if tables, err = transform.Mentions(sql, j.source.Engine, names); err != nil {
		return nil, nil, err
	}
	found.Origins = []int64{}
	for _, name := range tables {
		at := slices.Index(names, name)
		if at < 0 {
			return nil, nil, refused("reads", "table", fmt.Sprintf("The lake has no table %q with rows.", name))
		}
		found.Origins = append(found.Origins, from[name]...)
		j.seen.Read = append(j.seen.Read, models.InspectedTable{Name: name, Rows: all[at].Rows})
		if key := all[at].CodedWith; key != nil {
			keys = append(keys, *key)
		}
	}
	slices.Sort(found.Origins)
	found.Origins = slices.Compact(found.Origins)

	return tables, keys, nil
}

// personal tells what the tables say about people. A query that does not work without those columns
// used them, whatever it calls them.
func (j *job) personal(question sources.Question, tables []string) (map[string]lake.Personal, lake.Personal, error) {
	personal, err := lakes.PersonalOf(j.ctx, tables)
	if err != nil || len(personal) == 0 {
		return personal, "", err
	}
	if _, err := columnsOf(sources.WithoutPersonal(j.ctx), j.source, question); err == nil {
		return personal, "", nil
	}
	var kinds []lake.Personal
	for _, kind := range personal {
		kinds = append(kinds, kind)
	}

	return personal, slices.Min(kinds), nil
}

func (j *job) publish() (next, error) {
	if j.run.Status != models.TransformPublishing || j.run.Found == nil {
		return nothing, nil
	}
	found := j.run.Found.V
	delivery := &lake.Delivery{Run: j.run.ULID, Mode: lake.ModeReplace, Columns: found.Columns, Files: found.Files, Key: j.made.Key.V, Checks: []lake.Check{}}
	if j.made.ChangedColumn != nil {
		delivery.Newest = *j.made.ChangedColumn
	}
	if j.run.Kind == models.TransformChanged {
		delivery.Mode = lake.ModeUpdate
	}
	receipt, err := lakes.Put(j.ctx, j.table, delivery, found.Origins)
	if said, ok := errors.AsType[*lake.Failure](err); ok {
		slog.WarnContext(j.ctx, "The lake refused a generated table.", "run", j.run.ULID, "code", said.Code, "message", said.Message)
		if said.Code == lake.Changed && j.run.Kind == models.TransformChanged {
			if err := lakes.Scrap(j.ctx, j.run.ULID); err != nil {
				return nothing, err
			}
			_, err := j.going().Update(j.ctx, db.Values{"status": models.TransformReading, "kind": models.TransformWhole, "found": nil})

			return again, err
		}
	}
	if err != nil {
		return nothing, err
	}
	values := db.Values{"rows": receipt.Rows, "published_at": date.Now(j.ctx), "made_of": found.MadeOf, "updated_at": tenant.SameMoment}
	if mark := found.Until; mark != nil && (j.run.Kind == models.TransformWhole || j.made.Mark == nil || j.made.Mark.V.Less(*mark)) {
		values["mark"] = new(db.NewJSON(*mark))
	} else if mark == nil && j.run.Kind == models.TransformWhole {
		values["mark"] = nil
	}
	if err := model.Update(j.ctx, j.made, values); err != nil {
		return nothing, err
	}

	return nothing, j.end(models.TransformPublished, db.Values{"rows": receipt.Rows, "error": nil, "said": nil})
}

// end finishes the run, if nobody did before, and lets the next one begin.
func (j *job) end(status string, values db.Values) error {
	values["status"], values["finished_at"] = status, date.Now(j.ctx)
	values["found"], values["open_transform_id"], values["working_organization"] = nil, nil, nil
	count, err := j.going().Update(j.ctx, values)
	if err != nil {
		return err
	}
	if count > 0 {
		slog.InfoContext(j.ctx, "A generated table was made, or not.", "run", j.run.ULID, "status", status, "reason", values["error"])
	}
	if err := lakes.Scrap(j.ctx, j.run.ULID); err != nil {
		return err
	}

	return StartNext(j.ctx)
}
