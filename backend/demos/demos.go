// Package demos makes and erases the organizations of the public demonstration, one for
// each visitor.
package demos

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/models"
	"app/permissions"
	"app/samples"
	"app/services"
	"app/tenant"
	"app/tokens"
)

type Visit struct {
	Token   string
	User    *models.User
	Session *models.DemoSession
}

// Start makes an organization with the example of a small business and somebody to edit it.
// It ends the previous demonstration of the visitor, which goes on when this one fails.
func Start(ctx context.Context, locale string, previous *models.DemoSession) (*Visit, error) {
	// One at a time, or together they would go over how many there may be.
	var visit *Visit
	err := cache.Lock("demo:provision", time.Minute).BlockRun(ctx, 5*time.Second, func(ctx context.Context) error {
		if _, err := Prune(ctx, 10); err != nil {
			slog.WarnContext(ctx, "A demonstration that is over cannot be erased.", "error", err)
		}
		count, err := sessions().Count(ctx)
		if err != nil {
			return err
		}
		if previous != nil {
			count--
		}
		if count >= services.From(ctx).Settings.DemoSessions {
			return busy("The demonstration is at capacity. Please try again later.", "demo_capacity")
		}
		visit, err = provision(ctx, locale, previous)

		return err
	})
	if _, waited := errors.AsType[*cache.LockTimeoutError](err); waited {
		return nil, busy("Another example is being prepared. Please try again shortly.", "demo_busy")
	}

	return visit, err
}

func provision(ctx context.Context, locale string, previous *models.DemoSession) (*Visit, error) {
	in := services.From(ctx)
	visit, file := &Visit{}, ""
	err := db.Transaction(ctx, func(ctx context.Context) error {
		now := date.Now(ctx)
		if previous != nil {
			if err := end(ctx, previous, now); err != nil {
				return err
			}
		}
		settings, err := json.Marshal(map[string]string{"locale": locale})
		if err != nil {
			return err
		}
		identity, expires := strings.ToLower(models.NewULID(ctx)), now.Add(in.Settings.DemoLasts)
		organization := &models.Organization{Name: "Demo", Slug: "demo-" + identity, Settings: new(string(settings))}
		if err := model.Create(ctx, organization); err != nil {
			return err
		}
		name := "Visitante"
		switch locale {
		case "en":
			name = "Visitor"
		case "fr":
			name = "Visiteur"
		}
		user := &models.User{
			Name: name, Email: identity + "@demo.invalid", Locale: locale,
			CurrentOrganizationID: &organization.ID, DemoExpiresAt: &expires,
		}
		if err := model.Create(ctx, user); err != nil {
			return err
		}
		membership := &models.Membership{OrganizationID: organization.ID, UserID: user.ID, Role: models.Editor, JoinedAt: &now}
		if err := model.Create(ctx, membership); err != nil {
			return err
		}
		membership.Organization = organization
		ctx = tenant.WithMembership(ctx, membership)
		may, err := permissions.Of(ctx)
		if err != nil {
			return err
		}
		file = in.Databases.SampleFile(ctx)
		sample, err := samples.Install(ctx, in.Databases, may, locale)
		if err != nil {
			return err
		}
		session := &models.DemoSession{
			OrganizationID: organization.ID, UserID: user.ID, DatabasePath: file,
			DashboardULID: sample.Dashboard.ULID, ExpiresAt: expires,
		}
		if err := model.Create(ctx, session); err != nil {
			return err
		}
		token, err := tokens.Issue(ctx, user, tokens.Session{Method: models.ByDemo, Until: &expires})
		*visit = Visit{token, user, session}

		return err
	})
	if err != nil && file != "" {
		os.Remove(file)
	}

	return visit, err
}

func end(ctx context.Context, session *models.DemoSession, now time.Time) error {
	found, err := sessions().WhereEq("id", session.ID).LockForUpdate().First(ctx)
	if db.IsNotFound(err) || err == nil && !found.ExpiresAt.After(now) {
		return api.Fail(http.StatusUnauthorized, api.AuthUnauthenticated, "Start a new demonstration session.", map[string]string{"reason": "demo_expired"})
	}
	if err != nil {
		return err
	}
	if err := model.Update(ctx, &found, db.Values{"expires_at": now}); err != nil {
		return err
	}
	if _, err := model.Query[models.User]().WhereEq("id", found.UserID).Update(ctx, db.Values{"demo_expires_at": now}); err != nil {
		return err
	}

	return tokens.RevokeAll(ctx, found.UserID)
}

// Prune erases some of the demonstrations that are over, the oldest first, and counts them.
func Prune(ctx context.Context, most int) (count int, failed error) {
	over, err := sessions().Where("expires_at", "<=", date.Now(ctx)).OrderBy("id").Limit(most).Get(ctx)
	if err != nil {
		return 0, err
	}
	for _, session := range over {
		erased, err := erase(ctx, session.ID)
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("demonstration %d: %w", session.ID, err))
		}
		if erased {
			count++
		}
	}

	return count, failed
}

// erase only touches an organization that belongs to one visitor and nobody else.
func erase(ctx context.Context, id int64) (erased bool, err error) {
	err = db.Transaction(ctx, func(ctx context.Context) error {
		now := date.Now(ctx)
		session, err := sessions().WhereEq("id", id).LockForUpdate().First(ctx)
		if db.IsNotFound(err) || err == nil && session.ExpiresAt.After(now) {
			return nil
		}
		if err != nil {
			return err
		}
		user, err := model.Find[models.User](ctx, session.UserID)
		if err != nil {
			return err
		}
		others, err := tenant.Unscoped[models.Membership]("whoever else is in the organization of a visitor").
			WhereEq("organization_id", session.OrganizationID).Where("user_id", "<>", user.ID).Exists(ctx)
		if err != nil {
			return err
		}
		elsewhere, err := tenant.Unscoped[models.Membership]("the other organizations of a visitor").
			WhereEq("user_id", user.ID).Where("organization_id", "<>", session.OrganizationID).Exists(ctx)
		if err != nil {
			return err
		}
		if user.DemoExpiresAt == nil || user.DemoExpiresAt.After(now) || others || elsewhere {
			return nil
		}
		organization, err := model.Find[models.Organization](ctx, session.OrganizationID)
		if err != nil {
			return err
		}

		if err := tokens.RevokeAll(ctx, user.ID); err != nil {
			return err
		}
		// The history has no link to the organization in the database.
		if _, err := tenant.Unscoped[models.QueryRun]("the history of a visitor who left").
			WhereEq("organization_id", organization.ID).Delete(ctx); err != nil {
			return err
		}
		if _, err := db.Table("organizations").WhereEq("id", organization.ID).Delete(ctx); err != nil {
			return err
		}
		if _, err := db.Table("users").WhereEq("id", user.ID).Delete(ctx); err != nil {
			return err
		}
		// Nobody can open it any more. A file that cannot be deleted keeps the rest, to try
		// again later.
		databases := services.From(ctx).Databases
		if err := databases.Copies(&organization).Remove(); err != nil {
			return err
		}
		file := databases.SampleFile(tenant.WithOrganization(ctx, &organization))
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		erased = true

		return nil
	})

	return erased, err
}

func sessions() *model.Builder[models.DemoSession] {
	return tenant.Unscoped[models.DemoSession]("the demonstrations of every visitor")
}

func busy(message, reason string) error {
	return api.Fail(http.StatusTooManyRequests, api.RateLimitExceeded, message, map[string]string{"reason": reason})
}
