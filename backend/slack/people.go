package slack

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strconv"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/date"
	"go.laravel.com/model"

	"app/models"
	"app/tenant"
)

// CodeLasts is for how long a code of the studio works, once.
const CodeLasts = 10 * time.Minute

var isCode = regexp.MustCompile(`^[A-Z2-7]{12}$`)

func codeKey(app int64, code string) string {
	sum := sha256.Sum256([]byte(code))

	return "slack-code:" + strconv.FormatInt(app, 10) + ":" + hex.EncodeToString(sum[:])
}

// Code is what the member of the request sends to the app in Slack to say who they are. It goes from
// here to there, and never the other way: a link that Slack gave could be sent to somebody else, who
// would lend their access by opening it.
func Code(ctx context.Context, app *models.SlackApp) (string, error) {
	code := rand.Text()[:12]

	return code, cache.Put(ctx, codeKey(app.ID, code), tenant.UserID(ctx), CodeLasts)
}

// join takes a code that somebody of Slack sent, and tells whether it was good.
func join(ctx context.Context, app *models.SlackApp, member, code string) (bool, error) {
	user, found, err := cache.Pull[int64](ctx, codeKey(app.ID, code))
	if !found || err != nil {
		return false, err
	}
	// One of here is one of there.
	if _, err := people(app).WhereGroup(func(q *model.Builder[models.SlackPerson]) *model.Builder[models.SlackPerson] {
		return q.WhereEq("user_id", user).OrWhereEq("member", member)
	}).Delete(ctx); err != nil {
		return false, err
	}

	return true, model.Create(ctx, &models.SlackPerson{
		OrganizationID: app.OrganizationID, SlackAppID: app.ID, UserID: user, Member: member, CreatedAt: date.Now(ctx),
	})
}

func people(app *models.SlackApp) *model.Builder[models.SlackPerson] {
	return tenant.Unscoped[models.SlackPerson]("an app is of one organization").WhereEq("slack_app_id", app.ID)
}

// Me is who the member of the request is in Slack, or nil.
func Me(ctx context.Context) (*models.SlackPerson, error) {
	return one(tenant.Query[models.SlackPerson](ctx).WhereEq("user_id", tenant.UserID(ctx)).First(ctx))
}

// Leave forgets it.
func Leave(ctx context.Context) error {
	_, err := tenant.Query[models.SlackPerson](ctx).WhereEq("user_id", tenant.UserID(ctx)).Delete(ctx)

	return err
}
