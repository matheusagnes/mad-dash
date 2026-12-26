package deliveries

import (
	"bufio"
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"log/slog"
	"maps"
	"os"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/queue"

	"app/boards"
	"app/connectors"
	"app/engine/block"
	"app/engine/connector"
	"app/engine/dashboard"
	"app/engine/ordered"
	"app/engine/schedule"
	"app/engine/sheet"
	"app/models"
	"app/permissions"
	"app/services"
	"app/tenant"
)

// OutletSchedule is when the rows of an outlet are sent.
func OutletSchedule(o *models.WidgetOutlet) schedule.Schedule {
	return scheduleOf(o.ScheduleKind, o.Hour, o.Weekday, o.Monthday, o.Timezone)
}

// DueOutlets are the ones to send now, of every organization.
func DueOutlets(ctx context.Context) ([]models.WidgetOutlet, error) {
	outlets, err := tenant.Readable(ctx, tenant.Unscoped[models.WidgetOutlet]("the schedule works for every organization").
		WhereEq("enabled", true).
		WhereExists(db.Table("widgets").WhereColumn("widgets.id", "=", "widget_outlets.widget_id").
			WhereColumn("widgets.organization_id", "=", "widget_outlets.organization_id").WhereNull("widgets.deleted_at")).
		OrderBy("id"))
	if err != nil {
		return nil, err
	}
	now := date.Now(ctx)
	var due []models.WidgetOutlet
	for _, outlet := range outlets {
		ready, err := outletIsDue(&outlet, now)
		if err != nil {
			slog.WarnContext(ctx, "an outlet has a schedule that cannot be followed", "outlet", outlet.ULID, "error", err)
		}
		if ready {
			due = append(due, outlet)
		}
	}

	return due, nil
}

// QueueOutlets puts in the queue the outlets to send now. One that cannot be put there does not
// hold the others.
func QueueOutlets(ctx context.Context) (int, error) {
	due, err := DueOutlets(ctx)
	if err != nil {
		return 0, err
	}
	var failures []error
	for _, outlet := range due {
		_, err := queue.Dispatch(ctx, SendOutlet{OutletID: outlet.ID})
		failures = append(failures, err)
	}

	return len(due), errors.Join(failures...)
}

func outletIsDue(o *models.WidgetOutlet, now time.Time) (bool, error) {
	since := o.CreatedAt
	if o.LastRunAt != nil {
		since = *o.LastRunAt
	}

	return OutletSchedule(o).Due(since, now)
}

// SendOutlet puts the rows of a widget in a table of another service.
type SendOutlet struct {
	OutletID int64
	// Now is for somebody who asked for it, whatever the schedule says.
	Now bool
}

func (SendOutlet) JobName() string { return "outlets.send" }
func (SendOutlet) JobOptions() queue.Options {
	return queue.Options{Timeout: services.ExportJob, UniqueFor: time.Hour}
}

func (j SendOutlet) UniqueID() string {
	id := strconv.FormatInt(j.OutletID, 10)
	if j.Now {
		return id + " now"
	}

	return id
}

func (j SendOutlet) Handle(ctx context.Context) error {
	ctx, err := inside[models.WidgetOutlet](ctx, j.OutletID)
	if err != nil || ctx == nil {
		return err
	}
	t := &try[models.WidgetOutlet]{
		id: j.OutletID, column: "last_delivery", lease: services.ExportJob + timeout,
		of: func(o *models.WidgetOutlet) *db.JSON[models.DeliveryState] { return o.LastDelivery },
	}
	outlet, err := t.begin(ctx, func(o *models.WidgetOutlet) (bool, error) {
		if j.Now || !o.Enabled {
			return j.Now, nil
		}

		return outletIsDue(o, date.Now(ctx))
	})
	if err != nil || outlet == nil {
		return err
	}

	values, err := pour(ctx, t, outlet)
	if errors.Is(err, errReplaced) {
		return nil
	}
	if err != nil {
		t.fail(ctx, err, reasonOf(err))
		values = db.Values{"last_run_at": date.Now(ctx)}
		// The same rows may go again, so what may pass is tried until it is too late for them.
		if since, late := OutletSchedule(outlet).Last(date.Now(ctx)); late == nil && passes(err) && date.Now(ctx).Sub(since) < patience(outlet.ScheduleKind) {
			values = nil
		}
	}
	if err := t.finish(ctx, values); err != nil {
		return err
	}
	t.note(ctx, models.OutletsTask, models.WidgetKind, outlet.WidgetID)

	return t.warn(ctx, outlet.RunAsUserID, func() (name, path string, err error) {
		w, err := tenant.Query[models.Widget](ctx).WhereEq("id", outlet.WidgetID).First(ctx)

		return w.Name, "/widgets/" + w.ULID, err
	})
}

// errTooMany keeps a part of the rows from being taken for all of them.
var errTooMany = errors.New("the widget has more rows than an outlet sends")

func reasonOf(err error) string {
	if errors.Is(err, errTooMany) {
		return "too_many"
	}
	if why := connectors.Why(err); why != "" {
		return why
	}

	return "query"
}

func passes(err error) bool {
	return !isDenied(err) && !errors.Is(err, errTooMany) && (connectors.Why(err) == "" || connector.Is(err, connector.Limited, connector.Unavailable))
}

// pour gives what is left to write on the outlet.
func pour(ctx context.Context, t *try[models.WidgetOutlet], o *models.WidgetOutlet) (db.Values, error) {
	owner, card, connection, err := allowOutlet(ctx, o)
	if err != nil {
		return nil, err
	}
	t.state.Scope = &owner.key
	rows, err := gather(owner.as(ctx), card)
	if err != nil {
		return nil, err
	}
	defer rows.forget()
	if err := t.still(ctx); err != nil {
		return nil, err
	}
	again, _, _, err := allowOutlet(ctx, o)
	if err == nil && again.key != owner.key {
		err = errDenied
	}
	if err != nil {
		return nil, err
	}
	place := connector.Place{}
	maps.Copy(place, o.Place.V)
	columns := rows.shape.Columns(rows.titles, o.Types.V)
	err = connectors.Put(ctx, connection, &connector.Rows{
		Title: o.Name, Columns: columns, Count: rows.count, Each: rows.each, Place: place, Mark: strings.ToLower(o.ULID),
		Keep: func(place connector.Place) error { return t.record(ctx, db.Values{"place": db.NewJSON(place)}) },
	})
	if err != nil {
		return nil, err
	}
	t.state.Status = "accepted"

	return db.Values{"last_run_at": date.Now(ctx), "last_sent_at": date.Now(ctx), "sent_rows": rows.count, "types": db.NewJSON(connector.TypesOf(columns))}, nil
}

// allowOutlet gives what an outlet sends and through what, if whoever saved it may still do both.
func allowOutlet(ctx context.Context, o *models.WidgetOutlet) (*permit, *boards.Card, *models.ConnectorConnection, error) {
	owner, card, seen, err := allowCard(ctx, o.WidgetID, o.RunAsUserID, o.ExecutionBound, o.CustomerID, o.Customers.V)
	if err != nil {
		return nil, nil, nil, err
	}
	if err := permissions.MustDownload(owner.as(ctx)); err != nil {
		return nil, nil, nil, err
	}
	connection, err := connectors.Connections(owner.as(ctx)).WhereEq("id", o.ConnectorConnectionID).First(ctx)
	if db.IsNotFound(err) {
		err = errDenied
	}
	if err != nil {
		return nil, nil, nil, err
	}

	return owner, card, &connection, owner.seal("outlet", o.ULID, seen, connection.ULID, o.Place.V["table"])
}

// gathered are rows on their way, in a file that is gone when they arrive. The database that they
// come from does not wait for the service that they go to, and what the columns are is only known
// at the end.
type gathered struct {
	file   *os.File
	shape  connector.Shape
	titles []string
	count  int
}

func gather(ctx context.Context, card *boards.Card) (*gathered, error) {
	if err := card.MustBeTable(); err != nil {
		return nil, err
	}
	file, err := os.CreateTemp("", "mad-dash-outlet-*")
	if err != nil {
		return nil, err
	}
	rows := &gathered{file: file}
	if err := rows.read(ctx, card); err != nil {
		rows.forget()

		return nil, err
	}

	return rows, nil
}

func (g *gathered) read(ctx context.Context, card *boards.Card) error {
	settings, reader := &services.From(ctx).Settings, readerOf(ctx)
	out, size := bufio.NewWriter(g.file), int64(0)
	request := &boards.Request{Origin: "export", Access: dashboard.Access{Studio: true}, Table: boards.FirstPage()}
	more, err := card.Every(ctx, request, settings.Exports.Rows, func(some *block.Table) error {
		table, _ := sheet.Tabulate(some, reader)
		if g.titles == nil {
			g.titles = table.Headers
		}
		for _, cells := range table.Rows {
			row := make([]any, len(cells))
			for i, cell := range cells {
				row[i] = cell.Value
			}
			g.shape.See(row)
			line, err := json.Marshal(row)
			if err != nil {
				return err
			}
			if size += int64(len(line)) + 1; size > settings.Exports.Bytes {
				return errTooMany
			}
			if _, err := out.Write(append(line, '\n')); err != nil {
				return err
			}
			g.count++
		}

		return nil
	})
	if err == nil && more {
		err = errTooMany
	}

	return errors.Join(err, out.Flush())
}

func (g *gathered) each(row func([]any) error) error {
	if _, err := g.file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	in := bufio.NewReader(g.file)
	for range g.count {
		line, err := in.ReadBytes('\n')
		if err != nil {
			return err
		}
		value, err := ordered.Decode(line)
		if err != nil {
			return err
		}
		if err := row(value.([]any)); err != nil {
			return err
		}
	}

	return nil
}

func (g *gathered) forget() {
	g.file.Close()
	if err := os.Remove(g.file.Name()); err != nil {
		slog.Error("the rows of an outlet were left in a file", "error", err)
	}
}

// ShowOutlet is for an outlet of the current member's organization.
func ShowOutlet(ctx context.Context, closed bool, o *models.WidgetOutlet) *models.DeliveryOutcome {
	return show(ctx, closed, o.RunAsUserID, o.LastDelivery, nil, func() string {
		owner, _, _, err := allowOutlet(ctx, o)
		if err != nil {
			return hidden(ctx, err)
		}

		return owner.key
	}).State
}
