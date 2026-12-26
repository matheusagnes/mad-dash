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

// Said is what somebody says of a post.
type Said struct {
	Kind, Text, Author string
	Seen               string // the digest of what was on their screen, for an approval
	Shared             bool   // with who has a link to the post
	Link               *models.PostLink
}

// Say adds what somebody says of a post. An approval is of the content that they saw, and approves
// nothing else: it does not publish either.
func Say(ctx context.Context, post *models.Post, said Said) (*Whole, error) {
	var whole *Whole
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		var err error
		whole, err = say(ctx, post, said)

		return err
	})

	return whole, err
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
