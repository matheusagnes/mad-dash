package posting

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/audit"
	"app/engine/social"
	"app/models"
	"app/tenant"
	"app/webhooks"
)

// Draft is all of what a person writes in a post.
type Draft struct {
	Customer  *int64
	Title     string
	Text      string
	PublishAt *time.Time
	Files     []models.PostMedia
	Places    []Place
}

// Place is where a post goes, and how it is there.
type Place struct {
	Profile string // public id
	Kind    string
	Text    *string
	Options map[string]string
}

// DraftOf is how a post is now, to change only a part of it.
func DraftOf(w *Whole) *Draft {
	draft := &Draft{Customer: w.CustomerID, Title: w.Title, Text: w.Text, PublishAt: w.PublishAt, Files: w.Files.V}
	for _, target := range w.Targets {
		if target.Profile != nil {
			draft.Places = append(draft.Places, Place{target.Profile.ULID, target.Kind, target.Text, target.Options.V})
		}
	}

	return draft
}

// maxPlaces is how many profiles one post goes to.
const maxPlaces = 30

// Save writes a draft in a post, new or not. What was confirmed and is not the same any more waits for
// a person again. What is out stays as it went.
func Save(ctx context.Context, post *models.Post, draft *Draft) (*Whole, error) {
	var whole *Whole
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		isNew := post.ID == 0
		if !isNew {
			now, err := Posts(ctx).WhereEq("id", post.ID).First(ctx)
			if err != nil {
				return err
			}
			*post = now
		}
		if err := draft.checkFiles(ctx); err != nil {
			return err
		}
		title := short(strings.TrimSpace(draft.Title), 200)
		if title == "" {
			title = headline(draft.Text)
		}
		values := db.Values{
			"customer_id": draft.Customer, "title": title, "text": draft.Text, "files": db.NewJSON(draft.Files), "publish_at": draft.PublishAt, "updated_by": tenant.Author(ctx),
		}
		if draft.Files == nil {
			values["files"] = db.NewJSON([]models.PostMedia{})
		}
		moved := !same(post.CustomerID, draft.Customer)
		if isNew {
			post.CustomerID, post.Title, post.Text, post.PublishAt, post.Files = draft.Customer, title, draft.Text, draft.PublishAt, values["files"].(db.JSON[[]models.PostMedia])
			post.Status, post.CreatedBy, post.UpdatedBy = models.PostDraft, tenant.Author(ctx), tenant.Author(ctx)
			if err := tenant.Create(ctx, post); err != nil {
				return err
			}
		}
		if err := place(ctx, post, draft, moved); err != nil {
			return err
		}
		if !isNew {
			if err := model.Update(ctx, post, values); err != nil {
				return err
			}
		}
		var err error
		if whole, err = Open(ctx, post); err != nil {
			return err
		}
		if err := whole.undo(ctx); err != nil {
			return err
		}
		event := webhooks.PostChanged
		if isNew {
			event = webhooks.PostCreated
		}
		tell(ctx, event, post, nil)

		return nil
	})

	return whole, err
}

// headline is what the calendar calls a post without a title.
func headline(text string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(text), "\n")

	return short(strings.TrimSpace(first), 80)
}

func (d *Draft) checkFiles(ctx context.Context) error {
	names := map[string]bool{}
	for _, one := range d.Files {
		names[one.File] = true
	}
	if len(names) != len(d.Files) {
		return refuse("files", "distinct", "The same file is there twice.")
	}
	if len(names) == 0 {
		return nil
	}
	found, err := Files(ctx).WhereIn("ulid", slices.Collect(maps.Keys(names))).Get(ctx)
	if err != nil {
		return err
	}
	for _, file := range found {
		// The files of a customer do not go in the posts of another one.
		if file.CustomerID != nil && !same(file.CustomerID, d.Customer) {
			return refuse("files", "customer", "A file is of another customer.")
		}
	}
	if len(found) != len(names) {
		return refuse("files", "exists", "A file is not there.")
	}

	return nil
}

// place makes the places of a post the ones of the draft.
func place(ctx context.Context, post *models.Post, draft *Draft, moved bool) error {
	if len(draft.Places) > maxPlaces {
		return refuse("places", "max", "The post goes to too many profiles.")
	}
	had, err := tenant.Query[models.PostTarget](ctx).WhereEq("post_id", post.ID).Get(ctx)
	if err != nil {
		return err
	}
	isOut := func(t *models.PostTarget) error {
		if t.IsOut() {
			return api.Fail(http.StatusConflict, api.PostIsOut, "This post is out in one of its places, which stays as it is.", map[string]string{"profile": t.ProfileName})
		}

		return nil
	}
	for i := range had {
		// The network is still asked whether it has this content, so it cannot be another one.
		if had[i].Status == models.PostPublishing || had[i].Status == models.PostUnknown {
			return isOut(&had[i])
		}
	}
	stays := map[int64]bool{}
	seen := map[string]bool{}
	for _, wanted := range draft.Places {
		if seen[wanted.Profile] {
			return refuse("places", "distinct", "The same profile is there twice.")
		}
		seen[wanted.Profile] = true
		profile, err := Profiles(ctx).WhereEq("ulid", wanted.Profile).First(ctx)
		if db.IsNotFound(err) {
			return refuse("places", "exists", "There is no such profile.")
		}
		if err != nil {
			return err
		}
		if !same(profile.CustomerID, draft.Customer) {
			return refuse("places", "customer", "A profile is of another customer.")
		}
		network := social.Find(profile.Network)
		if network == nil || network.Rule(social.Kind(wanted.Kind)) == nil {
			return refuse("places", "kind", "The network has no post of this kind.")
		}
		options := wanted.Options
		if options == nil {
			options = map[string]string{}
		}
		i := slices.IndexFunc(had, func(t models.PostTarget) bool { return t.PostProfileID != nil && *t.PostProfileID == profile.ID })
		if i < 0 {
			err := tenant.Create(ctx, &models.PostTarget{
				PostID: post.ID, PostProfileID: &profile.ID, Network: profile.Network, ProfileName: profile.Name, Kind: wanted.Kind, Text: wanted.Text,
				Options: db.NewJSON(options), Status: models.PostDraft,
			})
			if err != nil {
				return err
			}

			continue
		}
		target := &had[i]
		stays[target.ID] = true
		if target.Kind == wanted.Kind && sameText(target.Text, wanted.Text) && maps.Equal(target.Options.V, options) {
			continue
		}
		if err := isOut(target); err != nil {
			return err
		}
		if err := model.Update(ctx, target, db.Values{"kind": wanted.Kind, "text": wanted.Text, "options": db.NewJSON(options)}); err != nil {
			return err
		}
	}
	for i := range had {
		target := &had[i]
		// One whose profile is gone cannot be in a draft, so nobody took it out.
		if stays[target.ID] || target.PostProfileID == nil && target.IsOut() {
			continue
		}
		if err := isOut(target); err != nil {
			return err
		}
		if _, err := tenant.Query[models.PostTarget](ctx).WhereEq("id", target.ID).Delete(ctx); err != nil {
			return err
		}
	}
	if moved {
		for i := range had {
			if err := isOut(&had[i]); err != nil {
				return err
			}
		}
	}

	return nil
}

func sameText(a, b *string) bool { return a == b || a != nil && b != nil && *a == *b }

// undo takes back the confirmations and the approval of what is not the same any more.
func (w *Whole) undo(ctx context.Context) error {
	for _, target := range w.Targets {
		if target.Status != models.PostScheduled || *target.PostTarget.Digest == target.Digest {
			continue
		}
		if err := unconfirm(ctx, target.PostTarget); err != nil {
			return err
		}
	}
	if w.Review != "" && (w.ReviewDigest == nil || *w.ReviewDigest != w.Digest) {
		if err := model.Update(ctx, w.Post, db.Values{"review": "", "review_digest": nil}); err != nil {
			return err
		}
	}
	if status := statusOf(w.Targets, w.Review); status != w.Status {
		return model.Update(ctx, w.Post, db.Values{"status": status})
	}

	return nil
}

func unconfirm(ctx context.Context, target *models.PostTarget) error {
	return model.Update(ctx, target, db.Values{
		"status": models.PostDraft, "digest": nil, "confirmed_by": nil, "confirmed_at": nil, "held": false, "stage": "", "next_at": nil, "due_at": nil, "error": nil, "error_reason": nil,
	})
}

// Delete takes away a post that is nowhere. One that is out stays, so that people know what was said.
func Delete(ctx context.Context, post *models.Post) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		targets, err := tenant.Query[models.PostTarget](ctx).WhereEq("post_id", post.ID).Get(ctx)
		if err != nil {
			return err
		}
		for _, target := range targets {
			if target.IsOut() {
				return api.Fail(http.StatusConflict, api.PostIsOut, "This post is out in one of its places, which stays as it is.", map[string]string{"profile": target.ProfileName})
			}
		}
		tell(ctx, webhooks.PostDeleted, post, nil)
		_, err = tenant.Query[models.Post](ctx).WhereEq("id", post.ID).Delete(ctx)

		return err
	})
}

// tell lets other systems know. The words of a post do not go: whoever wants them asks for it.
func tell(ctx context.Context, event string, post *models.Post, details map[string]any) {
	webhooks.Emit(ctx, event, webhooks.Subject{Kind: audit.Post, ULID: post.ULID, Name: post.Title, URL: webhooks.Page(ctx, "/posts/"+post.ULID)}, details)
}
