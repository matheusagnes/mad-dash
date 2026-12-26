package outside

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/models"
	"app/services"
	"app/tenant"
)

// Visited counts somebody who opened the page of a link, once for a while in each browser.
// Teams are the organizations that people use in that browser: whoever made the link opens it
// to see how it looks, and that is not a visit. The address of the visitor is not kept.
func (v *Visit) Visited(ctx context.Context, browser string, teams []string) error {
	settings := services.From(ctx).Settings
	if v.LinkID == 0 || !settings.Usage.Enabled || slices.Contains(teams, tenant.Organization(ctx).ULID) {
		return nil
	}
	who := sha256.Sum256(fmt.Appendf(nil, "%s %d %s", settings.Key, v.LinkID, browser))
	first, err := cache.Add(ctx, "link-visit:"+hex.EncodeToString(who[:]), true, cmp.Or(settings.Usage.Window, time.Second))
	if err != nil || !first {
		return err
	}
	_, err = tenant.Query[models.PublicLink](ctx).WhereEq("id", v.LinkID).
		Update(ctx, db.Values{"visits": db.Raw("visits + 1"), "last_visited_at": date.Now(ctx)})

	return err
}
