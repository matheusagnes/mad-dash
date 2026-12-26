package outside

import (
	"context"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/audit"
	"app/models"
	"app/tenant"
)

// Made is what an account opened to people outside, and that works without it.
type Made struct {
	PublicLinks []MadeLink `json:"publicLinks"`
	EmbedTokens int        `json:"embedTokens"`
	// EmbedTokensUntil is when the last of the tokens ends, or nil without any.
	EmbedTokensUntil *string `json:"embedTokensUntil"`
}

type MadeLink struct {
	Dashboard string  `json:"dashboard"` // its ulid, or empty for a timeline
	Timeline  *string `json:"timeline,omitzero"`
	Name      string  `json:"name"`
	Widget    *string `json:"widget"` // its ulid, for a link to one card
	CreatedAt *string `json:"createdAt"`
}

// linksOf has the ones that are over too, because one more day brings them back.
func linksOf(ctx context.Context, user int64) *model.Builder[models.PublicLink] {
	return standing(tenant.Query[models.PublicLink](ctx)).WhereEq("created_by", user)
}

func tokensOf(ctx context.Context, user int64) *model.Builder[models.EmbedToken] {
	return tenant.Query[models.EmbedToken](ctx).WhereEq("issued_by", user).WhereNull("revoked_at").Where("expires_at", ">", date.Now(ctx))
}

// MadeBy lists it. A dashboard in the trash counts, because its link comes back with it.
func MadeBy(ctx context.Context, user int64) (*Made, error) {
	links, err := linksOf(ctx, user).OrderByDesc("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	var ids, others []int64
	for _, link := range links {
		if link.TimelineID != nil {
			others = append(others, *link.TimelineID)
		} else {
			ids = append(ids, *link.DashboardID)
		}
	}
	boards, err := tenant.Query[models.Dashboard](ctx).WhereIn("id", ids).Get(ctx)
	if err != nil {
		return nil, err
	}
	byID := map[int64]*models.Dashboard{}
	for i := range boards {
		byID[boards[i].ID] = &boards[i]
	}
	happened, err := tenant.WithTrash[models.Timeline](ctx).WhereIn("id", others).Get(ctx)
	if err != nil {
		return nil, err
	}
	timelines := map[int64]*models.Timeline{}
	for i := range happened {
		timelines[happened[i].ID] = &happened[i]
	}
	made := &Made{PublicLinks: make([]MadeLink, len(links))}
	for i, link := range links {
		made.PublicLinks[i] = MadeLink{Widget: link.WidgetULID, CreatedAt: api.Time(&link.CreatedAt)}
		if link.TimelineID != nil {
			t := timelines[*link.TimelineID]
			made.PublicLinks[i].Timeline, made.PublicLinks[i].Name = &t.ULID, t.Name
		} else {
			board := byID[*link.DashboardID]
			made.PublicLinks[i].Dashboard, made.PublicLinks[i].Name = board.ULID, board.Name
		}
	}
	count, err := tokensOf(ctx, user).Count(ctx)
	if err != nil || count == 0 {
		return made, err
	}
	last, err := tokensOf(ctx, user).OrderByDesc("expires_at").First(ctx)
	made.EmbedTokens, made.EmbedTokensUntil = int(count), api.Time(&last.ExpiresAt)

	return made, err
}

// WithdrawBy ends all of it, for good.
func WithdrawBy(ctx context.Context, user int64) error {
	now := date.Now(ctx)
	links, err := linksOf(ctx, user).Get(ctx)
	if err != nil {
		return err
	}
	for _, link := range links {
		what := shown{card: text(link.WidgetULID)}
		if link.TimelineID != nil {
			t, err := tenant.WithTrash[models.Timeline](ctx).WhereEq("id", *link.TimelineID).First(ctx)
			if err != nil {
				return err
			}
			what.timeline = &t
		} else {
			board, err := tenant.WithTrash[models.Dashboard](ctx).WhereEq("id", *link.DashboardID).First(ctx)
			if err != nil {
				return err
			}
			what.board = &board
		}
		if err := what.record(ctx, models.LinkClosed, audit.Details{}); err != nil {
			return err
		}
	}
	if _, err := linksOf(ctx, user).Update(ctx, db.Values{"enabled": false, "revoked_at": now}); err != nil {
		return err
	}
	_, err = tokensOf(ctx, user).Update(ctx, db.Values{"revoked_at": now})

	return err
}
