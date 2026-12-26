// Package deliveries sends alerts and dashboards to whoever asked for them, with the access
// that the member who saved each one has at that moment.
//
// Nothing is sent twice: a delivery is marked as sent before the first message leaves, in
// the same transaction that checks that no one else took it. When nobody received it, the
// mark is taken back.
package deliveries

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/lang"
	"go.laravel.com/model"
	"go.laravel.com/queue"

	"app/api"
	"app/appearance"
	"app/background"
	"app/devices"
	"app/engine/failure"
	"app/engine/locale"
	"app/mailroom"
	"app/models"
	"app/notify"
	"app/services"
	"app/tenant"
)

const (
	timeout = 5 * time.Minute
	// lease is for how long a try keeps others away. A server that stops in the middle of
	// one does not come back to finish it.
	lease = 2 * timeout
)

func options() queue.Options { return queue.Options{Timeout: timeout, UniqueFor: time.Hour} }

type delivery interface {
	models.WidgetAlert | models.DashboardSubscription | models.WidgetOutlet
}

type owned interface{ delivery | models.Goal }

// inside gives the context of the organization that a delivery belongs to, in its language,
// or nil when there is nothing left to do.
func inside[M owned](ctx context.Context, id int64) (context.Context, error) {
	of, err := tenant.Unscoped[M]("a job only knows the id, and works in the organization of the row").
		WhereEq("id", id).Pluck[int64](ctx, "organization_id")
	if err != nil || len(of) == 0 {
		return nil, err
	}
	organization, err := model.Query[models.Organization]().WhereEq("id", of[0]).WhereNull("deleted_at").First(ctx)
	if err != nil {
		return nil, ignoreMissing(err)
	}

	return tenant.WithOrganization(Speaking(ctx, &organization), &organization), nil
}

// Speaking gives the context where messages are in the language of the organization.
func Speaking(ctx context.Context, organization *models.Organization) context.Context {
	if locale := organization.Locale(); locale != nil {
		ctx = lang.WithLocale(ctx, strings.ReplaceAll(*locale, "-", "_"))
	}

	return ctx
}

func ignoreMissing(err error) error {
	if db.IsNotFound(err) {
		return nil
	}

	return err
}

// errReplaced ends a try quietly: somebody saved, turned off or deleted the delivery, or
// another try has it now.
var errReplaced = errors.New("the delivery is no longer of this try")

// try is one attempt at a delivery. Its state is in a column of the row.
type try[M delivery] struct {
	id     int64
	column string
	of     func(*M) *db.JSON[models.DeliveryState]
	state  models.DeliveryState
	before string        // the reason of the one before
	lease  time.Duration // in the place of the usual one, for what takes longer
	began  time.Time
}

// begin takes a delivery that is ready, or returns nil. Two servers that get here together
// wait for each other in the row, and the second one finds it taken.
func (t *try[M]) begin(ctx context.Context, ready func(*M) (bool, error)) (*M, error) {
	var taken *M
	err := db.Transaction(ctx, func(ctx context.Context) error {
		row, err := t.lock(ctx)
		if err != nil {
			return ignoreMissing(err)
		}
		now := date.Now(ctx)
		if last := t.of(row); last != nil && last.V.Status == "started" {
			if since, err := time.Parse(time.RFC3339, last.V.StartedAt); err == nil && now.Sub(since) < cmp.Or(t.lease, lease) {
				return nil
			}
		}
		if ok, err := ready(row); err != nil || !ok {
			return err
		}
		if last := t.of(row); last != nil {
			t.before = last.V.Reason
		}
		t.state = models.DeliveryState{Run: rand.Text()}
		t.state.Status, t.state.StartedAt = "started", *api.Time(&now)
		taken, t.began = row, now

		return t.write(ctx, nil)
	})
	if err != nil {
		return nil, err
	}

	return taken, nil
}

func (t *try[M]) lock(ctx context.Context) (*M, error) {
	row, err := tenant.Query[M](ctx).WhereEq("id", t.id).LockForUpdate().First(ctx)

	return &row, err
}

func (t *try[M]) write(ctx context.Context, values db.Values) error {
	all := db.Values{t.column: db.NewJSON(t.state)}
	maps.Copy(all, values)
	_, err := tenant.Query[M](ctx).WhereEq("id", t.id).Update(ctx, all)

	return err
}

func (t *try[M]) mine(row *M) error {
	if last := t.of(row); last == nil || last.V.Run != t.state.Run {
		return errReplaced
	}

	return nil
}

// record changes the row together with the state.
func (t *try[M]) record(ctx context.Context, values db.Values) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		row, err := t.lock(ctx)
		if db.IsNotFound(err) {
			return errReplaced
		}
		if err != nil {
			return err
		}
		if err := t.mine(row); err != nil {
			return err
		}

		return t.write(ctx, values)
	})
}

// still fails once the delivery is no longer of this try.
func (t *try[M]) still(ctx context.Context) error {
	row, err := tenant.Query[M](ctx).WhereEq("id", t.id).First(ctx)
	if db.IsNotFound(err) {
		return errReplaced
	}
	if err != nil {
		return err
	}

	return t.mine(&row)
}

// note keeps how it ended after the next try writes over the state.
func (t *try[M]) note(ctx context.Context, task models.Task, kind models.Kind, id int64) {
	run := background.Run{Task: task, Kind: kind, SubjectID: id, Began: t.began, Status: background.Failed, Reason: t.state.Reason}
	switch t.state.Status {
	case "accepted":
		run.Status = background.Done
	case "quiet":
		run.Status = background.Quiet
	default:
		run.Reason = cmp.Or(run.Reason, t.state.Status)
	}
	background.Note(ctx, run)
}

// finish writes how it ended, even when there is no time left for anything else.
func (t *try[M]) finish(ctx context.Context, values db.Values) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	now := date.Now(ctx)
	t.state.FinishedAt = api.Time(&now)
	if err := t.record(ctx, values); !errors.Is(err, errReplaced) {
		return err
	}

	return nil
}

// fail says why nothing was sent.
func (t *try[M]) fail(ctx context.Context, err error, otherwise string) {
	t.state.Status, t.state.Reason = "failed", otherwise
	if isDenied(err) {
		t.state.Reason = "access"
	}
	slog.WarnContext(ctx, "a delivery failed", "of", t.column, "id", t.id, "reason", t.state.Reason, "error", explain(err))
}

// explain leaves out what the database of a customer said, which may have their data.
func explain(err error) string {
	if known, ok := errors.AsType[*api.Error](err); ok {
		return known.Code
	}
	if known, ok := errors.AsType[*failure.Error](err); ok {
		return known.Code
	}

	return fmt.Sprintf("%T: %v", err, err)
}

// together is how many addresses are served at the same time: one that does not answer
// does not hold the others.
const together = 5

// deliver sends a message to each address and channel, asking before each one whether it
// still may. Whoever receives the email sees it in their devices too. The customer is the one that it
// is about, or nil. It also tells whether everything arrived where the message did.
func deliver(ctx context.Context, m notify.Message, customer *models.Customer, to audience, channels []models.NotificationChannel, still func() error) (models.DeliveryCounts, bool, error) {
	var err error
	if m.Brand, err = appearance.Mail(ctx, tenant.Organization(ctx), customer); err != nil {
		return models.DeliveryCounts{}, false, err
	}
	if m.Envelope, err = mailroom.Envelope(ctx); err != nil {
		return models.DeliveryCounts{}, false, err
	}
	type target struct {
		channel notify.Channel
		message notify.Message
		stored  *models.NotificationChannel
		people  int
	}
	var targets []target
	mail := func(m notify.Message, addresses []string) {
		for group := range slices.Chunk(addresses, groupOf(m.Envelope, addresses)) {
			targets = append(targets, target{channel: notify.Channel{
				Type: notify.Email, Enabled: true, Config: notify.Config{Recipients: group},
			}, message: m, people: len(group)})
		}
	}
	mail(m, to.whole)
	mail(m.WithoutFiles(), to.bare)
	for i := range channels {
		targets = append(targets, target{OpenChannel(ctx, &channels[i]), m, &channels[i], 1})
	}

	results, stopped := make([]notify.Result, len(targets)), make([]error, len(targets))
	slots := make(chan struct{}, together)
	var all sync.WaitGroup
	for i, target := range targets {
		slots <- struct{}{}
		all.Go(func() {
			defer func() { <-slots }()
			if stopped[i] = still(); stopped[i] != nil {
				return
			}
			results[i] = services.From(ctx).Sender.Send(ctx, target.channel, target.message)
			if target.stored == nil {
				return
			}
			if err := Stamp(context.WithoutCancel(ctx), target.stored, results[i]); err != nil {
				slog.ErrorContext(ctx, "how a delivery went was not written on its channel", "channel", target.channel, "error", err)
			}
		})
	}
	all.Wait()
	if errors.Join(stopped...) == nil && still() == nil {
		var mailed []string
		for _, target := range targets {
			if target.channel.Type == notify.Email && target.channel.Enabled {
				mailed = append(mailed, target.channel.Config.Recipients...)
			}
		}
		devices.Tell(ctx, mailed, m)
	}

	var counts models.DeliveryCounts
	isWhole := true
	for i, result := range results {
		isWhole = isWhole && (!result.OK || result.Error == nil)
		switch {
		case stopped[i] != nil:
			counts.Failed += targets[i].people
		case !result.OK && !result.Skipped:
			failed := targets[i].people
			if targets[i].stored == nil {
				failed = result.Missing
			}
			counts.Failed += failed
			counts.Accepted += targets[i].people - failed
		case result.Skipped:
			counts.Skipped++
		default:
			counts.Accepted += targets[i].people
		}
	}

	return counts, isWhole, errors.Join(stopped...)
}

// groupOf is how many addresses go in one email.
func groupOf(envelope notify.Envelope, recipients []string) int {
	if envelope.Style == models.SeeEach || envelope.Style == models.HideOther {
		return max(1, len(recipients))
	}

	return 1
}

// sent says how it went from who received it. Incomplete is for a message that had less
// than it should.
func (t *try[M]) sent(counts models.DeliveryCounts, stopped error, incomplete bool) {
	t.state.DeliveryCounts = &counts
	switch {
	case counts.Accepted > 0 && counts.Failed+counts.Skipped == 0 && !incomplete:
		t.state.Status = "accepted"
	case counts.Accepted > 0:
		t.state.Status = "partial"
	case counts.Failed > 0:
		t.state.Status = "failed"
	default:
		t.state.Status = "skipped"
	}
	switch {
	case stopped != nil && isDenied(stopped):
		t.state.Reason = "access"
	case counts.Failed > 0:
		t.state.Reason = "transport"
	case counts.Skipped > 0:
		t.state.Reason = "disabled_channels"
	case incomplete:
		t.state.Reason = "content"
	}
}

// readerOf writes numbers and dates for whom the messages are for.
func readerOf(ctx context.Context) *locale.Locale { return new(tenant.Reader(ctx, lang.Locale(ctx))) }
