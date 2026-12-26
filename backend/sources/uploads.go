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

// OwnFile is where the product keeps the spreadsheets that the people of the organization
// send. It may not exist yet.
func (d *Databases) OwnFile(ctx context.Context) string {
	return filepath.Join(d.settings.Uploads, "org_"+strings.ToLower(tenant.Organization(ctx).ULID)+".sqlite")
}

// SampleFile is where the example of an organization is. Its rows are the same for all.
func (d *Databases) SampleFile(ctx context.Context) string {
	return filepath.Join(filepath.Dir(d.settings.Uploads), "samples", "org_"+strings.ToLower(tenant.Organization(ctx).ULID)+".sqlite")
}

// DemoFile is a database of the organization that the seeders make.
func (d *Databases) DemoFile(name string) string {
	return filepath.Join(filepath.Dir(d.settings.Uploads), "demo", name+".sqlite")
}

// AllowsFiles tells whether this installation reads SQLite files at all.
func (d *Databases) AllowsFiles() bool { return d.settings.AllowSQLite }

// leaveOthersAlone refuses the file of another organization, whatever way the path takes to
// it, and before that organization has one: its spreadsheets could come later.
func (d *Databases) leaveOthersAlone(ctx context.Context, to transport.Source) error {
	if to.Engine != transport.SQLite || !holds(d.settings.Uploads, to.Database) || d.isOwn(ctx, to.Database) {
		return nil
	}

	return invalid("SQLite database path is outside the allowed directory.")
}

func (d *Databases) isOwn(ctx context.Context, path string) bool {
	own := d.OwnFile(ctx)
	if strings.EqualFold(resolved(path), resolved(own)) {
		return true
	}
	ours, err := os.Stat(own)
	if err != nil {
		return false
	}
	found, err := os.Stat(path)

	return err == nil && os.SameFile(found, ours)
}

// RemoveUpload deletes the file behind a data source that was erased, when the product
// made it and nothing else reads it. A file that somebody connected to is not ours.
func (d *Databases) RemoveUpload(ctx context.Context, source *models.DataSource) error {
	if source.Engine != transport.SQLite || text(source.Database) != d.OwnFile(ctx) {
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
