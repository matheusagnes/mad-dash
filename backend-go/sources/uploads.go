package sources

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"app/engine/transport"
	"app/models"
	"app/tenant"
)

// OwnFile is where the product keeps the tables of the organization that are in no database
// of its own: the spreadsheets that people send, and the copies of models. It may not
// exist yet.
func (d *Databases) OwnFile(ctx context.Context) string {
	return filepath.Join(d.settings.Uploads, "org_"+strings.ToLower(tenant.Organization(ctx).ULID)+".sqlite")
}

// SampleFile is where the example of an organization is. Its rows are the same for all.
func (d *Databases) SampleFile(ctx context.Context) string {
	return filepath.Join(filepath.Dir(d.settings.Uploads), "samples", "org_"+strings.ToLower(tenant.Organization(ctx).ULID)+".sqlite")
}

// DemoFile is the database of the organization that the seeders make.
func (d *Databases) DemoFile() string {
	return filepath.Join(filepath.Dir(d.settings.Uploads), "demo", "sales.sqlite")
}

// AllowsFiles tells whether this installation reads SQLite files at all.
func (d *Databases) AllowsFiles() bool { return d.settings.AllowSQLite }

// leaveOthersAlone refuses a source in the file of another organization, whatever way the
// path takes to it.
func (d *Databases) leaveOthersAlone(ctx context.Context, source *models.DataSource) error {
	if source.Engine != transport.SQLite || source.Database == nil {
		return nil
	}
	file, err := filepath.EvalSymlinks(*source.Database)
	if err != nil {
		return nil // it cannot be opened either
	}
	kept, err := os.Stat(d.settings.Uploads)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	directory, err := os.Stat(filepath.Dir(file))
	if err != nil {
		return err
	}
	if os.SameFile(kept, directory) && filepath.Base(file) != filepath.Base(d.OwnFile(ctx)) {
		return invalid("SQLite database path is outside the allowed directory.")
	}

	return nil
}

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
