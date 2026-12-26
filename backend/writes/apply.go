package writes

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/audit"
	"app/engine/ordered"
	"app/engine/writing"
	"app/models"
	"app/services"
	"app/sources"
	"app/tenant"
)

// What a Change does.
const (
	Create = "create"
	Update = "update"
	Delete = "delete"
)

// Change is one row to write.
type Change struct {
	Do      string
	Key     []any
	Version string
	Values  map[string]any
}

// Entry is one row as it was and as it is, by the names of the fields.
type Entry struct {
	Do     string         `json:"do"`
	Key    []any          `json:"key,omitempty"`
	Before map[string]any `json:"before,omitempty"`
	After  map[string]any `json:"after,omitempty"`
	// Version is the one that the row had after it.
	Version string `json:"version,omitempty"`
	// Whole: the table has no other columns, so a row that was deleted can come back.
	Whole bool `json:"whole,omitzero"`
}

// Apply makes all the changes, or none. The request has a key of its own, so that sending it again
// does not write twice.
func (a *Access) Apply(ctx context.Context, request string, changes []Change) (*models.WriteChange, error) {
	if a.Target.Kind != models.WriteTable {
		return nil, api.NotFound()
	}
	if int64(len(changes)) > a.Target.MostRows {
		return nil, invalid(map[string]any{"field": "changes", "reason": "rows", "most": a.Target.MostRows})
	}
	ready := make([]prepared, len(changes))
	for i, change := range changes {
		var err error
		if ready[i], err = a.prepare(ctx, i, change); err != nil {
			return nil, err
		}
	}

	return a.write(ctx, models.WriteChange{Kind: models.WriteRows, RequestKey: request}, nil, func(t *table) ([]Entry, error) {
		entries := make([]Entry, len(ready))
		for i, change := range ready {
			entry, err := t.apply(i, change)
			if err != nil {
				return nil, err
			}
			entries[i] = entry
		}

		return entries, nil
	})
}

// prepared is a change with values that fit in the columns.
type prepared struct {
	Change
	columns []string
	values  []any
	key     []any
}

func (a *Access) prepare(ctx context.Context, at int, change Change) (prepared, error) {
	ready := prepared{Change: change}
	allowed := map[string]bool{Create: a.Target.CanCreate, Update: a.Target.CanUpdate, Delete: a.Target.CanDelete}
	if !allowed[change.Do] {
		return ready, api.Fail(http.StatusForbidden, api.AuthForbidden, "This is not allowed in this table.", map[string]any{"change": at, "reason": "write_" + change.Do})
	}
	zone, err := tenant.Organization(ctx).Clock()
	if err != nil {
		return ready, err
	}
	keys := key(a.Target)
	if change.Do != Create {
		if len(change.Key) != len(keys) {
			return ready, conflict(at, Gone)
		}
		for i, field := range keys {
			value, reason := (&writing.Field{Kind: field.Kind}).Value(a.Source.Engine, change.Key[i], zone)
			if reason != "" {
				return ready, conflict(at, Gone)
			}
			ready.key = append(ready.key, value)
		}
	}
	if change.Do == Delete {
		return ready, nil
	}

	wrong := map[string]string{}
	for name := range change.Values {
		if a.field(name) == nil {
			wrong[name] = writing.NotForUser // the same for one that is hidden and one that is not there
		}
	}
	held := a.Held()
	for _, field := range a.Fields {
		sent, isSent := change.Values[field.Name]
		switch {
		case isSent && (field.Change == writing.Never || field.Change == writing.Create && change.Do == Update):
			wrong[field.Name] = writing.NotForUser

			continue
		case !isSent && change.Do == Create && field.Required && field.Change != writing.Never && !slices.Contains(held, field.Name):
			wrong[field.Name] = writing.Required

			continue
		case !isSent:
			continue
		}
		value, reason := field.Value(a.Source.Engine, sent, zone)
		if reason != "" {
			wrong[field.Name] = reason

			continue
		}
		ready.columns, ready.values = append(ready.columns, field.Name), append(ready.values, value)
	}
	if len(wrong) == 0 && len(ready.columns) == 0 {
		return ready, invalid(map[string]any{"change": at, "reason": "empty"})
	}
	if len(wrong) > 0 {
		return ready, invalid(map[string]any{"change": at, "fields": wrong})
	}
	if change.Do == Create {
		// Whoever only sees one region writes there without having to say so.
		for _, only := range a.only {
			if len(only.Values) == 1 && !slices.Contains(ready.columns, only.Column) {
				ready.columns, ready.values = append(ready.columns, only.Column), append(ready.values, only.Values[0])
			}
		}
	}

	return ready, nil
}

// table is one inside of a transaction.
type table struct {
	writing.Table
	*sources.Writer
	fields  []writing.Field // all the ones of the target, for the record
	columns []string
	access  *Access
	zone    *time.Location
	source  int64 // whose database it is
}

func (t *table) read(key []any, forChanging bool) ([]any, error) {
	statement, err := t.Table.Read(t.columns, key, t.access.only, forChanging)
	if err != nil {
		return nil, err
	}
	rows, err := t.Writer.Read(statement)
	if err != nil {
		return nil, err
	}
	switch len(rows) {
	case 0:
		return nil, nil
	case 1:
		return rows[0], nil
	}

	return nil, errors.New("writes: the key of the table is not of one row")
}

func (t *table) values(row []any) map[string]any {
	values := make(map[string]any, len(row))
	for i, name := range t.columns {
		values[name] = row[i]
	}

	return values
}

// seen is the version of a row as the person has it.
func (t *table) seen(row []any) (string, error) {
	known := []any{}
	for i, field := range t.fields {
		if t.access.field(field.Name) != nil {
			known = append(known, row[i])
		}
	}

	return writing.Version(t.access.names(), known)
}

func (t *table) do(statement writing.Statement, err error) error {
	if err != nil {
		return err
	}

	return t.Writer.Do(statement)
}

func (t *table) apply(at int, change prepared) (Entry, error) {
	entry := Entry{Do: change.Do, Key: change.key}
	if change.Do == Create {
		key, err := t.create(change.columns, change.values)
		if err != nil {
			return entry, err
		}
		entry.Key = key

		return entry, t.keep(at, &entry, key)
	}

	row, err := t.read(change.key, true)
	if err != nil {
		return entry, err
	}
	if row == nil {
		return entry, conflict(at, Gone)
	}
	version, err := t.seen(row)
	if err != nil {
		return entry, err
	}
	if version != change.Version {
		return entry, conflict(at, Changed)
	}
	entry.Before = t.values(row)
	if change.Do == Delete {
		if entry.Whole, err = t.isWhole(change.key); err != nil {
			return entry, err
		}

		return entry, t.do(t.Table.Delete(change.key, t.access.only))
	}
	if err := t.do(t.Table.Update(change.columns, change.values, change.key, t.access.only)); err != nil {
		return entry, err
	}

	return entry, t.keep(at, &entry, change.key)
}

// keep reads what a row became. One that the person would not see is not kept: they would have
// given it to somebody else, or learned what a rule hides.
func (t *table) keep(at int, entry *Entry, key []any) error {
	row, err := t.read(key, false)
	if err != nil {
		return err
	}
	if row == nil {
		return api.Fail(http.StatusUnprocessableEntity, api.WriteRefused, "The row would not be one that you may see.", map[string]any{"change": at, "reason": "outside"})
	}
	entry.After = t.values(row)
	entry.Version, err = writing.Version(t.columns, row)

	return err
}

// isWhole tells whether the fields are all that the row has. What is not among them is not kept
// in the record, because nobody chose to show it.
func (t *table) isWhole(key []any) (bool, error) {
	statement, err := t.Table.All(key)
	if err != nil {
		return false, err
	}
	rows, err := t.Writer.Read(statement)

	return err == nil && len(rows) == 1 && len(rows[0]) == len(t.fields), err
}

// typed gives values that were read as the columns take them. It is false for one that was not
// read whole, like a text with other bytes.
func (t *table) typed(fields []writing.Field, read []any) ([]any, bool) {
	values := make([]any, len(read))
	for i, field := range fields {
		value, reason := (&writing.Field{Kind: field.Kind, Nullable: true}).Value(t.Engine, read[i], t.zone)
		if reason != "" {
			return nil, false
		}
		values[i] = value
	}

	return values, true
}

func (t *table) create(columns []string, values []any) ([]any, error) {
	keys := slices.DeleteFunc(slices.Clone(t.fields), func(f writing.Field) bool { return !f.Key })
	numbered := len(keys) == 1 && keys[0].Kind == writing.Integer
	statement, made, err := t.Insert(columns, values, numbered)
	if err != nil {
		return nil, err
	}
	var rows [][]any
	switch made {
	case writing.Answered:
		rows, err = t.Writer.Read(statement)
	case writing.Counted:
		if err = t.Writer.Do(statement); err == nil && numbered {
			rows, err = t.Writer.Read(writing.Statement{SQL: writing.LastNumber})
		}
	default:
		err = t.Writer.Do(statement)
		row := make([]any, len(keys))
		for i, key := range keys {
			row[i] = values[slices.Index(columns, key.Name)]
		}
		rows = [][]any{row}
	}
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 || slices.Contains(rows[0], nil) || rows[0][0] == int64(0) && made == writing.Counted {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.WriteRefused, "The database did not say the key of the new row. Ask for it in the form.", map[string]any{"reason": "key"})
	}

	if key, ok := t.typed(keys, rows[0]); ok {
		return key, nil
	}

	return nil, errors.New("writes: the key of a new row is not of the kind of its column")
}

// write writes down what work is going to keep before the database of the customer keeps it. If
// this server stops in between, the record says that nobody knows, and not that nothing was done.
// Called is what the record of a procedure has.
func (a *Access) write(ctx context.Context, change models.WriteChange, called []Entry, work func(*table) ([]Entry, error)) (*models.WriteChange, error) {
	source, err := sources.Answering(ctx, a.Source)
	if err != nil {
		return nil, err
	}
	databases := services.From(ctx).Databases
	zone, err := tenant.Organization(ctx).Clock()
	if err != nil {
		return nil, err
	}
	of := &table{zone: zone, source: source.ID, Table: writing.Table{Engine: source.Engine, Name: a.Target.Subject, Key: named(key(a.Target))}, fields: a.Target.Fields.V, columns: named(a.Target.Fields.V), access: a}
	if a.Target.Kind == models.WriteTable && sources.Unwritable(source) == "" {
		// The login that writes may have another schema of its own.
		if of.Schema, err = databases.DefaultSchema(ctx, source); err != nil {
			return nil, err
		}
	}
	if err := a.isNew(ctx, change.RequestKey); err != nil {
		return nil, err
	}

	var entries []Entry
	change.WriteTargetID, change.DataSourceID, change.Status = a.Target.ID, source.ID, models.WritePending
	err = databases.Write(ctx, source, func(writer *sources.Writer) error {
		of.Writer = writer
		if a.Target.Kind == models.WriteProcedure {
			// It may keep something by itself and fail after, so it is written down before it runs.
			entries = called
			if err := a.note(ctx, &change, entries); err != nil {
				return err
			}
			_, err := work(of)

			return err
		}
		var err error
		if entries, err = work(of); err != nil {
			return err
		}
		change.RowCount = len(entries)

		return a.note(ctx, &change, entries)
	})
	after := context.WithoutCancel(ctx)
	if failure, _ := errors.AsType[*api.Error](err); err != nil {
		if failure != nil && failure.Code == api.WriteUnknown {
			a.settle(after, &change, models.WriteUnknown, entries)
		} else if change.ID != 0 && a.Target.Kind == models.WriteProcedure {
			a.settle(after, &change, models.WriteFailed, entries)
			err = halfway(err)
		} else if change.ID != 0 {
			if _, err := tenant.Query[models.WriteChange](after).WhereEq("id", change.ID).Delete(after); err != nil {
				slog.ErrorContext(after, "A change that was not made is still in the record.", "error", err)
			}
		}

		return nil, a.discreet(err)
	}
	a.settle(after, &change, models.WriteDone, entries)

	return &change, nil
}

// halfway is the error of a procedure that began. No transaction reaches what it kept by itself.
func halfway(err error) error {
	var details any
	if failure, ok := errors.AsType[*api.Error](err); ok {
		details = failure.Details
	}

	return errors.Join(api.Fail(http.StatusUnprocessableEntity, api.WriteFailed,
		"The procedure failed, and may have changed something before that. Look at the rows before trying again.", details), err)
}

func (a *Access) isNew(ctx context.Context, request string) error {
	known, err := tenant.Query[models.WriteChange](ctx).WhereEq("request_key", request).First(ctx)
	if db.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}

	return repeated(known.Status)
}

func repeated(status string) error {
	return api.Fail(http.StatusConflict, api.WriteRepeated, "This was already sent.", map[string]string{"status": status})
}

func (a *Access) note(ctx context.Context, change *models.WriteChange, entries []Entry) error {
	text, err := json.Marshal(entries, json.Deterministic(true))
	if err != nil {
		return err
	}
	if change.Entries, err = crypt.EncryptString(ctx, string(text)); err != nil {
		return err
	}
	change.CreatedAt, change.UserID, change.EmbedTokenID, change.UserName = date.Now(ctx), tenant.Author(ctx), a.by.token, a.by.name
	if change.UserID != nil {
		user, err := model.Query[models.User]().WhereEq("id", *change.UserID).First(ctx)
		if err != nil {
			return err
		}
		change.UserName = &user.Name
	}
	if err := tenant.Create(ctx, change); db.IsUniqueViolation(err) {
		return repeated(models.WritePending)
	} else if err != nil {
		return fmt.Errorf("the change could not be written down: %w", err)
	}

	return nil
}

// settle says how it ended. The rows are kept already, so what goes wrong here is told to who runs
// the server, and the record goes on saying that it is pending.
func (a *Access) settle(ctx context.Context, change *models.WriteChange, status string, entries []Entry) {
	action := map[string]models.AuditAction{models.WriteRows: models.RowsWritten, models.WriteCall: models.ProcedureCalled, models.WriteUndo: models.WritingUndone}[change.Kind]
	details := audit.Details{"change": change.ULID, "datasource": a.Source.Name}
	for _, entry := range entries {
		if entry.Do != "" {
			count, _ := details[entry.Do].(int)
			details[entry.Do] = count + 1
		}
	}
	if status != models.WriteDone {
		details["status"] = status
	}
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := model.Update(ctx, change, db.Values{"status": status}); err != nil {
			return err
		}
		// The answers from before are of the rows from before.
		if _, err := tenant.Query[models.DataSource](ctx).WhereEq("id", change.DataSourceID).Update(ctx, db.Values{"cache_cleared_at": date.Now(ctx)}); err != nil {
			return err
		}

		return audit.Record(ctx, action, audit.OfWriting(a.Target), details)
	})
	if err != nil {
		slog.ErrorContext(ctx, "Something was written in a database and its record is not complete.", "change", change.ULID, "error", err)
	}
}

// discreet leaves the reason out for who does not see every row: that a value is repeated, or that
// a row is needed by others, says what there is in the ones that they do not see.
func (a *Access) discreet(err error) error {
	failure, _ := errors.AsType[*api.Error](err)
	if failure == nil || failure.Code != api.WriteRefused && failure.Code != api.WriteFailed || !a.restricted() {
		return err
	}
	if details, ofDatabase := failure.Details.(*ordered.Map); ofDatabase {
		if reason, _ := details.Get("reason"); reason == "unique" || reason == "reference" || reason == "refused" {
			return api.Fail(failure.Status, failure.Code, failure.Message)
		}
	}

	return err
}

// Call runs the procedure. The values of the ones that are secret are not written down.
func (a *Access) Call(ctx context.Context, request string, sent map[string]any) (*models.WriteChange, error) {
	if a.Target.Kind != models.WriteProcedure {
		return nil, api.NotFound()
	}
	zone, err := tenant.Organization(ctx).Clock()
	if err != nil {
		return nil, err
	}
	values, told, wrong := a.arguments(sent, zone)
	if len(wrong) > 0 {
		return nil, invalid(map[string]any{"fields": wrong})
	}
	statement, err := writing.Call(a.Source.Engine, a.Target.Subject, named(a.Target.Fields.V), values)
	if err != nil {
		return nil, err
	}

	return a.write(ctx, models.WriteChange{Kind: models.WriteCall, RequestKey: request}, []Entry{{After: told}}, func(t *table) ([]Entry, error) {
		return nil, t.Writer.Do(statement)
	})
}

func (a *Access) arguments(sent map[string]any, zone *time.Location) (values []any, told map[string]any, wrong map[string]string) {
	told, wrong = map[string]any{}, map[string]string{}
	for name := range sent {
		if a.field(name) == nil {
			wrong[name] = writing.NotForUser
		}
	}
	for i := range a.Target.Fields.V {
		field := &a.Target.Fields.V[i]
		value, isFixed := a.fixed[field.Name]
		if !isFixed {
			var reason string
			if value, reason = field.Value(a.Source.Engine, sent[field.Name], zone); reason != "" {
				wrong[field.Name] = reason
			}
		}
		values = append(values, value)
		if told[field.Name] = value; field.Secret {
			told[field.Name] = nil
		}
	}

	return values, told, wrong
}
