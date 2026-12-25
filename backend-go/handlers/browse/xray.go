package browse

import (
	"encoding/json/jsontext"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/api"
	"app/content"
	"app/models"
	"app/permissions"
	"app/tenant"
)

// Xray tells what was made together with a dashboard, or null when somebody made it by
// hand. Whoever may not see the model does not learn which table it reads.
func Xray(r *web.Request) *web.Response {
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	dashboard, err := content.Find[models.Dashboard](r, may, r.PathValue("ulid"))
	if err != nil {
		return web.Fail(err)
	}
	run, err := tenant.Query[models.XrayRun](r).WhereEq("dashboard_id", dashboard.ID).First(r)
	if db.IsNotFound(err) {
		return api.OK(nil)
	}
	if err != nil {
		return web.Fail(err)
	}
	shown := struct {
		Dashboard        string         `json:"dashboard"`
		Dataset          *string        `json:"dataset"`
		DatasetGenerated bool           `json:"datasetGenerated"`
		SourceTable      *string        `json:"sourceTable"`
		Widgets          jsontext.Value `json:"widgets"`
		CreatedAt        *string        `json:"createdAt"`
	}{
		Dashboard: dashboard.ULID, DatasetGenerated: run.DatasetGenerated,
		Widgets: jsontext.Value(run.WidgetULIDs), CreatedAt: api.Time(&run.CreatedAt),
	}
	if run.DatasetID != nil {
		dataset, err := content.Query[models.Dataset](r, may).WhereEq("id", *run.DatasetID).First(r)
		if err != nil && !db.IsNotFound(err) {
			return web.Fail(err)
		}
		if err == nil {
			shown.Dataset, shown.SourceTable = &dataset.ULID, run.SourceTable
		}
	}

	return api.OK(shown)
}
