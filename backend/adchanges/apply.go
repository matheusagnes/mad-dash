package adchanges

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"

	"app/appearance"
	"app/audit"
	"app/engine/advertising"
	"app/engine/connector"
	"app/engine/social"
	"app/mails"
	"app/models"
	"app/posting"
	"app/services"
	"app/tenant"
	"app/webhooks"
)

const (
	takes = 5 * time.Minute // at most, for one server
	lease = takes + time.Minute
	tries = 4
)

// looks are how long after each question without an answer the next one is.
var looks = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute}

// Apply takes one confirmed change as far as it goes. It may run twice, or in two servers at once: each
// step begins by taking the row, and only one of them gets it.
type Apply struct{ ChangeID int64 }

func (Apply) JobName() string           { return "adchanges.apply" }
func (Apply) JobOptions() queue.Options { return queue.Options{Timeout: takes} }

func (j Apply) Handle(ctx context.Context) error {
	change, err := tenant.Unscoped[models.AdChange]("a job only knows the id, and works in the organization of the row").WhereEq("id", j.ChangeID).First(ctx)
	if err == nil {
		ctx, err = posting.Within(ctx, change.OrganizationID)
	}
	if db.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}

	return apply(ctx, j.ChangeID)
}

// Tick sends to the queue what a server left in the middle, and what the network has to be asked about.
// It never begins a change: only the confirmation of a person does.
func Tick(ctx context.Context) error {
	due, err := tenant.Unscoped[models.AdChange]("the schedule is of the whole installation, and each one is done in its organization").
		WhereIn("status", []models.AdStatus{models.AdWaiting, models.AdSending, models.AdIsUnknown}).Where("next_at", "<=", date.Now(ctx)).
		OrderBy("next_at").Limit(1000).Pluck[int64](ctx, "id")
	if err != nil {
		return err
	}
	var failed []error
	for _, id := range due {
		_, err := queue.Dispatch(ctx, Apply{id})
		failed = append(failed, err)
	}

	return errors.Join(failed...)
}

// work is a change that this server has for a while.
type work struct {
	whole   *Whole
	status  models.AdStatus
	attempt int
}

func apply(ctx context.Context, id int64) error {
	w, err := take(ctx, id)
	if err != nil || w == nil {
		return err
	}
	if w.status == models.AdIsUnknown {
		return w.look(ctx)
	}
	in, err := enter(ctx, w.whole.Account)
	if err != nil {
		return w.notYet(ctx, in, err)
	}
	if w.whole.Boost != nil {
		if isReady, err := w.prepare(ctx, in); err != nil || !isReady {
			return err
		}
	}
	if err := in.look(ctx, w.whole.AdChange); err != nil {
		return w.notYet(ctx, in, err)
	}
	if err := w.begin(ctx); err != nil {
		return err
	}
	if w.status != models.AdSending {
		return nil // somebody else has it, or it may not be done any more
	}

	// From here on the network may have done it. Whatever happens, nothing sends it again.
	err = in.network.Send(ctx, in.session, wanted(w.whole.AdChange))
	ctx = context.WithoutCancel(ctx)
	switch {
	case err == nil:
		return w.settle(ctx, models.AdDone, db.Values{"done_at": date.Now(ctx), "error": nil, "error_reason": nil})
	case social.Refused(err):
		return errors.Join(w.settle(ctx, models.AdFailed, failureOf(err)), posting.Problem(ctx, in.login, err))
	}
	slog.WarnContext(ctx, "Nobody knows whether a change of the ads was made.", "change", w.whole.ULID, "network", w.whole.Network, "reason", err.Error())
	_, err = w.mine(ctx).Update(ctx, db.Values{"status": models.AdIsUnknown, "error": NoAnswer, "error_reason": nil, "looks": 0, "next_at": date.Now(ctx).Add(looks[0])})

	return err
}

// take gives a change to this server alone, if there is something to do with it.
func take(ctx context.Context, id int64) (*work, error) {
	var taken *work
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		w, err := openWork(ctx, id)
		if err != nil {
			return err
		}
		change, now := w.whole.AdChange, date.Now(ctx)
		if change.NextAt == nil || change.NextAt.After(now) {
			return nil
		}
		switch change.Status {
		case models.AdWaiting:
			reason, err := w.stops(ctx, now)
			if err != nil {
				return err
			}
			if reason == "" && change.Attempts >= tries {
				reason = ofTheNetwork + connector.Unavailable
			}
			if reason != "" {
				return w.settle(ctx, models.AdFailed, db.Values{"error": reason, "error_reason": nil})
			}
		case models.AdSending:
			w.status = models.AdIsUnknown // a server ended in the middle of it
		case models.AdIsUnknown:
		default:
			return nil
		}
		w.attempt++
		taken = w

		return model.Update(ctx, change, db.Values{"status": w.status, "attempts": w.attempt, "next_at": now.Add(lease)})
	})
	if db.IsNotFound(err) {
		return nil, nil
	}

	return taken, err
}

func openWork(ctx context.Context, id int64) (*work, error) {
	change, err := tenant.Query[models.AdChange](ctx).WhereEq("id", id).First(ctx)
	if err != nil {
		return nil, err
	}
	whole, err := Open(ctx, &change)
	if err != nil {
		return nil, err
	}

	return &work{whole, change.Status, change.Attempts}, nil
}

// stops says why a change may not be made now, whatever was confirmed.
func (w *work) stops(ctx context.Context, now time.Time) (string, error) {
	change, account := w.whole.AdChange, w.whole.Account
	switch {
	case account == nil || !account.Enabled:
		return AccountOff, nil
	case change.ConfirmedAt == nil || now.Sub(*change.ConfirmedAt) > services.From(ctx).Settings.Posts.Late:
		return Late, nil
	case change.Digest == nil || *change.Digest != w.whole.Digest:
		return Changed, nil
	case len(w.whole.Problems) > 0:
		return w.whole.Problems[0], nil
	}
	if account.CustomerID != nil {
		customer, err := tenant.Query[models.Customer](ctx).WhereEq("id", *account.CustomerID).First(ctx)
		if err != nil {
			return "", err
		}
		if customer.ArchivedAt != nil {
			return Archived, nil
		}
	}
	allowed, err := posting.StillMay(ctx, change.ConfirmedBy, change.CustomerID)
	if err != nil {
		return "", err
	}
	if !allowed {
		return NoPermission, nil
	}

	return "", nil
}

// prepare makes the campaign of a post, paused. Nothing is spent by it, so an answer that is lost here
// ends in a failure: at most a paused campaign is left at the network. What one confirmation made is
// put away before another one makes its own, so two of them never spend.
func (w *work) prepare(ctx context.Context, in *entered) (bool, error) {
	change := w.whole.AdChange
	if change.Campaign != nil && !change.MadeAt.Before(*change.ConfirmedAt) {
		return true, nil // the server ended after it was made
	}
	now := date.Now(ctx)
	campaign, err := w.newCampaign(ctx, in, now)
	ctx = context.WithoutCancel(ctx)
	if err != nil {
		slog.WarnContext(ctx, "The campaign of a post was not made.", "change", change.ULID, "network", change.Network, "reason", err.Error())
		values := db.Values{"error": NotPrepared, "error_reason": nil}
		if said := connector.FailureOf(err); said != nil {
			values["error_reason"] = cmp.Or(said.Reason, said.Code)
		}

		return false, errors.Join(w.settle(ctx, models.AdFailed, values), posting.Problem(ctx, in.login, err))
	}
	count, err := w.mine(ctx).Update(ctx, db.Values{"campaign": campaign, "made_at": now})
	change.Campaign, change.MadeAt = &campaign, &now

	return count > 0, err
}

func (w *work) newCampaign(ctx context.Context, in *entered, now time.Time) (string, error) {
	change := w.whole.AdChange
	if change.Campaign != nil {
		old, err := in.network.Read(ctx, in.session, in.at(), advertising.Campaign, *change.Campaign)
		switch {
		case connector.Is(err, connector.Missing):
		case err != nil:
			return "", err
		case old.On:
			return "", connector.Fail(connector.Refused, "already")
		default:
			if err := in.network.Retire(ctx, in.session, *change.Campaign); err != nil {
				return "", err
			}
		}
	}
	boost := &change.Boost.V

	return in.network.Boost(ctx, in.session, in.at(), boost, fmt.Sprintf("mad-dash · %s · %s", boost.Name, change.ULID), now.AddDate(0, 0, boost.Days))
}

// begin writes down that the network may have made the change from now on. Everything is looked at again,
// with what the network just said of the ads and of the money.
func (w *work) begin(ctx context.Context) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		looked := w.whole.AdChange
		fresh, err := tenant.Query[models.AdChange](ctx).WhereEq("id", looked.ID).First(ctx)
		if err != nil {
			return err
		}
		if fresh.Status != models.AdWaiting || fresh.Attempts != w.attempt {
			return nil
		}
		fresh.Found, fresh.ReadAt, fresh.Spent, fresh.MaySpend = looked.Found, looked.ReadAt, looked.Spent, looked.MaySpend
		if w.whole, err = Open(ctx, &fresh); err != nil {
			return err
		}
		now := date.Now(ctx)
		reason, err := w.stops(ctx, now)
		if err != nil {
			return err
		}
		if reason != "" {
			return w.settle(ctx, models.AdFailed, db.Values{"error": reason, "error_reason": nil})
		}
		values := foundValues(&fresh)
		maps.Copy(values, db.Values{"status": models.AdSending, "sent_at": now, "next_at": now.Add(lease)})
		if _, err := w.mine(ctx).Update(ctx, values); err != nil {
			return err
		}
		w.status = models.AdSending

		return nil
	})
}

// mine is the row while this server has it.
func (w *work) mine(ctx context.Context) *model.Builder[models.AdChange] {
	return tenant.Query[models.AdChange](ctx).WhereEq("id", w.whole.ID).WhereEq("attempts", w.attempt).WhereEq("status", w.status)
}

// notYet is for what went wrong before anything was sent: it is tried again while it is not late.
func (w *work) notYet(ctx context.Context, in *entered, err error) error {
	ctx = context.WithoutCancel(ctx)
	said := connector.FailureOf(err)
	if said == nil || !said.Passing() {
		failed := w.settle(ctx, models.AdFailed, failureOf(err))
		if in != nil && in.login != nil {
			failed = errors.Join(failed, posting.Problem(ctx, in.login, err))
		}

		return failed
	}
	slog.WarnContext(ctx, "A change of the ads has to wait.", "change", w.whole.ULID, "network", w.whole.Network, "reason", err.Error())
	_, failed := w.mine(ctx).Update(ctx, db.Values{"next_at": date.Now(ctx).Add(max(time.Minute, said.After))})

	return failed
}

func failureOf(err error) db.Values {
	said := connector.FailureOf(err)
	if said == nil {
		slog.Error("A change of the ads was not made.", "error", err)

		return db.Values{"error": ofTheNetwork + connector.Unexpected, "error_reason": nil}
	}
	values := db.Values{"error": ofTheNetwork + said.Code, "error_reason": nil}
	if said.Reason != "" {
		values["error_reason"] = said.Reason
	}

	return values
}

// look asks the network how things are after an answer was lost. If they are as somebody wanted, it was
// done. If they are as before for long enough, it was not. For anything else, a person is asked.
func (w *work) look(ctx context.Context) error {
	change := w.whole.AdChange
	if w.whole.Account == nil {
		return w.askPerson(ctx)
	}
	in, err := enter(ctx, w.whole.Account)
	var now *advertising.Thing
	if err == nil {
		now, err = in.read(ctx, change)
	}
	ctx = context.WithoutCancel(ctx)
	if err == nil && wanted(change).IsDone(now) {
		return w.settle(ctx, models.AdDone, db.Values{"done_at": change.SentAt, "error": nil, "error_reason": nil})
	}
	next := change.Looks + 1
	if next < len(looks) {
		if err != nil {
			slog.InfoContext(ctx, "A network did not say whether a change of the ads was made.", "change", change.ULID, "reason", err.Error())
		}
		_, failed := w.mine(ctx).Update(ctx, db.Values{"looks": next, "next_at": date.Now(ctx).Add(looks[next])})

		return failed
	}
	if err == nil && now.On == change.Found.V.On && now.CreativeID == change.Found.V.CreativeID {
		return w.settle(ctx, models.AdFailed, db.Values{"error": NotDone, "error_reason": nil})
	}
	failed := w.askPerson(ctx)
	if err != nil && in != nil && in.login != nil {
		failed = errors.Join(failed, posting.Problem(ctx, in.login, err))
	}

	return failed
}

// askPerson stops here: only a person can say it.
func (w *work) askPerson(ctx context.Context) error {
	return w.settle(ctx, models.AdIsUnknown, db.Values{"error": NoAnswer, "error_reason": nil})
}

// settle writes how it ended, once, and tells who has to know.
func (w *work) settle(ctx context.Context, status models.AdStatus, values db.Values) error {
	change := w.whole.AdChange
	action := map[models.AdStatus]models.AuditAction{models.AdDone: models.AdChanged, models.AdFailed: models.AdNotChanged, models.AdIsUnknown: models.AdInDoubt}[status]
	isSettled := false
	err := db.Transaction(ctx, func(ctx context.Context) error {
		values := maps.Clone(values)
		values["status"], values["next_at"] = status, nil
		count, err := w.mine(ctx).Update(ctx, values)
		if err != nil || count == 0 {
			return err
		}
		isSettled = true
		said := details(change)
		if reason, ok := values["error"].(string); ok {
			said["error"] = reason
		}

		return audit.Record(ctx, action, subject(change), said)
	})
	if err != nil || !isSettled || status == models.AdDone {
		return err
	}

	return w.warn(ctx, status == models.AdIsUnknown)
}

// warn writes to who confirmed the change, or to the administrators when they are not here any more.
func (w *work) warn(ctx context.Context, inDoubt bool) error {
	change := w.whole.AdChange
	allowed, err := posting.StillMay(ctx, change.ConfirmedBy, change.CustomerID)
	if err != nil {
		return err
	}
	var people []models.User
	if allowed {
		people, err = model.Query[models.User]().WhereEq("id", *change.ConfirmedBy).Get(ctx)
	} else {
		people, err = posting.Admins(ctx)
	}
	if err != nil {
		return err
	}
	brand, err := appearance.Mail(ctx, tenant.Organization(ctx), nil)
	if err != nil {
		return err
	}
	var failed []error
	for i := range people {
		failed = append(failed, mails.AdsNeedYou(ctx, brand, &people[i], change.Found.V.Name, change.AccountName, inDoubt, webhooks.Page(ctx, "/campaigns/"+change.ULID)))
	}

	return errors.Join(failed...)
}
