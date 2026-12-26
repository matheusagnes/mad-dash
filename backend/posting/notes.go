package posting

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/appearance"
	"app/audit"
	"app/mails"
	"app/models"
	"app/tenant"
	"app/webhooks"
)

// Notes are what people said of a post, from the first one.
func Notes(ctx context.Context, post *models.Post) ([]models.PostNote, error) {
	return tenant.Query[models.PostNote](ctx).WhereEq("post_id", post.ID).OrderBy("id").Limit(500).Get(ctx)
}

// Said is what somebody says of a post.
type Said struct {
	Kind, Text, Author string
	Seen               string // the digest of what was on their screen, for an approval
	Shared             bool   // with who has a link to the post
	Link               *models.PostLink
}

// Say adds what somebody says of a post. An approval is of the content that they saw, and approves
// nothing else: it does not publish either. A change that is asked for keeps in what was confirmed
// before: publishing cannot be undone, and waiting can.
func Say(ctx context.Context, post *models.Post, said Said) (*Whole, error) {
	var whole *Whole
	var held []*Target
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		var err error
		if whole, err = say(ctx, post, said); err != nil || said.Kind != models.ReviewChanges {
			return err
		}
		held, err = hold(ctx, whole)

		return err
	})
	if err != nil || len(held) == 0 {
		return whole, err
	}
	ctx = context.WithoutCancel(ctx)
	if err := tellHeld(ctx, whole, held); err != nil {
		slog.ErrorContext(ctx, "Nobody was told that a change was asked for in a confirmed post.", "post", post.ULID, "error", err)
	}

	return whole, nil
}

// hold marks the places that were confirmed and did not go out, and gives the ones that were not
// marked before.
func hold(ctx context.Context, whole *Whole) ([]*Target, error) {
	var held []*Target
	for _, t := range whole.Targets {
		if t.Held || !t.waits() {
			continue
		}
		if err := model.Update(ctx, t.PostTarget, db.Values{"held": true}); err != nil {
			return nil, err
		}
		held = append(held, t)
	}

	return held, nil
}

func tellHeld(ctx context.Context, whole *Whole, held []*Target) error {
	users := make([]*int64, len(held))
	for i, t := range held {
		users[i] = t.ConfirmedBy
	}
	people, err := whoDecides(ctx, whole, users...)
	if err != nil {
		return err
	}
	brand, err := appearance.Mail(ctx, tenant.Organization(ctx), nil)
	if err != nil {
		return err
	}
	var failed []error
	for i := range people {
		if people[i].ID == tenant.UserID(ctx) {
			continue // they asked for it
		}
		failed = append(failed, mails.PostHeld(ctx, brand, &people[i], whole.Title, webhooks.Page(ctx, "/posts/"+whole.ULID)))
	}

	return errors.Join(failed...)
}

// say goes in a transaction that has the organization to itself.
func say(ctx context.Context, post *models.Post, said Said) (*Whole, error) {
	fresh, err := tenant.Query[models.Post](ctx).WhereEq("id", post.ID).First(ctx)
	if err != nil {
		return nil, err
	}
	*post = fresh
	whole, err := Open(ctx, post)
	if err != nil {
		return nil, err
	}
	if said.Kind == models.ReviewApproved && said.Seen != whole.Digest {
		return nil, api.Fail(http.StatusConflict, api.PostChanged, "The post changed after you opened it. Look at it again before you approve.")
	}
	if said.Text == "" && (said.Kind == models.ReviewChanges || said.Kind == models.ReviewComment) {
		return nil, refuse("text", "required", "Say what should change.")
	}
	note := &models.PostNote{PostID: post.ID, UserID: tenant.Author(ctx), Author: short(said.Author, 120), Kind: said.Kind, Text: said.Text, Digest: whole.Digest, Shared: said.Shared}
	if said.Link != nil {
		note.PostLinkID = &said.Link.ID
		if err := answered(ctx, said.Link); err != nil {
			return nil, err
		}
	}
	if err := tenant.Create(ctx, note); err != nil || said.Kind == models.ReviewComment {
		return whole, err
	}
	if err := model.Update(ctx, post, db.Values{"review": said.Kind, "review_digest": whole.Digest}); err != nil {
		return nil, err
	}
	if err := Refresh(ctx, post); err != nil {
		return nil, err
	}
	if said.Kind == models.ReviewApproved {
		tell(ctx, webhooks.PostApproved, post, nil)
	}

	details := audit.Details{"said": said.Kind}
	if said.Link != nil {
		details["by"], details["link"] = said.Author, said.Link.Name
	}

	return whole, audit.Record(ctx, models.PostReviewed, subject(post), details)
}
