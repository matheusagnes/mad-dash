package sources

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"app/engine/transport"
	"app/models"
	"app/tenant"
)

// written tells apart what the file of the accounts had at two times, for the answers that
// are kept. It is empty for any other source.
func (d *Databases) written(ctx context.Context, source *models.DataSource) string {
	if !d.HoldsAccounts(ctx, source) {
		return ""
	}
	at := ""
	for _, part := range []string{"", "-wal"} {
		if file, err := os.Stat(*source.Database + part); err == nil {
			at += fmt.Sprint(file.ModTime().UnixNano(), "/", file.Size(), " ")
		}
	}

	return at
}

// OwnFile is where the product keeps the spreadsheets that the people of the organization
// send. It may not exist yet.
func (d *Databases) OwnFile(ctx context.Context) string {
	return filepath.Join(d.settings.Uploads, "org_"+strings.ToLower(tenant.Organization(ctx).ULID)+".sqlite")
}

// AccountsFile is where the product keeps what it reads from the accounts of a source: ads,
// shops, spreadsheets of others. Each source has a file of its own, because the source is what
// people have access to.
func (d *Databases) AccountsFile(ctx context.Context, source *models.DataSource) string {
	return filepath.Join(d.settings.Uploads, "org_"+strings.ToLower(tenant.Organization(ctx).ULID), strings.ToLower(source.ULID)+".sqlite")
}

// HoldsAccounts tells whether the source is the one of its own file of accounts.
func (d *Databases) HoldsAccounts(ctx context.Context, source *models.DataSource) bool {
	return source.ULID != "" && source.Engine == transport.SQLite && text(source.Database) == d.AccountsFile(ctx, source)
}

// SampleFile is where the example of an organization is. Its rows are the same for all.
func (d *Databases) SampleFile(ctx context.Context) string {
	return filepath.Join(filepath.Dir(d.settings.Uploads), "samples", "org_"+strings.ToLower(tenant.Organization(ctx).ULID)+".sqlite")
}

// EraseFiles deletes every file of an organization that is not there any more.
func (d *Databases) EraseFiles(ctx context.Context) error {
	accounts := filepath.Dir(d.AccountsFile(ctx, &models.DataSource{}))
	failed := errors.Join(d.Copies(tenant.Organization(ctx)).Remove(), os.RemoveAll(accounts))
	for _, file := range []string{d.OwnFile(ctx), d.SampleFile(ctx)} {
		for _, part := range []string{"", "-wal", "-shm"} {
			if err := os.Remove(file + part); err != nil && !errors.Is(err, fs.ErrNotExist) {
				failed = errors.Join(failed, err)
			}
		}
	}

	return failed
}

// DemoFile is a database of the organization that the seeders make.
func (d *Databases) DemoFile(name string) string {
	return filepath.Join(filepath.Dir(d.settings.Uploads), "demo", name+".sqlite")
}

// AllowsFiles tells whether this installation reads SQLite files at all.
func (d *Databases) AllowsFiles() bool { return d.settings.AllowSQLite }

// leaveOthersAlone refuses the file of another organization, whatever way the path takes to
// it, and before that organization has one: its spreadsheets could come later.
//
// The file of the accounts of a source is only for that source, even in the same
// organization: another one could be open to more people.
func (d *Databases) leaveOthersAlone(ctx context.Context, source *models.DataSource, to transport.Source) error {
	if to.Engine != transport.SQLite || !holds(d.settings.Uploads, to.Database) || d.isOwn(ctx, to.Database) || d.HoldsAccounts(ctx, source) {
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
	if source.Engine != transport.SQLite || text(source.Database) != d.OwnFile(ctx) && !d.HoldsAccounts(ctx, source) {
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
