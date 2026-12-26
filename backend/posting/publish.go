package posting

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"

	"app/api"
	"app/appearance"
	"app/audit"
	"app/customers"
	"app/engine/connector"
	"app/engine/social"
	"app/mails"
	"app/models"
	"app/services"
	"app/tenant"
	"app/webhooks"
)

// Why a post did not go out, besides what the networks say.
const (
	Late          = "late"    // this server was not there at its time
	Changed       = "changed" // it is not what was confirmed
	AskedToChange = "asked_to_change"
	Archived      = "archived"  // the customer
	ProfileOff    = "off"       // or gone
	Reconnect     = "reconnect" // the account
	NoPermission  = "person"    // who confirmed may not any more
	DayIsFull     = "per_day"
	NotSent       = "not_sent" // the network says that it is not there
	NoAnswer      = "no_answer"
	ofTheNetwork  = "network_"
	maxPrepares   = 4
	lease         = services.PostJob + 5*time.Minute
	stillWorking  = 15 * time.Second
	readyPatience = 10 * time.Minute
)

// looks are how long after each question without an answer the next one is.
var looks = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour}

// Publish takes one place of a post as far as it goes. It may run twice, or in two servers at once:
// each step begins by taking the row, and only one of them gets it.
type Publish struct{ TargetID int64 }

func (Publish) JobName() string           { return "posting.publish" }
func (Publish) JobOptions() queue.Options { return queue.Options{Timeout: services.PostJob} }

func (j Publish) Handle(ctx context.Context) error {
	target, err := tenant.Unscoped[models.PostTarget]("a job only knows the id, and works in the organization of the row").WhereEq("id", j.TargetID).First(ctx)
	if err == nil {
		ctx, err = within(ctx, target.OrganizationID)
	}
	if db.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}

	return publish(ctx, j.TargetID)
}

// Tick sends to the queue what has something to do now.
func Tick(ctx context.Context) error {
	now := date.Now(ctx)
	due, err := tenant.Unscoped[models.PostTarget]("the schedule is of the whole installation, and each one is published in its organization").
		WhereIn("status", []models.PostStatus{models.PostScheduled, models.PostPublishing, models.PostUnknown}).Where("next_at", "<=", now).
		OrderBy("next_at").Limit(1000).Pluck[int64](ctx, "id")
	if err != nil {
		return err
	}
	var failed []error
	for _, id := range due {
		_, err := queue.Dispatch(ctx, Publish{id})
		failed = append(failed, err)
	}

	return errors.Join(append(failed, keepAlive(ctx, now), tellAnswers(ctx, now))...)
}

// work is a target that this server has for a while.
type work struct {
	target  *Target
	whole   *Whole
	login   *models.PostLogin
	stage   string
	attempt int
}

func publish(ctx context.Context, id int64) error {
	w, err := take(ctx, id)
	if err != nil || w == nil {
		return err
	}
	if w.stage == models.StageLooking {
		return w.look(ctx)
	}
	s, _, err := enter(ctx, w.login, w.target.Profile.Reference)
	if err != nil {
		return w.notYet(ctx, err)
	}
	network, post := w.target.Network, w.target.Post
	reference, err := network.Prepare(ctx, s, post)
	if err != nil {
		return w.notYet(ctx, err)
	}
	if err := waitReady(ctx, s, network, post, reference); err != nil {
		return w.notYet(ctx, err)
	}
	if err := w.begin(ctx, reference); err != nil {
		return err
	}
	if w.stage != models.StageSending {
		return nil // somebody else has it, or it may not go any more
	}

	// From here on the network may have it. Whatever happens, nothing sends it again.
	out, err := network.Send(ctx, s, post, reference)
	ctx = context.WithoutCancel(ctx)
	switch {
	case err == nil && out.Later:
		return w.wait(ctx, out.ID)
	case err == nil:
		return w.settle(ctx, models.PostPublished, outValues(ctx, out))
	case social.Refused(err):
		return errors.Join(w.settle(ctx, models.PostFailed, failureOf(err)), problem(ctx, w.login, err))
	}
	slog.WarnContext(ctx, "Nobody knows whether a post is out.", "target", w.target.ULID, "network", network.Name, "reason", err.Error())

	return w.doubt(ctx)
}

func waitReady(ctx context.Context, s *connector.Session, network *social.Network, post *social.Post, reference string) error {
	for waited := time.Duration(0); ; waited += stillWorking {
		ready, err := network.Ready(ctx, s, post, reference)
		if ready || err != nil {
			return err
		}
		if waited >= readyPatience {
			return connector.Fail(connector.Unavailable, "processing")
		}
		if err := s.Pause(ctx, stillWorking); err != nil {
			return err
		}
	}
}

// take gives a target to this server alone, if there is something to do with it. The ones that may
// not go out end here.
func take(ctx context.Context, id int64) (*work, error) {
	var taken *work
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		w, err := open(ctx, id)
		if err != nil {
			return err
		}
		t, now := w.target, date.Now(ctx)
		if t.NextAt == nil || t.NextAt.After(now) {
			return nil
		}
		w.attempt = t.Attempts + 1
		values := db.Values{"attempts": w.attempt, "next_at": now.Add(lease)}
		switch {
		case t.Status == models.PostScheduled, t.Status == models.PostPublishing && t.Stage == models.StagePreparing:
			reason, err := w.stops(ctx, now, 0)
			if err != nil {
				return err
			}
			if reason != "" {
				return w.settle(ctx, models.PostFailed, db.Values{"error": reason, "error_reason": nil})
			}
			if w.attempt > maxPrepares {
				return w.settle(ctx, models.PostFailed, db.Values{"error": ofTheNetwork + connector.Unavailable, "error_reason": nil})
			}
			w.stage = models.StagePreparing
			values["status"] = models.PostPublishing
		case t.Status == models.PostPublishing && t.Stage == models.StageSending:
			// A server ended in the middle of it.
			w.stage = models.StageLooking
			values["status"] = models.PostUnknown
		case t.Stage == models.StageLooking:
			w.stage = models.StageLooking
		default:
			return nil
		}
		values["stage"] = w.stage
		if err := model.Update(ctx, t.PostTarget, values); err != nil {
			return err
		}
		taken = w

		return Refresh(ctx, w.whole.Post)
	})
	if db.IsNotFound(err) {
		return nil, nil
	}

	return taken, err
}

func open(ctx context.Context, id int64) (*work, error) {
	target, err := tenant.Query[models.PostTarget](ctx).WhereEq("id", id).First(ctx)
	if err != nil {
		return nil, err
	}
	post, err := tenant.Query[models.Post](ctx).WhereEq("id", target.PostID).First(ctx)
	if err != nil {
		return nil, err
	}
	whole, err := Open(ctx, &post)
	if err != nil {
		return nil, err
	}
	w := &work{whole: whole}
	for _, one := range whole.Targets {
		if one.ID == id {
			w.target = one
		}
	}
	if w.target.Profile != nil {
		if w.login, err = loginOf(ctx, w.target.Profile); err != nil {
			return nil, err
		}
	}

	return w, nil
}

// stops says why a target may not go out now, whatever was confirmed. The slack is for the time that
// the network took with the files.
func (w *work) stops(ctx context.Context, now time.Time, slack time.Duration) (string, error) {
	t := w.target
	switch {
	case t.DueAt == nil || now.Sub(*t.DueAt) > services.From(ctx).Settings.Posts.Late+slack:
		return Late, nil
	case t.Profile == nil || !t.Profile.Enabled || t.Network == nil:
		return ProfileOff, nil
	case w.login.Status == models.ConnectionReconnect:
		return Reconnect, nil
	case t.PostTarget.Digest == nil || *t.PostTarget.Digest != t.Digest || len(t.Problems) > 0:
		return Changed, nil
	case t.Held:
		return AskedToChange, nil
	}
	if w.whole.CustomerID != nil {
		customer, err := tenant.Query[models.Customer](ctx).WhereEq("id", *w.whole.CustomerID).First(ctx)
		if err != nil {
			return "", err
		}
		if customer.ArchivedAt != nil {
			return Archived, nil
		}
	}
	allowed, err := stillMay(ctx, t.ConfirmedBy, w.whole.CustomerID)
	if err != nil {
		return "", err
	}
	if !allowed {
		return NoPermission, nil
	}
	day, err := today(ctx)
	if err != nil {
		return "", err
	}
	count, err := tenant.Query[models.PostTarget](ctx).WhereEq("post_profile_id", t.Profile.ID).Where("sent_at", ">=", day).
		WhereIn("status", []models.PostStatus{models.PostPublishing, models.PostPublished, models.PostUnknown}).Count(ctx)
	if err != nil {
		return "", err
	}
	if count >= most(t.Network, t.Profile.PerDay) {
		return DayIsFull, nil
	}

	return "", nil
}

// stillMay tells whether who confirmed could confirm it now.
func stillMay(ctx context.Context, user, customer *int64) (bool, error) {
	if user == nil {
		return false, nil
	}
	member, err := tenant.People(ctx).WhereEq("user_id", *user).WhereNull("deactivated_at").With("user").First(ctx)
	if db.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if member.User == nil || member.User.DeactivatedAt != nil || member.External || !member.Role.Includes(models.Editor) {
		return false, nil
	}
	if customer == nil {
		return true, nil
	}
	member.Organization = tenant.Organization(ctx)

	return customers.Visible(tenant.WithMembership(ctx, &member)).WhereEq("id", *customer).Exists(ctx)
}

// begin writes down that the network may have the post from now on. Everything is looked at again: the
// files may have taken minutes.
func (w *work) begin(ctx context.Context, reference string) error {
	sealed, err := seal(ctx, reference)
	if err != nil {
		return err
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		fresh, err := open(ctx, w.target.ID)
		if err != nil {
			return err
		}
		if fresh.target.Stage != models.StagePreparing || fresh.target.Attempts != w.attempt || fresh.target.Status != models.PostPublishing {
			return nil
		}
		now := date.Now(ctx)
		reason, err := fresh.stops(ctx, now, readyPatience)
		if err != nil {
			return err
		}
		if reason != "" {
			return w.settle(ctx, models.PostFailed, db.Values{"error": reason, "error_reason": nil})
		}
		w.stage = models.StageSending

		return model.Update(ctx, w.target.PostTarget, db.Values{
			"stage": models.StageSending, "reference": sealed, "sent_at": now, "sent_text": w.target.Post.Text, "next_at": now.Add(lease),
		})
	})
}

// notYet is for what went wrong before the post was sent: it is tried again while it is not late.
func (w *work) notYet(ctx context.Context, err error) error {
	ctx = context.WithoutCancel(ctx)
	said := connector.FailureOf(err)
	if said != nil && !said.Passing() {
		return errors.Join(w.settle(ctx, models.PostFailed, failureOf(err)), problem(ctx, w.login, err))
	}
	wait := time.Minute
	if said != nil {
		wait = max(wait, said.After)
	}
	slog.WarnContext(ctx, "A post is not ready to go out yet.", "target", w.target.ULID, "network", w.target.Network.Name, "reason", err.Error())
	_, failed := w.mine(ctx).Update(ctx, db.Values{"next_at": date.Now(ctx).Add(wait)})

	return failed
}

// mine is the row while this server has it.
func (w *work) mine(ctx context.Context) *model.Builder[models.PostTarget] {
	return tenant.Query[models.PostTarget](ctx).WhereEq("id", w.target.ID).WhereEq("attempts", w.attempt).WhereEq("stage", w.stage)
}

// wait is for a network that has the post and did not finish with it.
func (w *work) wait(ctx context.Context, reference string) error {
	sealed, err := seal(ctx, reference)
	if err != nil {
		return err
	}
	_, err = w.mine(ctx).Update(ctx, db.Values{"stage": models.StageLooking, "reference": sealed, "next_at": date.Now(ctx).Add(30 * time.Second)})

	return err
}

// doubt is for a post whose answer was lost.
func (w *work) doubt(ctx context.Context) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		count, err := w.mine(ctx).Update(ctx, db.Values{
			"status": models.PostUnknown, "stage": models.StageLooking, "error": NoAnswer, "error_reason": nil, "looks": 0, "next_at": date.Now(ctx).Add(looks[0]),
		})
		if err != nil || count == 0 {
			return err
		}

		return Refresh(ctx, w.whole.Post)
	})
}

// look asks the network what became of the post. When it does not say, a person is asked.
func (w *work) look(ctx context.Context) error {
	t := w.target
	if t.Profile == nil || t.Network == nil || t.SentAt == nil {
		return w.ask(ctx)
	}
	reference := ""
	if t.Reference != nil {
		if err := unseal(ctx, *t.Reference, &reference); err != nil {
			return w.ask(ctx)
		}
	}
	s, _, err := enter(ctx, w.login, t.Profile.Reference)
	answer, out := social.Unknown, (*social.Out)(nil)
	if err == nil {
		// The profile and the choices are the ones of when it went out, which nobody can change since.
		post := *t.Post
		if t.SentText != nil {
			post.Text = *t.SentText
		}
		answer, out, err = t.Network.Look(ctx, s, &post, reference, *t.SentAt, date.Now(ctx))
	}
	ctx = context.WithoutCancel(ctx)
	switch answer {
	case social.IsOut:
		return w.settle(ctx, models.PostPublished, outValues(ctx, out))
	case social.NotOut:
		values := db.Values{"error": NotSent, "error_reason": nil}
		if err != nil {
			values = failureOf(err)
		}

		return w.settle(ctx, models.PostFailed, values)
	}
	if err != nil {
		slog.InfoContext(ctx, "A network did not say whether a post is out.", "target", t.ULID, "network", t.Network.Name, "reason", err.Error())
	}
	next := t.Looks + 1
	if next >= len(looks) {
		return errors.Join(w.ask(ctx), problem(ctx, w.login, err))
	}
	_, failed := w.mine(ctx).Update(ctx, db.Values{"looks": next, "next_at": date.Now(ctx).Add(looks[next])})

	return errors.Join(failed, problem(ctx, w.login, err))
}

// ask stops here: only a person can say it.
func (w *work) ask(ctx context.Context) error {
	if w.target.Looks == len(looks) { // LookAgain, and it is as it was: everybody was told before
		_, err := w.mine(ctx).Update(ctx, db.Values{"stage": "", "next_at": nil})

		return err
	}

	return w.settle(ctx, models.PostUnknown, db.Values{"error": NoAnswer, "error_reason": nil})
}

func outValues(ctx context.Context, out *social.Out) db.Values {
	return db.Values{"published_at": date.Now(ctx), "remote_id": nullable(short(out.ID, 255)), "url": nullable(out.URL), "error": nil, "error_reason": nil}
}

func failureOf(err error) db.Values {
	said := connector.FailureOf(err)
	if said == nil {
		return db.Values{"error": ofTheNetwork + connector.Unexpected, "error_reason": nil}
	}

	return db.Values{"error": ofTheNetwork + said.Code, "error_reason": nullable(said.Reason)}
}

// settle writes how it ended, once, and tells who has to know.
func (w *work) settle(ctx context.Context, status models.PostStatus, values db.Values) error {
	t, post := w.target, w.whole.Post
	action, event := models.PostWentOut, webhooks.PostPublished
	switch status {
	case models.PostFailed:
		action, event = models.PostDidNot, webhooks.PostFailed
	case models.PostUnknown:
		action, event = models.PostInDoubt, webhooks.PostFailed
	}
	isSettled := false
	err := db.Transaction(ctx, func(ctx context.Context) error {
		values := maps.Clone(values)
		values["status"], values["stage"], values["next_at"] = status, "", nil
		query := tenant.Query[models.PostTarget](ctx).WhereEq("id", t.ID).WhereEq("status", t.Status)
		if w.stage != "" {
			query = w.mine(ctx)
		}
		count, err := query.Update(ctx, values)
		if err != nil || count == 0 {
			return err
		}
		isSettled = true
		if err := Refresh(ctx, post); err != nil {
			return err
		}
		details := map[string]any{"network": t.PostTarget.Network, "profile": t.ProfileName, "status": status}
		for _, name := range []string{"url", "error"} {
			if text, ok := values[name].(*string); ok && text != nil {
				details[name] = *text
			} else if text, ok := values[name].(string); ok {
				details[name] = text
			}
		}
		tell(ctx, event, post, details)

		return audit.Record(ctx, action, subject(post), details)
	})
	if err != nil || !isSettled || status == models.PostPublished {
		return err
	}

	return w.warn(ctx, status == models.PostUnknown)
}

// warn writes to who confirmed a post, who made it, and nobody else: it is not for the whole house.
func (w *work) warn(ctx context.Context, inDoubt bool) error {
	people, err := whoDecides(ctx, w.whole, w.target.ConfirmedBy, w.whole.CreatedBy)
	if err != nil {
		return err
	}
	brand, err := appearance.Mail(ctx, tenant.Organization(ctx), nil)
	if err != nil {
		return err
	}
	var failed []error
	for i := range people {
		failed = append(failed, mails.PostNeedsYou(ctx, brand, &people[i], w.whole.Title, w.target.ProfileName, inDoubt, webhooks.Page(ctx, "/posts/"+w.whole.ULID)))
	}

	return errors.Join(failed...)
}

// whoDecides are the ones of these people who may still publish the post, or the administrators.
func whoDecides(ctx context.Context, whole *Whole, users ...*int64) ([]models.User, error) {
	var ids []int64
	for _, id := range users {
		allowed, err := stillMay(ctx, id, whole.CustomerID)
		if err != nil {
			return nil, err
		}
		if allowed {
			ids = append(ids, *id)
		}
	}
	if len(ids) == 0 {
		return admins(ctx)
	}

	return model.Query[models.User]().WhereIn("id", ids).Get(ctx)
}

// LookAgain asks the network once more, because a person wants to know.
func LookAgain(ctx context.Context, post *models.Post, ulid string) error {
	count, err := tenant.Query[models.PostTarget](ctx).WhereEq("post_id", post.ID).WhereEq("ulid", ulid).WhereEq("status", models.PostUnknown).WhereNull("next_at").
		Update(ctx, db.Values{"stage": models.StageLooking, "looks": len(looks), "next_at": date.Now(ctx)})
	if err != nil {
		return err
	}
	if count == 0 {
		return api.Fail(http.StatusConflict, api.PostIsOut, "The network is being asked, or it is known what became of it.")
	}
	target, err := tenant.Query[models.PostTarget](ctx).WhereEq("post_id", post.ID).WhereEq("ulid", ulid).First(ctx)
	if err != nil {
		return err
	}
	_, err = queue.Dispatch(ctx, Publish{target.ID})

	return err
}
