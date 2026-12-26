package connectors

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/workflow"

	"app/api"
	"app/engine/connector"
	"app/lakes"
	"app/mails"
	"app/models"
	"app/services"
	"app/tenant"
	"app/uploads"
)

// Sync does a run. Each part is read and delivered in a job of its own, and only then does the
// run remember that it is done. A server that stops in the middle does that part again, which
// changes nothing: a delivery always replaces what it brings.
type Sync struct {
	RunID int64 `json:"run_id"`
}

func (Sync) WorkflowName() string { return "connectors.sync" }

func (s Sync) Handle(run *workflow.Run) error {
	for part := 1; ; part++ {
		more, err := run.Step(fmt.Sprintf("part %d", part), s.part, workflow.Tries(5),
			workflow.Backoff(10*time.Second, time.Minute, 5*time.Minute), workflow.Timeout(services.ExportJob))
		if err != nil || !more {
			return err
		}
	}
}

// Failed is for what no other try would change.
func (s Sync) Failed(ctx context.Context, _ error) error {
	j, err := s.open(ctx)
	if err != nil || j == nil {
		return err
	}
	code := api.InternalUnexpected
	if j.run.Error != nil {
		code = *j.run.Error
	}

	return end(j.ctx, j.run, models.RunFailed, db.Values{"error": code})
}

// reached tells the tests where a reading is.
var reached = func(string) {}

// job is a run with all that it needs.
type job struct {
	ctx        context.Context
	run        *models.ConnectorRun
	table      *models.ConnectorTable
	account    *models.ConnectorAccount
	connection *models.ConnectorConnection
	source     *models.DataSource // or nil while it is in the trash
}

// open gives nothing when the run is over: somebody cancelled it, or deleted the account.
func (s Sync) open(ctx context.Context) (*job, error) {
	run, err := tenant.Unscoped[models.ConnectorRun]("a workflow only knows the id, and works in the organization of the row").WhereEq("id", s.RunID).First(ctx)
	if err != nil {
		return nil, ignoreMissing(err)
	}
	if run.Status != models.RunReading {
		return nil, nil
	}
	if ctx, err = within(ctx, run.OrganizationID); err != nil {
		return nil, ignoreMissing(err)
	}
	table, err := tenant.Query[models.ConnectorTable](ctx).WhereEq("id", run.ConnectorTableID).First(ctx)
	if err != nil {
		return nil, ignoreMissing(err)
	}
	account, err := tenant.Query[models.ConnectorAccount](ctx).WhereEq("id", table.ConnectorAccountID).First(ctx)
	if err != nil {
		return nil, ignoreMissing(err)
	}
	connection, err := tenant.Query[models.ConnectorConnection](ctx).WhereEq("id", account.ConnectorConnectionID).First(ctx)
	if err != nil {
		return nil, ignoreMissing(err)
	}
	j := &job{ctx: ctx, run: &run, table: &table, account: &account, connection: &connection}
	source, err := tenant.Query[models.DataSource](ctx).WhereEq("id", account.DataSourceID).First(ctx)
	if err == nil {
		j.source = &source
	}

	return j, ignoreMissing(err)
}

func ignoreMissing(err error) error {
	if db.IsNotFound(err) {
		return nil
	}

	return err
}

func (s Sync) part(ctx context.Context) (more bool, err error) {
	j, err := s.open(ctx)
	if err != nil || j == nil {
		return false, err
	}
	if more, err = j.part(); err != nil {
		return false, j.fail(err)
	}

	return more, nil
}

// errOver is for a run that somebody ended while it was reading.
var errOver = errors.New("connectors: the run is over")

// mostTries is how many times a part is tried again when the service is busy or out.
const mostTries = 8

// fail ends the run when trying again would be the same. When the service asks to wait, the run
// gives its place to another one and goes on from where it was. Any other error is for the
// workflow to try again.
func (j *job) fail(err error) error {
	if errors.Is(err, errOver) {
		return nil
	}
	code, reason := codeOf(err)
	if errors.Is(err, uploads.ErrNoSpace) {
		code = api.ConnectorNoSpace
	} else if said, ok := errors.AsType[*connector.Failure](err); ok {
		progress := &j.run.Progress.V
		if said.Passing() && progress.Tries < mostTries {
			progress.Tries++
			wait := max(said.After, min(time.Duration(1<<(progress.Tries-1))*time.Minute, time.Hour))
			_, err := j.reading().Update(j.ctx, db.Values{
				"status": models.RunWaiting, "ready_at": date.Now(j.ctx).Add(wait), "slot": nil, "progress": j.run.Progress, "error": code, "error_reason": nullable(reason),
			})
			if err != nil {
				return err
			}

			return StartWaiting(j.ctx)
		}
		if err := problem(j.ctx, j.connection, said); err != nil {
			return err
		}
	} else if refused, ok := errors.AsType[*api.Error](err); !ok || refused.Status >= 500 {
		if j.ctx.Err() == nil {
			// The person sees why it is taking long.
			if _, saveErr := j.reading().Update(j.ctx, db.Values{"error": code}); saveErr != nil {
				return errors.Join(err, saveErr)
			}
		}

		return err
	}

	if err := end(j.ctx, j.run, models.RunFailed, db.Values{"error": code, "error_reason": nullable(reason)}); err != nil {
		return err
	}
	// Who asked for it sees it, and a credential that ended has a message of its own.
	if j.run.Kind != models.RunScheduled || connector.Is(err, connector.Unauthorized) {
		return nil
	}

	return j.tell(code)
}

// tell writes once to who connected an account, and to the administrators, that it is not being read. Its
// tables are read together, so one message is about all of them.
func (j *job) tell(code string) error {
	now := date.Now(j.ctx)
	mine := func() *model.Builder[models.ConnectorTable] {
		return tenant.Query[models.ConnectorTable](j.ctx).WhereEq("connector_account_id", j.account.ID)
	}
	count, err := mine().WhereEq("id", j.table.ID).WhereNull("told_at").Update(j.ctx, db.Values{"told_at": now})
	if err != nil || count == 0 {
		return err
	}
	told, err := mine().Where("id", "<>", j.table.ID).Where("told_at", ">", now.Add(-time.Duration(j.account.EveryHours)*time.Hour)).Exists(j.ctx)
	if err != nil || told {
		return err
	}

	return toPeople(j.ctx, j.account.CreatedBy, func(brand mails.Brand, user *models.User) error {
		return mails.ReadingStopped(j.ctx, brand, user, tenant.Organization(j.ctx).Name, j.account.Name, code == api.ConnectorColumns || code == api.ConnectorValues, services.From(j.ctx).Settings.StudioURL)
	})
}

func (j *job) reading() *model.Builder[models.ConnectorRun] {
	return tenant.Query[models.ConnectorRun](j.ctx).WhereEq("id", j.run.ID).WhereEq("status", models.RunReading)
}

func (j *job) part() (more bool, err error) {
	if j.source == nil {
		return false, api.Fail(http.StatusConflict, api.ConnectorNoSource, "The data source is in the trash.")
	}
	if j.connection.Status == models.ConnectionReconnect {
		return false, &connector.Failure{Code: connector.Unauthorized}
	}
	service, err := Of(j.connection.Connector)
	if err != nil {
		return false, err
	}
	tables, err := connector.Tables(service, engineOf(j.account))
	if err != nil {
		return false, err
	}
	at := slices.IndexFunc(tables, func(t connector.Table) bool { return t.Name == j.table.Stream })
	if at < 0 {
		return false, &connector.Failure{Code: connector.Missing, Reason: "table"}
	}
	table := &tables[at]
	if table.Here {
		return false, j.here(service, table)
	}
	_, session, err := open(j.ctx, j.connection, j.account.Reference)
	if err != nil {
		return false, err
	}
	progress := &j.run.Progress.V
	if !progress.Planned {
		j.plan(table, progress)
		if err := j.keep(0); err != nil {
			return false, err
		}
		reached("planned")
	}

	request := &connector.Request{
		Account: engineOf(j.account), Table: table, Columns: columnsRead(service, table, j.table.Personal.V),
		Page: progress.Page, Now: date.Now(j.ctx).In(engineOf(j.account).Zone()),
	}
	if j.table.Version != nil && j.run.Kind != models.RunAgain {
		request.Version = *j.table.Version
	}
	delivery := j.delivery(service, table, request.Columns)
	switch table.Mode {
	case connector.Window:
		request.Since, request.Until = progress.At, progress.At.AddDate(0, 0, max(1, table.Part))
		if request.Until.After(progress.Until) {
			request.Until = progress.Until
		}
		delivery.Mode = uploads.WindowRows
		delivery.Period = &uploads.Period{Column: table.Date, From: connector.Day(request.Since), To: connector.Day(request.Until)}
	case connector.Daily:
		today := dayOf(request.Now)
		request.Since, request.Until = today, today.AddDate(0, 0, 1)
		delivery.Mode = uploads.WindowRows
		delivery.Period = &uploads.Period{Column: table.Date, From: connector.Day(today), To: connector.Day(request.Until)}
	case connector.Changed:
		request.Since, request.Until = progress.From, progress.Until
		delivery.Mode = uploads.UpdateRows
		delivery.Columns = append(delivery.Columns, uploads.Field{Name: connector.ReadAt, Type: stored[connector.Moment]})
	}

	if table.Settles > 0 {
		delivery.Columns = append(delivery.Columns, uploads.Field{Name: connector.IsComplete, Type: stored[connector.Boolean]})
	}

	next, receipt, err := j.deliver(service, session, request, delivery)
	if err != nil {
		return false, err
	}
	reached("delivered")

	progress.Parts++
	progress.Tries, progress.Page, progress.At = 0, next.Page, request.Until
	if receipt.Arrived > 0 {
		see(progress, next)
	}
	for _, note := range next.Notes {
		if !slices.Contains(progress.Notes, note) {
			progress.Notes = append(progress.Notes, note)
		}
	}
	if err := j.keep(receipt.Arrived); err != nil {
		return false, err
	}
	reached("kept")
	if progress.Page != "" || table.Mode == connector.Window && request.Until.Before(progress.Until) {
		return true, nil
	}

	return false, j.finish(service, table, receipt.Rows, next.Version)
}

// see keeps the columns that no part had: one that is there on some days is not gone.
func see(progress *models.ConnectorProgress, next *connector.Next) {
	if progress.Seen {
		progress.Missing = slices.DeleteFunc(progress.Missing, func(name string) bool { return !slices.Contains(next.Missing, name) })
	} else {
		progress.Seen, progress.Missing = true, next.Missing
	}
	for _, name := range next.New {
		if !slices.Contains(progress.Fresh, name) && len(progress.Fresh) < 20 {
			progress.Fresh = append(progress.Fresh, name)
		}
	}
}

func dayOf(at time.Time) time.Time {
	return time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, time.UTC)
}

// overlap is read again of the changes: a clock may be late, and a row may be written after
// the moment that it says.
const overlap = 10 * time.Minute

// wholeEvery is how often all of a table of changes is read: a service does not say that a row
// was deleted.
const wholeEvery = 7 * 24 * time.Hour

// plan decides what to read. The days are midnights in UTC, whatever the zone of the account.
func (j *job) plan(table *connector.Table, progress *models.ConnectorProgress) {
	now := date.Now(j.ctx)
	progress.Planned = true
	switch table.Mode {
	case connector.Window:
		today := dayOf(now.In(engineOf(j.account).Zone()))
		end := today.AddDate(0, 0, 1)
		if progress.Until.IsZero() || progress.Until.After(end) {
			progress.Until = end
		}
		if progress.From.IsZero() {
			progress.From = today.AddDate(0, 0, -table.History)
			if j.table.Mark != nil {
				// What was not read while the account was off comes too.
				progress.From = j.table.Mark.UTC().AddDate(0, 0, -table.Again)
			}
		}
		if !progress.From.Before(progress.Until) {
			progress.From = progress.Until.AddDate(0, 0, -1)
		}
		progress.At = progress.From
	case connector.Changed:
		progress.Until = now
		if j.run.Kind == models.RunAgain && !progress.From.IsZero() {
			return
		}
		if j.table.Mark == nil || j.table.WholeAt == nil || now.Sub(*j.table.WholeAt) >= wholeEvery || j.run.Kind == models.RunAgain {
			progress.Whole = true

			return
		}
		progress.From = j.table.Mark.Add(-overlap)
	}
}

// keep writes down where the run is, if nobody ended it.
func (j *job) keep(arrived int64) error {
	j.run.RowsRead += arrived
	count, err := j.reading().Update(j.ctx, db.Values{"progress": j.run.Progress, "rows_read": j.run.RowsRead, "error": nil, "error_reason": nil})
	if err == nil && count == 0 {
		err = errOver
	}

	return err
}

var stored = map[connector.Type]string{
	connector.Text: "TEXT", connector.Integer: "INTEGER", connector.Number: "REAL", connector.Date: "DATE", connector.Moment: "DATETIME", connector.Boolean: "BOOLEAN",
}

func (j *job) delivery(service connector.Connector, table *connector.Table, columns []connector.Column) *uploads.Delivery {
	delivery := &uploads.Delivery{Table: j.table.Name, Mode: uploads.ReplaceRows, Of: owner(service, j.account), Key: table.Key}
	if delivery.Of != nil {
		delivery.Columns = []uploads.Field{{Name: accountID, Type: "TEXT"}, {Name: accountName, Type: "TEXT"}}
		if len(table.Key) > 0 {
			delivery.Key = append([]string{accountID}, table.Key...)
		}
	}
	for _, column := range columns {
		delivery.Columns = append(delivery.Columns, uploads.Field{Name: column.Name, Type: stored[column.Type]})
	}
	delivery.Space = services.From(j.ctx).Settings.Connectors.Space
	delivery.Still = func(ctx context.Context) error {
		reached("writing")
		going, err := j.reading().Exists(ctx)
		if err == nil && !going {
			err = errOver
		}

		return err
	}

	return delivery
}

var (
	errStop = errors.New("connectors: the delivery stopped")
	errSame = errors.New("connectors: nothing changed")
)

// deliver sends the rows to the table while they are read. Nobody sees any before all of them
// are there.
func (j *job) deliver(service connector.Connector, session *connector.Session, request *connector.Request, delivery *uploads.Delivery) (*connector.Next, *uploads.Receipt, error) {
	var prefix []any
	if delivery.Of != nil {
		prefix = []any{j.account.Reference, j.account.Name}
	}
	var keys []int // the columns that no row may be without
	for i, column := range request.Columns {
		if slices.Contains(request.Table.Key, column.Name) || column.Name == request.Table.Date {
			keys = append(keys, i)
		}
	}
	progress := &j.run.Progress.V
	stamp := func([]any) []any { return nil }
	readAt := progress.Until.UTC().Format(time.DateTime)
	switch {
	case request.Table.Mode == connector.Changed:
		stamp = func([]any) []any { return []any{readAt} }
	case request.Table.Settles > 0:
		day := slices.IndexFunc(request.Columns, func(c connector.Column) bool { return c.Name == request.Table.Date })
		settled := connector.Day(request.Now.AddDate(0, 0, -request.Table.Settles))
		stamp = func(row []any) []any { return []any{row[day].(string) <= settled} }
	}
	arrived := j.run.RowsRead
	var next *connector.Next
	rows := func(yield func([]any, error) bool) {
		found, err := service.Read(j.ctx, session, request, func(row []any) error {
			for _, i := range keys {
				if row[i] == nil {
					return &connector.Failure{Code: connector.Unexpected, Reason: request.Columns[i].Name}
				}
			}
			if !yield(slices.Concat(prefix, row, stamp(row)), nil) {
				return errStop
			}
			arrived++

			return nil
		})
		if next = found; err != nil && !errors.Is(err, errStop) {
			yield(nil, err)
		}
		if err == nil && found.Same {
			yield(nil, errSame)
		}
		// An empty answer is more likely a service that is not well than one without anything.
		if err == nil && progress.Whole && !request.Table.Keeps && next.Page == "" && arrived > 0 {
			delivery.Stale = &uploads.Stale{Column: connector.ReadAt, Before: readAt}
		}
		reached("read")
	}
	store := &uploads.Store{Databases: services.From(j.ctx).Databases}
	receipt, err := store.Deliver(j.ctx, j.source, delivery, rows)
	if errors.Is(err, errSame) {
		next.Notes = append(next.Notes, connector.Same)
		receipt, err = &uploads.Receipt{}, nil
		if j.table.Rows != nil {
			receipt.Rows = *j.table.Rows
		}
	}

	return next, receipt, err
}

// finish moves the mark. Everything before it was already delivered.
func (j *job) finish(service connector.Connector, table *connector.Table, rows int64, version string) error {
	progress := &j.run.Progress.V
	now := date.Now(j.ctx)
	values := db.Values{"rows": rows, "synced_at": now, "version": nullable(version), "told_at": nil}
	switch {
	case table.Mode == connector.Window:
		// The last day is not over, so it is read again.
		if last := progress.Until.AddDate(0, 0, -1); j.table.Mark == nil || last.After(*j.table.Mark) {
			// A period in the middle does not say that the days before it were read.
			if j.run.Kind != models.RunAgain {
				values["mark"] = last
			}
		}
		// Days that somebody asks for, and that do not touch the ones that there were, would hide
		// the hole between the two.
		switch since := j.table.Since; {
		case since == nil && j.run.Kind != models.RunAgain,
			since != nil && progress.From.Before(*since) && !progress.Until.Before(*since):
			values["since"] = progress.From
		}
	case table.Mode == connector.Changed && j.run.Kind != models.RunAgain:
		values["mark"] = progress.Until
		if progress.Whole {
			values["whole_at"] = progress.Until
		}
	case table.Mode == connector.Daily && j.table.Since == nil:
		values["since"] = dayOf(now)
	}
	if progress.Seen {
		values["missing"], values["fresh"] = db.NewJSON(orNone(progress.Missing)), db.NewJSON(orNone(progress.Fresh))
	}
	if err := model.Update(j.ctx, j.table, values); err != nil {
		return err
	}
	if !table.Here { // it says nothing of the service
		if err := works(j.ctx, j.connection); err != nil {
			return err
		}
	}
	if err := j.describe(service, table); err != nil {
		return err
	}
	if err := lakes.AccountRead(j.ctx, j.account.DataSourceID, j.table.Name, owner(service, j.account)[accountID]); err != nil {
		return err
	}
	reached("finished")

	return end(j.ctx, j.run, models.RunDone, nil)
}
