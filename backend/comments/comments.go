// Package comments is what people write to each other about a dashboard. Whoever reads the
// dashboard reads its comments, but for the ones about a card that they may not see. The people
// of a customer only read the conversations that somebody chose to share with that customer.
package comments

import (
	"context"
	"errors"
	"maps"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/boards"
	"app/content"
	"app/customers"
	"app/engine/failure"
	"app/models"
	"app/permissions"
	"app/tenant"
)

// View is what one member may read of the comments of a dashboard.
type View struct {
	Board *models.Dashboard
	// Edits tells whether the member writes the dashboard, and so looks after its comments.
	Edits bool
	// Customer is whose the dashboard is, or nil.
	Customer *models.Customer
	External bool // the member is of the customer
	document *boards.Document
	may      *permissions.Permissions
	// abouts has what is known of each card and note, by the id.
	abouts map[string]standing
	names  map[string]string // of the cards
}

type standing int

const (
	hidden standing = iota
	gone            // from the dashboard, which only who writes it is told
	shown
)

// Of finds the dashboard as the member of the context reads it, or its draft.
func Of(ctx context.Context, ulid string, draft bool) (*View, error) {
	may, err := permissions.Of(ctx)
	if err != nil {
		return nil, err
	}
	board, err := content.Find[models.Dashboard](ctx, may, ulid)
	if err != nil {
		return nil, err
	}
	v := &View{
		Board: board, Edits: may.EditContent(permissions.Place{Collection: board.CollectionID}),
		External: may.External(), may: may, abouts: map[string]standing{"": shown}, names: map[string]string{},
	}
	if v.Customer, err = customers.Of(ctx, board.CollectionID); err != nil {
		return nil, err
	}
	if v.External && v.Customer == nil {
		return nil, api.NotFound() // several customers may read it, and none knows of the others
	}
	v.document, err = boards.Open(ctx, may, board, draft)

	return v, err
}

// stands tells what the member knows of a card or a note.
func (v *View) stands(ctx context.Context, about string) (standing, error) {
	if known, ok := v.abouts[about]; ok {
		return known, nil
	}
	found, err := v.standsOutside(ctx, about)
	if err != nil {
		return hidden, err
	}
	for _, item := range v.document.Layout.Items {
		if item.Note != nil && item.ID == about && !item.Closed {
			found = shown
		}
		if item.Card == nil || item.Widget != about {
			continue
		}
		card, err := v.document.Card(ctx, about)
		if card != nil && !card.Seen(v.may) {
			found = hidden

			break
		}
		if err != nil && !isRefusal(err) {
			return hidden, err
		}
		if err == nil {
			found, v.names[about] = shown, card.Name
		}
	}
	v.abouts[about] = found

	return found, nil
}

// standsOutside is what is known of something that is not on the dashboard, which may be a card
// that the member never could see.
func (v *View) standsOutside(ctx context.Context, about string) (standing, error) {
	if !v.Edits {
		return hidden, nil
	}
	card, err := tenant.WithTrash[models.Widget](ctx).WhereEq("ulid", about).First(ctx)
	if db.IsNotFound(err) {
		return gone, nil // a note
	}
	if err != nil {
		return hidden, err
	}
	if !v.may.SeeContent(permissions.Place{Collection: card.CollectionID, Source: &card.DataSourceID}) {
		return hidden, nil
	}
	v.names[about] = card.Name

	return gone, nil
}

// isRefusal tells that an error is an answer about access, or about what is not there.
func isRefusal(err error) bool {
	_, refused := errors.AsType[*api.Error](err)
	_, failed := errors.AsType[*failure.Error](err)

	return refused || failed || db.IsNotFound(err)
}

// Knows tells whether the member sees what a comment would be about.
func (v *View) Knows(ctx context.Context, about string) (bool, error) {
	found, err := v.stands(ctx, about)

	return found == shown, err
}

// IsGone tells that what a conversation was about is not on the dashboard any more.
func (v *View) IsGone(about string) bool { return v.abouts[about] == gone }

// NameOf is the one of a card, and empty for anything else.
func (v *View) NameOf(about string) string { return v.names[about] }

// IsShared tells whether the people of the customer read a conversation.
func (v *View) IsShared(c *models.Comment) bool {
	return c.CustomerID != nil && v.Customer != nil && *c.CustomerID == v.Customer.ID
}

// Threads are the first comments of the conversations that the member may read.
func (v *View) Threads(ctx context.Context) (*model.Builder[models.Comment], error) {
	abouts, err := v.first(ctx).Distinct().Pluck[string](ctx, "about")
	if err != nil {
		return nil, err
	}
	for _, about := range abouts {
		if _, err := v.stands(ctx, about); err != nil {
			return nil, err
		}
	}
	known := slices.DeleteFunc(slices.Collect(maps.Keys(v.abouts)), func(about string) bool { return v.abouts[about] == hidden })

	return v.first(ctx).WhereIn("about", known), nil
}

func (v *View) first(ctx context.Context) *model.Builder[models.Comment] {
	query := v.within(ctx).WhereNull("parent_id")
	if v.External {
		query = query.WhereEq("customer_id", v.Customer.ID)
	}

	return query
}

// Find gives a comment with the one that began its conversation, which may be itself.
func (v *View) Find(ctx context.Context, ulid string) (found, thread *models.Comment, err error) {
	one, err := v.within(ctx).WhereEq("ulid", ulid).First(ctx)
	if err != nil {
		return nil, nil, err
	}
	first := one.ID
	if one.ParentID != nil {
		first = *one.ParentID
	}
	threads, err := v.Threads(ctx)
	if err != nil {
		return nil, nil, err
	}
	root, err := threads.WhereEq("id", first).First(ctx)
	if one.ParentID == nil {
		return &root, &root, err
	}

	return &one, &root, err
}

// Replies are the answers in these conversations, the oldest first.
func (v *View) Replies(ctx context.Context, threads ...int64) ([]models.Comment, error) {
	return v.within(ctx).WhereIn("parent_id", threads).With("author").OrderBy("id").Get(ctx)
}

func (v *View) within(ctx context.Context) *model.Builder[models.Comment] {
	return tenant.Query[models.Comment](ctx).WhereEq("dashboard_id", v.Board.ID)
}
