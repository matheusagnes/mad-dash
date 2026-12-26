package outside

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"regexp"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/boards"
	"app/models"
	"app/tenant"
	"app/usage"
)

var linkToken = regexp.MustCompile(`\A[0-9a-f]{64}\z`)

// Link is the one that works, or nil.
func Link(ctx context.Context, board *models.Dashboard) (*models.PublicLink, error) {
	link, err := working(tenant.Query[models.PublicLink](ctx)).WhereEq("dashboard_id", board.ID).OrderByDesc("id").First(ctx)
	if db.IsNotFound(err) {
		return nil, nil
	}

	return &link, err
}

func working(links *model.Builder[models.PublicLink]) *model.Builder[models.PublicLink] {
	return links.WhereEq("enabled", true).WhereNull("revoked_at")
}

// Publicize returns the link of a dashboard that was already offered, and whether it is
// new. There is only one: another address would break the copies that people have. AI is
// nil to leave the assistant as it is.
func Publicize(ctx context.Context, board *models.Dashboard, ai *bool) (link *models.PublicLink, created bool, err error) {
	err = boards.Alone(ctx, board, func(ctx context.Context) error {
		if link, err = Link(ctx, board); err != nil {
			return err
		}
		if link != nil {
			if ai == nil {
				return nil
			}

			return model.Update(ctx, link, db.Values{"ai_enabled": *ai})
		}
		secret := make([]byte, 32)
		_, _ = rand.Read(secret) // never fails
		link = &models.PublicLink{
			DashboardID: board.ID, Token: hex.EncodeToString(secret), Enabled: true,
			AIEnabled: ai != nil && *ai, CreatedBy: tenant.Author(ctx),
		}
		created = true

		return tenant.Create(ctx, link)
	})

	return link, created, err
}

// Withdraw makes every link of a dashboard stop working, for good.
func Withdraw(ctx context.Context, board *models.Dashboard) error {
	_, err := tenant.Query[models.PublicLink](ctx).WhereEq("dashboard_id", board.ID).WhereNull("revoked_at").
		Update(ctx, db.Values{"enabled": false, "revoked_at": date.Now(ctx)})

	return err
}

// EnterWithLink returns the context of the visit that a link allows. Whatever is wrong with
// it, it does not exist.
func EnterWithLink(ctx context.Context, token string) (context.Context, error) {
	token = strings.ToLower(token)
	if !linkToken.MatchString(token) {
		return nil, api.NotFound()
	}

	return enter(ctx, "token", token)
}

// Again enters with a link that somebody used before, if it still works.
func Again(ctx context.Context, id int64) (context.Context, error) { return enter(ctx, "id", id) }

func enter(ctx context.Context, column string, value any) (context.Context, error) {
	link, err := working(tenant.Unscoped[models.PublicLink]("the link says which organization it is of")).WhereEq(column, value).First(ctx)
	if err != nil {
		return nil, err
	}
	organization, board, err := find(ctx, link.OrganizationID, "id", link.DashboardID, "id")
	if err != nil {
		return nil, err
	}

	return Enter(ctx, organization, &Visit{
		Reader: usage.Reader{Channel: models.PublicChannel, LinkID: link.ID}, Dashboard: board, AI: link.AIEnabled,
	}), nil
}
