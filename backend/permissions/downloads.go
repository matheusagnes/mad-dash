package permissions

import (
	"context"
	"net/http"

	"go.laravel.com/db"

	"app/api"
	"app/models"
	"app/tenant"
)

// MayDownload tells whether the member may take results out in a file. One group that says
// no is enough. Administrators are above it, since they decide it.
func MayDownload(ctx context.Context) (bool, error) {
	if tenant.Role(ctx).Includes(models.Admin) {
		return true, nil
	}
	blocked, err := tenant.Query[models.AccessGroup](ctx).WhereEq("blocks_downloads", true).
		WhereIn("id", db.Table("access_group_members").WhereEq("organization_id", tenant.Organization(ctx).ID).WhereEq("user_id", tenant.UserID(ctx)).Select("access_group_id")).Exists(ctx)

	return !blocked, err
}

func MustDownload(ctx context.Context) error {
	may, err := MayDownload(ctx)
	if err == nil && !may {
		err = NoDownloads()
	}

	return err
}

// NoDownloads is the refusal, for members and visitors alike.
func NoDownloads() error {
	return api.Fail(http.StatusForbidden, api.DownloadForbidden, "Downloading results is turned off here.")
}
