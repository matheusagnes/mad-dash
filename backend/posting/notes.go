package posting

import (
	"context"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/audit"
	"app/models"
	"app/tenant"
	"app/webhooks"
)

// Notes are what people said of a post, from the first one.
func Notes(ctx context.Context, post *models.Post) ([]models.PostNote, error) {
	return tenant.Query[models.PostNote](ctx).WhereEq("post_id", post.ID).OrderBy("id").Limit(500).Get(ctx)
}

// Say adds what somebody says of a post. An approval is of the content that they saw, and approves
// nothing else: it does not publish either.
func Say(ctx context.Context, post *models.Post, kind, text, author, seen string) (*Whole, error) {
	var whole *Whole
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		fresh, err := tenant.Query[models.Post](ctx).WhereEq("id", post.ID).First(ctx)
		if err != nil {
			return err
		}
		*post = fresh
		if whole, err = Open(ctx, post); err != nil {
			return err
		}
		if kind == models.ReviewApproved && seen != whole.Digest {
			return api.Fail(http.StatusConflict, api.PostChanged, "The post changed after you opened it. Look at it again before you approve.")
		}
		if kind == models.ReviewChanges && text == "" || kind == models.ReviewComment && text == "" {
			return refuse("text", "required", "Say what should change.")
		}
		note := &models.PostNote{PostID: post.ID, UserID: tenant.Author(ctx), Author: short(author, 120), Kind: kind, Text: text, Digest: whole.Digest}
		if err := tenant.Create(ctx, note); err != nil || kind == models.ReviewComment {
			return err
		}
		if err := model.Update(ctx, post, db.Values{"review": kind, "review_digest": whole.Digest}); err != nil {
			return err
		}
		if err := Refresh(ctx, post); err != nil {
			return err
		}
		if kind == models.ReviewApproved {
			tell(ctx, webhooks.PostApproved, post, nil)
		}

		return audit.Record(ctx, models.PostReviewed, subject(post), audit.Details{"said": kind})
	})

	return whole, err
}
