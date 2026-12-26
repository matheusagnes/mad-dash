package uploads

import (
	"context"
	"maps"
	"slices"

	"go.laravel.com/model"

	"app/api"
	"app/audit"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/tenant"
)

// Sent is a table that came from files.
type Sent struct {
	Name string
	Rows int
	Last models.UploadImport
}

// Tables are the ones that somebody sent and that are still there, by name.
func (s *Store) Tables(ctx context.Context, source *models.DataSource) ([]Sent, error) {
	imported, err := rowaccess.Imported(ctx, source)
	if err != nil || len(imported) == 0 {
		return nil, err
	}
	last, err := tenant.Query[models.UploadImport](ctx).WhereIn("id", slices.Collect(maps.Values(imported))).OrderBy("table_name").Get(ctx)
	if err != nil {
		return nil, err
	}
	var tables []Sent
	for i := range last {
		existing, err := s.file(ctx).existing(ctx, last[i].Imported)
		if err != nil {
			return nil, err
		}
		if existing != nil {
			tables = append(tables, Sent{Name: last[i].Imported, Rows: existing.Rows, Last: last[i]})
		}
	}

	return tables, nil
}

// Drop deletes a table for good, with its history. The check comes when nobody else can change the
// tables any more.
func (s *Store) Drop(ctx context.Context, may *permissions.Permissions, name string, check func(ctx context.Context, source *models.DataSource) error) error {
	source, err := s.MustImport(ctx, may)
	if err != nil {
		return err
	}
	if source == nil {
		return api.NotFound()
	}
	details := audit.Details{"table": name}
	err = audit.Change(ctx, models.UploadDeleted, audit.OfDataSource(source), details, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		tables, err := s.Tables(ctx, source)
		if err != nil {
			return err
		}
		at := slices.IndexFunc(tables, func(table Sent) bool { return table.Name == name })
		if at < 0 {
			return api.NotFound()
		}
		details["rows"] = tables[at].Rows
		if err := check(ctx, source); err != nil {
			return err
		}
		// Without its imports no answer that was kept is found again, and no rule opens a table with
		// this name before somebody sends it.
		_, err = tenant.Query[models.UploadImport](ctx).WhereEq("table_name", name).WhereEq("storage_fingerprint", *tables[at].Last.StorageFingerprint).Delete(ctx)
		if err != nil {
			return err
		}
		if _, err := model.Query[models.DataSourceSchema]().WhereEq("data_source_id", source.ID).Delete(ctx); err != nil {
			return err
		}

		return s.file(ctx).forget(ctx, Forgotten{Table: name})
	})
	if err != nil {
		return err
	}
	s.readAgain(ctx, source)

	return nil
}
