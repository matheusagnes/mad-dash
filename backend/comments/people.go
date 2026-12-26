package comments

import (
	"context"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/tenant"
)

// MaxMentions is how many people one comment may call.
const MaxMentions = 20

// A search for somebody to mention looks at a few, for each one takes some queries.
const looked, listed = 24, 8

// as is what another member would see of a conversation now, or nil when they would not read it.
func as(ctx context.Context, member *models.Membership, thread *models.Comment, board string) (*View, error) {
	member.Organization = tenant.Organization(ctx)
	ctx = tenant.WithMembership(ctx, member)
	view, err := Of(ctx, board, false)
	if err != nil {
		if isRefusal(err) {
			return nil, nil
		}

		return nil, err
	}
	if view.External && !view.IsShared(thread) {
		return nil, nil
	}
	if stands, err := view.stands(ctx, thread.About); err != nil || stands == hidden {
		return nil, err
	}

	return view, nil
}

func members(ctx context.Context) *model.Builder[models.Membership] {
	return tenant.People(ctx).WhereNull("deactivated_at").
		WhereIn("user_id", db.Table("users").WhereNull("deactivated_at").Select("id")).With("user")
}

// People are some members who could read a conversation, by a part of their name. The thread is
// one that may not be written yet.
func (v *View) People(ctx context.Context, thread *models.Comment, search string) ([]models.User, error) {
	named := db.Table("users").WhereContainsIf(search != "", "name", search).Select("id")
	candidates, err := members(ctx).WhereIn("user_id", named).WhereNotIn("user_id", []any{tenant.UserID(ctx)}).OrderBy("id").Limit(looked).Get(ctx)
	if err != nil {
		return nil, err
	}
	found := []models.User{}
	for i := range candidates {
		if len(found) == listed {
			break
		}
		if view, err := as(ctx, &candidates[i], thread, v.Board.ULID); err != nil {
			return nil, err
		} else if view != nil {
			found = append(found, *candidates[i].User)
		}
	}

	return found, nil
}

// Outsiders are the ones of these people who would not read the conversation, or are nobody here.
func (v *View) Outsiders(ctx context.Context, thread *models.Comment, ulids []string) ([]string, error) {
	mentioned, err := members(ctx).WhereIn("user_id", db.Table("users").WhereIn("ulid", ulids).Select("id")).Get(ctx)
	if err != nil {
		return nil, err
	}
	out := slices.Clone(ulids)
	for i := range mentioned {
		view, err := as(ctx, &mentioned[i], thread, v.Board.ULID)
		if err != nil {
			return nil, err
		}
		if view != nil {
			out = slices.DeleteFunc(out, func(ulid string) bool { return ulid == mentioned[i].User.ULID })
		}
	}

	return out, nil
}

// Outside are the users who are people of the customers.
func Outside(ctx context.Context) ([]int64, error) {
	return tenant.Query[models.Membership](ctx).WhereEq("external", true).Pluck[int64](ctx, "user_id")
}
