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
	Dashboard string  `json:"dashboard"` // its ulid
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
	ids := make([]int64, len(links))
	for i, link := range links {
		ids[i] = link.DashboardID
	}
	boards, err := tenant.Query[models.Dashboard](ctx).WhereIn("id", ids).Get(ctx)
	if err != nil {
		return nil, err
	}
	byID := map[int64]*models.Dashboard{}
	for i := range boards {
		byID[boards[i].ID] = &boards[i]
	}
	made := &Made{PublicLinks: make([]MadeLink, len(links))}
	for i, link := range links {
		board := byID[link.DashboardID]
		made.PublicLinks[i] = MadeLink{board.ULID, board.Name, link.WidgetULID, api.Time(&link.CreatedAt)}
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
		board, err := tenant.WithTrash[models.Dashboard](ctx).WhereEq("id", link.DashboardID).First(ctx)
		if err != nil {
			return err
		}
		if err := record(ctx, models.LinkClosed, &board, text(link.WidgetULID), audit.Details{}); err != nil {
			return err
		}
	}
	if _, err := linksOf(ctx, user).Update(ctx, db.Values{"enabled": false, "revoked_at": now}); err != nil {
		return err
	}
	_, err = tokensOf(ctx, user).Update(ctx, db.Values{"revoked_at": now})

	return err
}
