package sources

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"app/engine/transport"
	"app/models"
	"app/tenant"
)

// RemoveUpload deletes the file behind a data source that was erased, when the product
// made it and nothing else reads it. A file that somebody connected to is not ours.
func (d *Databases) RemoveUpload(ctx context.Context, source *models.DataSource) error {
	if source.Engine != transport.SQLite || source.Database == nil {
		return nil
	}
	within, err := filepath.Rel(d.settings.Uploads, *source.Database)
	if err != nil || !filepath.IsLocal(within) || within == "." {
		return nil
	}
	used, err := tenant.UnscopedWithTrash[models.DataSource]("a file that any organization reads has to stay, and nobody hears of it").
		WhereEq("database", *source.Database).Exists(ctx)
	if err != nil || used {
		return err
	}
	for _, part := range []string{"", "-wal", "-shm", "-journal"} {
		if err := os.Remove(*source.Database + part); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}

	return nil
}
