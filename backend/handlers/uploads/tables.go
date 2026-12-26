package uploads

import (
	"context"
	"net/http"

	"go.laravel.com/web"

	"app/api"
	"app/handlers/lineage"
	"app/input"
	"app/models"
	"app/permissions"
)

type table struct {
	Name     string                     `json:"name"`
	RowCount int                        `json:"rowCount"`
	Last     models.UploadImportSummary `json:"lastImport"`
	UsedBy   *lineage.Readers           `json:"usedBy"`
}

// IndexTables has the tables that came from files, and what reads each one.
func IndexTables(r *web.Request) *web.Response {
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	source, err := store(r).Source(r, may)
	if err != nil {
		return web.Fail(err)
	}
	shown := []table{}
	if source == nil {
		return api.OK(shown)
	}
	tables, err := store(r).Tables(r, source)
	if err != nil {
		return web.Fail(err)
	}
	names := make([]string, len(tables))
	for i := range tables {
		names[i] = tables[i].Name
	}
	readers, err := lineage.ReadersOf(r, may, source, names...)
	if err != nil {
		return web.Fail(err)
	}
	for i := range tables {
		one := &tables[i]
		shown = append(shown, table{one.Name, one.Rows, one.Last.Summary(), readers[one.Name]})
	}

	return api.OK(shown)
}

// DestroyTable deletes a table that came from files. It cannot be undone.
func DestroyTable(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("anyway", "sometimes|boolean")); err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	name := r.PathValue("table")
	err = store(r).Drop(r, may, name, func(ctx context.Context, source *models.DataSource) error {
		if data.Bool("anyway") {
			return nil
		}
		readers, err := lineage.ReadersOf(ctx, may, source, name)
		if err != nil {
			return err
		}
		if used := readers[name]; len(used.Items) > 0 || used.Hidden > 0 {
			return api.Fail(http.StatusConflict, api.UploadsTableInUse, "Something reads this table, and would stop working.", map[string]any{"usedBy": used})
		}

		return nil
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}
