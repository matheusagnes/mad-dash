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
	"app/audit"
	"app/boards"
	"app/models"
	"app/permissions"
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
// new. There is only one: another address would break the copies that people have. AI and
// downloads are nil to leave them as they are. A new one is without AI, and lets others
// download when who makes it may.
func Publicize(ctx context.Context, board *models.Dashboard, ai, downloads *bool) (link *models.PublicLink, created bool, err error) {
	err = boards.Alone(ctx, board, func(ctx context.Context) error {
		if link, err = Link(ctx, board); err != nil {
			return err
		}
		if link != nil {
			changes := db.Values{}
			if ai != nil && *ai != link.AIEnabled {
				changes["ai_enabled"] = *ai
			}
			if downloads != nil && *downloads != link.DownloadsEnabled {
				changes["downloads_enabled"] = *downloads
			}
			if len(changes) == 0 {
				return nil
			}
			if err := model.Update(ctx, link, changes); err != nil {
				return err
			}

			return audit.Record(ctx, models.LinkChanged, audit.OfDashboard(board), choices(link))
		}
		if downloads == nil {
			may, err := permissions.MayDownload(ctx)
			if err != nil {
				return err
			}
			downloads = &may
		}
		secret := make([]byte, 32)
		_, _ = rand.Read(secret) // never fails
		link = &models.PublicLink{
			DashboardID: board.ID, Token: hex.EncodeToString(secret), Enabled: true,
			AIEnabled: ai != nil && *ai, DownloadsEnabled: *downloads, CreatedBy: tenant.Author(ctx),
		}
		created = true

		if err := tenant.Create(ctx, link); err != nil {
			return err
		}

		return audit.Record(ctx, models.LinkOpened, audit.OfDashboard(board), choices(link))
	})

	return link, created, err
}

func choices(link *models.PublicLink) audit.Details {
	return audit.Details{"ai": link.AIEnabled, "downloads": link.DownloadsEnabled}
}

// Withdraw makes every link of a dashboard stop working, for good.
func Withdraw(ctx context.Context, board *models.Dashboard) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		closed, err := withdraw(ctx, board)
		if err != nil || closed == 0 {
			return err
		}

		return audit.Record(ctx, models.LinkClosed, audit.OfDashboard(board), nil)
	})
}

func withdraw(ctx context.Context, board *models.Dashboard) (int64, error) {
	return tenant.Query[models.PublicLink](ctx).WhereEq("dashboard_id", board.ID).WhereNull("revoked_at").
		Update(ctx, db.Values{"enabled": false, "revoked_at": date.Now(ctx)})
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

// AgainWithLink enters with a link that somebody used before, if it still works.
func AgainWithLink(ctx context.Context, id int64) (context.Context, error) {
	return enter(ctx, "id", id)
}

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
		Reader: usage.Reader{Channel: models.PublicChannel, LinkID: link.ID}, Dashboard: board, AI: link.AIEnabled, Downloads: link.DownloadsEnabled,
	}), nil
}
