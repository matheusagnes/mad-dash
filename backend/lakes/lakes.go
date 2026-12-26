// Package lakes copies tables of the customers to the lake of the organization: which ones,
// when, and how each copy goes. ../../lake keeps them.
package lakes

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"log/slog"
	"net/http"
	"slices"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/engine/lake"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/services"
	"app/tenant"
)

// Must gives the engine, or tells what is missing in this installation.
func Must(ctx context.Context) (*lake.Client, error) {
	if engine := services.From(ctx).Lake; engine != nil {
		return engine, nil
	}

	return nil, api.Fail(http.StatusServiceUnavailable, api.LakeOff, "This installation has no lake. Whoever runs it can turn it on with MD_LAKE_SOCKET.")
}

// Source gives a data source that may be copied by the member. A copy has every row, so nobody
// whose rows are restricted makes one, and a source with rules for its rows has none.
func Source(ctx context.Context, may *permissions.Permissions, ulid string) (*models.DataSource, error) {
	source, err := tenant.Query[models.DataSource](ctx).WhereEq("ulid", ulid).First(ctx)
	if err != nil {
		return nil, err
	}
	if err := may.MustEdit(models.DataSourceSubject, source.ID); err != nil {
		return nil, err
	}
	if source.RowSecurityEnabled {
		return nil, rowaccess.Refused("row_scope_not_copied")
	}
	if err := rowaccess.MustReadAll(ctx, &source); err != nil {
		return nil, err
	}

	return &source, nil
}

// Tables are the ones that the member may know of: the ones of the sources that they see, and
// none when their rows are restricted.
func Tables(ctx context.Context, may *permissions.Permissions) (*model.Builder[models.LakeTable], error) {
	allowed, err := rowaccess.MayUseCopies(ctx)
	if err != nil {
		return nil, err
	}
	query := tenant.Query[models.LakeTable](ctx).WhereEq("generated", false)
	if !allowed {
		return query.WhereNull("id"), nil
	}

	return permissions.Except(query, may, models.DataSourceSubject, "data_source_id"), nil
}

// Find gives a table to who may see it.
func Find(ctx context.Context, may *permissions.Permissions, ulid string) (*models.LakeTable, error) {
	query, err := Tables(ctx, may)
	if err != nil {
		return nil, err
	}
	table, err := query.WhereEq("ulid", ulid).First(ctx)

	return &table, err
}

// Change is Find for who is going to change it.
func Change(ctx context.Context, may *permissions.Permissions, ulid string) (*models.LakeTable, error) {
	table, err := Find(ctx, may, ulid)
	if err != nil {
		return nil, err
	}

	return table, may.MustEdit(models.DataSourceSubject, table.DataSourceID)
}

// Home is the data source that people read the copies through, or nil before the first table.
func Home(ctx context.Context) (*models.DataSource, error) {
	home, err := tenant.Query[models.DataSource](ctx).WhereEq("engine", models.LakeEngine).First(ctx)
	if db.IsNotFound(err) {
		return nil, nil
	}

	return &home, err
}

// open makes it. Whoever calls has the lock of the organization.
func open(ctx context.Context) error {
	home, err := Home(ctx)
	if err != nil || home != nil {
		return err
	}

	return tenant.Create(ctx, &models.DataSource{
		Name: "Lake", Engine: models.LakeEngine, Mode: "direct", ReadOnly: true, Status: "unknown", CreatedBy: tenant.Author(ctx),
	})
}

// tell writes down again what the lake has, for whoever looks for a table or asks the assistant.
// Queries do not need it.
func tell(ctx context.Context) {
	home, err := Home(ctx)
	if err == nil && home != nil {
		err = services.From(ctx).Databases.Remember(ctx, home)
	}
	if err != nil {
		slog.WarnContext(ctx, "The list of the tables of the lake is not up to date.", "error", err)
	}
}

// Of is how a database may be read. One that nobody changed may be read at any hour.
func Of(ctx context.Context, source int64) (*models.LakeSource, error) {
	found, err := tenant.Query[models.LakeSource](ctx).WhereEq("data_source_id", source).First(ctx)
	if db.IsNotFound(err) {
		return &models.LakeSource{DataSourceID: source}, nil
	}

	return &found, err
}

// SaveSource changes how a database may be read. A run that is going on sees it in its next part.
func SaveSource(ctx context.Context, source, perSecond, maxBytes int64, hours *lake.Window) (*models.LakeSource, error) {
	var stored *db.JSON[lake.Window]
	if hours != nil {
		stored = new(db.NewJSON(*hours))
	}
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		count, err := tenant.Query[models.LakeSource](ctx).WhereEq("data_source_id", source).
			Update(ctx, db.Values{"rows_per_second": perSecond, "max_bytes": maxBytes, "hours": stored})
		if err != nil || count > 0 {
			return err
		}

		return tenant.Create(ctx, &models.LakeSource{DataSourceID: source, RowsPerSecond: perSecond, MaxBytes: maxBytes, Hours: stored})
	})
	if err != nil {
		return nil, err
	}

	return Of(ctx, source)
}

// hider treats what is personal with a key that only this organization has.
func hider(ctx context.Context) *lake.Hider {
	of := func(key string) []byte {
		made := hmac.New(sha256.New, []byte(key))
		made.Write([]byte("the codes of the lake of " + tenant.Organization(ctx).ULID))

		return made.Sum(nil)
	}
	settings := services.From(ctx).Settings
	hide := &lake.Hider{Key: of(settings.Key)}
	for _, key := range settings.PreviousKeys {
		hide.Before = append(hide.Before, of(key))
	}

	return hide
}

// knows tells whether one of the keys that made some codes is still here.
func knows(hide *lake.Hider, prints []string) bool {
	return slices.ContainsFunc(hide.Prints(), func(print string) bool { return slices.Contains(prints, print) })
}

// hasCodes tells whether the table keeps codes in the place of values.
func hasCodes(table *models.LakeTable) bool {
	return slices.ContainsFunc(table.Columns.V, func(column lake.Column) bool { return column.Treatment == lake.Code })
}

// otherCodes tells whether the codes of the table are the ones of another key: the new ones would
// not be equal to them, so all of it has to be copied again.
func otherCodes(ctx context.Context, table *models.LakeTable) bool {
	return hasCodes(table) && table.CodedWith != nil && *table.CodedWith != hider(ctx).Prints()[0]
}

// Forget is for a source that is not the same database any more, or whose rows nobody may
// copy: the next copy of its tables is a whole one.
func Forget(ctx context.Context, source *models.DataSource) error {
	values := db.Values{"mark": nil, "past_from": date.Now(ctx)}
	if source.RowSecurityEnabled {
		// The next tidying deletes the tables that were never published.
		values["published_at"], values["rows"], values["bytes"], values["fields"] = nil, nil, nil, nil
	}
	count, err := tenant.Query[models.LakeTable](ctx).WhereEq("data_source_id", source.ID).Update(ctx, values)
	if err == nil && count > 0 {
		tell(ctx)
	}

	return err
}

// Around gives the last run of each table, and the ULID of each source.
func Around(ctx context.Context, tables []models.LakeTable) (last map[int64]*models.LakeRun, sources map[int64]string, err error) {
	last, sources = map[int64]*models.LakeRun{}, map[int64]string{}
	if len(tables) == 0 {
		return last, sources, nil
	}
	var ids, from []int64
	for i := range tables {
		from = append(from, tables[i].DataSourceID)
		if tables[i].LastRunID != nil {
			ids = append(ids, *tables[i].LastRunID)
		}
	}
	runs, err := tenant.Query[models.LakeRun](ctx).WhereIn("id", ids).Get(ctx)
	if err != nil {
		return nil, nil, err
	}
	for i := range runs {
		last[runs[i].LakeTableID] = &runs[i]
	}
	found, err := tenant.WithTrash[models.DataSource](ctx).WhereIn("id", from).Get(ctx)
	for i := range found {
		sources[found[i].ID] = found[i].ULID
	}

	return last, sources, err
}
