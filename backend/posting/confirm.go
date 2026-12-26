package posting

import (
	"context"
	"net/http"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"

	"app/api"
	"app/audit"
	"app/models"
	"app/tenant"
	"app/webhooks"
)

// IsPerson keeps out of what publishes or spends everybody but a person who is in the studio: a key, a
// program that came through MCP, the assistant and whoever has a link. The routes and the tools say no
// before this, and this says no whatever they say.
func IsPerson(ctx context.Context) (bool, error) {
	if !audit.ByPersonInStudio(ctx) || !tenant.IsStaff(ctx) || !tenant.Role(ctx).Includes(models.Editor) {
		return false, nil
	}
	user, err := model.Query[models.User]().WhereEq("id", tenant.UserID(ctx)).First(ctx)

	return err == nil && !user.Service, err
}

func mustBePerson(ctx context.Context) error {
	is, err := IsPerson(ctx)
	if err != nil || is {
		return err
	}

	return api.Fail(http.StatusForbidden, api.PostNeedsPerson, "Only a person who signed in to the studio publishes.")
}

// Confirm is the word of a person that a post goes out. They send the digest of what was on their
// screen for each place, and it is only worth for that.
func Confirm(ctx context.Context, post *models.Post, seen map[string]string) (*Whole, error) {
	if err := mustBePerson(ctx); err != nil {
		return nil, err
	}
	var whole *Whole
	var due []int64
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		fresh, err := Posts(ctx).WhereEq("id", post.ID).First(ctx)
		if err != nil {
			return err
		}
		*post = fresh
		if whole, err = Open(ctx, post); err != nil {
			return err
		}
		now := date.Now(ctx)
		networks := []string{}
		for _, target := range whole.Targets {
			digest, isChosen := seen[target.ULID]
			if !isChosen {
				continue
			}
			delete(seen, target.ULID)
			if err := target.mayGo(ctx, digest); err != nil {
				return err
			}
			at := now
			if post.PublishAt != nil {
				if post.PublishAt.Before(now) {
					return refuse("publishAt", "past", "This time is over. Choose another one, or publish now.")
				}
				at = *post.PublishAt
			}
			err := model.Update(ctx, target.PostTarget, db.Values{
				"status": models.PostScheduled, "digest": target.Digest, "confirmed_by": tenant.UserID(ctx), "confirmed_at": now, "held": false, "due_at": at, "next_at": at,
				"stage": "", "attempts": 0, "looks": 0, "reference": nil, "sent_at": nil, "error": nil, "error_reason": nil,
			})
			if err != nil {
				return err
			}
			if !at.After(now) {
				due = append(due, target.ID)
			}
			networks = append(networks, target.PostTarget.Network)
		}
		if len(networks) == 0 || len(seen) > 0 {
			return refuse("confirm", "exists", "Choose where the post goes.")
		}
		if err := Refresh(ctx, post); err != nil {
			return err
		}
		slices.Sort(networks)
		details := map[string]any{"networks": networks, "at": nil}
		if post.PublishAt != nil {
			details["at"] = post.PublishAt.UTC().Format(time.RFC3339)
		}
		tell(ctx, webhooks.PostScheduled, post, details)

		return audit.Record(ctx, models.PostConfirmed, subject(post), details)
	})
	if err != nil {
		return nil, err
	}
	for _, id := range due {
		if _, err := queue.Dispatch(ctx, Publish{id}); err != nil {
			return nil, err // the schedule finds it within a minute
		}
	}

	return whole, nil
}

// mayGo refuses what is not what the person saw, or cannot be published.
func (t *Target) mayGo(ctx context.Context, seen string) error {
	where := map[string]any{"target": t.ULID, "profile": t.ProfileName}
	isHeld := t.Status == models.PostScheduled && t.Held
	if t.Status != models.PostDraft && t.Status != models.PostFailed && !isHeld {
		return api.Fail(http.StatusConflict, api.PostIsOut, "This place was confirmed before.", where)
	}
	if seen != t.Digest {
		return api.Fail(http.StatusConflict, api.PostChanged, "The post changed after you opened it. Look at it again before you confirm.", where)
	}
	if len(t.Problems) > 0 {
		where["problems"] = t.Problems

		return api.Fail(http.StatusUnprocessableEntity, api.PostNotReady, "The network would not take this post.", where)
	}
	login, err := loginOf(ctx, t.Profile)
	if err != nil {
		return err
	}
	if login.Status == models.ConnectionReconnect {
		return api.Fail(http.StatusUnprocessableEntity, api.ConnectorUnauthorized, "The account has to be connected again.", where)
	}

	return nil
}

// Cancel takes back the confirmation of what did not go out yet. Anybody who edits may: it only keeps
// things in.
func Cancel(ctx context.Context, post *models.Post) (*Whole, error) {
	var whole *Whole
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		var err error
		if whole, err = Open(ctx, post); err != nil {
			return err
		}
		count := 0
		for _, target := range whole.Targets {
			if target.Status == models.PostScheduled {
				count++
				if err := unconfirm(ctx, target.PostTarget); err != nil {
					return err
				}
			}
		}
		if count == 0 {
			return api.Fail(http.StatusConflict, api.PostIsOut, "Nothing of this post waits to go out.")
		}
		if err := Refresh(ctx, post); err != nil {
			return err
		}

		return audit.Record(ctx, models.PostCancelled, subject(post), audit.Details{"places": count})
	})

	return whole, err
}

// Resolve is what a person says of a post that the network does not say whether it has.
func Resolve(ctx context.Context, post *models.Post, ulid string, isOut bool) (*Whole, error) {
	if err := mustBePerson(ctx); err != nil {
		return nil, err
	}
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		target, err := tenant.Query[models.PostTarget](ctx).WhereEq("post_id", post.ID).WhereEq("ulid", ulid).First(ctx)
		if err != nil {
			return err
		}
		if target.Status != models.PostUnknown {
			return api.Fail(http.StatusConflict, api.PostIsOut, "It is known what became of it.")
		}
		values := db.Values{"status": models.PostFailed, "error": NotSent, "error_reason": nil, "stage": "", "next_at": nil}
		if isOut {
			values = db.Values{"status": models.PostPublished, "published_at": target.SentAt, "error": nil, "error_reason": nil, "stage": "", "next_at": nil}
		}
		if err := model.Update(ctx, &target, values); err != nil {
			return err
		}
		if err := Refresh(ctx, post); err != nil {
			return err
		}

		return audit.Record(ctx, models.PostResolved, subject(post), audit.Details{"network": target.Network, "profile": target.ProfileName, "isOut": isOut})
	})
	if err != nil {
		return nil, err
	}

	return Open(ctx, post)
}
