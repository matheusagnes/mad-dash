package dashboards

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http"
	"strconv"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/boards"
	"app/catalog"
	"app/content"
	"app/engine/kit"
	"app/engine/meaning"
	enginemodel "app/engine/model"
	"app/engine/sqlgen"
	"app/input"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/semantic"
	"app/services"
	"app/tenant"
)

type xrayRun struct {
	Dashboard        string         `json:"dashboard"`
	Dataset          *string        `json:"dataset"`
	DatasetGenerated bool           `json:"datasetGenerated"`
	SourceTable      *string        `json:"sourceTable"`
	Widgets          jsontext.Value `json:"widgets"`
	CreatedAt        *string        `json:"createdAt"`
	CanDiscard       bool           `json:"canDiscard"`
}

// ShowXray tells what was made together with a dashboard, or null when somebody made it by
// hand. Whoever may not see the model does not learn which table it reads.
func ShowXray(r *web.Request) *web.Response {
	board, may, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	run, err := tenant.Query[models.XrayRun](r).WhereEq("dashboard_id", board.ID).First(r)
	if db.IsNotFound(err) {
		return api.OK(nil)
	}
	if err != nil {
		return web.Fail(err)
	}
	var dataset *models.Dataset
	if run.DatasetID != nil {
		found, err := content.Query[models.Dataset](r, may).WhereEq("id", *run.DatasetID).First(r)
		if err != nil && !db.IsNotFound(err) {
			return web.Fail(err)
		}
		if err == nil {
			dataset = &found
		}
	}

	shown := describeRun(&run, board, dataset)
	shown.CanDiscard = mayDiscard(r, &run) && may.EditContent(permissions.Place{Collection: board.CollectionID})

	return api.OK(shown)
}

// mayDiscard tells who does. Deleting a dashboard is for administrators, and an X-ray also
// for who made it.
func mayDiscard(ctx context.Context, run *models.XrayRun) bool {
	return tenant.Role(ctx).Includes(models.Admin) || run.CreatedBy != nil && *run.CreatedBy == tenant.UserID(ctx)
}

func describeRun(run *models.XrayRun, board *models.Dashboard, dataset *models.Dataset) xrayRun {
	shown := xrayRun{
		Dashboard: board.ULID, DatasetGenerated: run.DatasetGenerated,
		Widgets: jsontext.Value(run.WidgetULIDs), CreatedAt: api.Time(&run.CreatedAt),
		CanDiscard: true, // to who made it
	}
	if dataset != nil {
		shown.Dataset, shown.SourceTable = &dataset.ULID, run.SourceTable
	}

	return shown
}

// StoreXray makes a dashboard out of a table, with a model for it, or out of a model.
func StoreXray(r *web.Request) *web.Response {
	data, may, err := read(r,
		input.F("datasource", "sometimes|nullable|string|max:64"),
		input.F("table", "sometimes|nullable|string|max:191"),
		input.F("dataset", "sometimes|nullable|string|max:64"),
		input.F("name", "sometimes|nullable|string|max:120"),
		input.F("modelName", "sometimes|nullable|string|max:120"),
		input.F("labels", "sometimes|array"),
		input.F("labels.*", "string|max:60"),
	)
	if err != nil {
		return web.Fail(err)
	}
	var x *xray
	switch {
	case data.String("dataset") != "":
		x, err = xrayOfModel(r, may, data.String("dataset"))
	case data.String("datasource") != "" && data.String("table") != "":
		x, err = xrayOfTable(r, may, data)
	default:
		err = api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed,
			"Send either {dataset} or {datasource, table}.", map[string]string{"field": "table"})
	}
	if err != nil {
		return web.Fail(err)
	}

	label := func(name string) string { return data.String("labels." + name) }
	cards := kit.Xray(x.subject, kit.XrayWords{
		KPIs: label("kpis"), RowCount: label("rowCount"), OverTime: label("overTime"), By: label("by"), Sample: label("sample"),
	}, services.From(r).Settings.Xray)
	if cards, err = boards.Drawable(r, cards, x.dataset, x.source); err != nil {
		return web.Fail(err)
	}
	if len(cards) == 0 {
		return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed,
			"X-ray could not build a single valid card for this data.", map[string]string{"reason": "xray_not_applicable"}))
	}

	board := models.Dashboard{Name: cmp.Or(data.String("name"), x.name)}
	err = db.Transaction(r, func(ctx context.Context) error {
		if x.run.DatasetGenerated {
			if err := semantic.Create(ctx, x.dataset); err != nil {
				return err
			}
		}
		widgets, err := boards.Build(ctx, &board, cards, x.dataset, x.source)
		if err != nil {
			return err
		}
		written, err := json.Marshal(widgets)
		if err != nil {
			return err
		}
		x.run.DashboardID, x.run.DatasetID, x.run.WidgetULIDs, x.run.CreatedBy = board.ID, &x.dataset.ID, string(written), tenant.Author(ctx)

		return tenant.Create(ctx, &x.run)
	})
	if err != nil {
		return web.Fail(err)
	}

	return draft(r, may, &board, func(shown any) *web.Response {
		return api.WithMeta(shown, map[string]xrayRun{"xray": describeRun(&x.run, &board, x.dataset)}).WithStatus(http.StatusCreated)
	})
}

type xray struct {
	source  *models.DataSource
	dataset *models.Dataset
	subject kit.Subject
	name    string
	run     models.XrayRun
}

func xrayOfModel(ctx context.Context, may *permissions.Permissions, ulid string) (*xray, error) {
	dataset, err := content.Find[models.Dataset](ctx, may, ulid)
	if err != nil {
		return nil, err
	}
	source, err := tenant.Query[models.DataSource](ctx).WhereEq("id", dataset.DataSourceID).First(ctx)
	if db.IsNotFound(err) {
		err = api.Fail(http.StatusUnprocessableEntity, api.DatasourceInvalid, "The model's data source no longer exists.")
	}
	if err != nil {
		return nil, err
	}
	if err := may.MustAsk(source.ID, false); err != nil {
		return nil, err
	}
	m, err := semantic.Open(dataset)
	if err != nil {
		return nil, err
	}
	known, err := rowaccess.Known(ctx, source)
	if err != nil {
		return nil, err
	}
	definition, _ := semantic.Known(m, known[source.ID])

	return &xray{source: &source, dataset: dataset, name: dataset.Name, subject: kit.Subject{Fields: definition.Fields, Metrics: definition.Metrics}}, nil
}

func xrayOfTable(r *web.Request, may *permissions.Permissions, data input.Data) (*xray, error) {
	source, table, known, err := catalog.Find(r, may, data.String("datasource"), data.String("table"))
	if err != nil {
		return nil, err
	}
	if err := may.MustAsk(source.ID, false); err != nil {
		return nil, err
	}
	seen, ranges, err := sampled(r, source, table, known)
	if err != nil {
		return nil, err
	}
	words := catalog.Words{
		RowCount: data.String("labels.rowCount"), Sum: data.String("labels.sum"), Avg: data.String("labels.avg"), Of: data.String("labels.of"),
	}
	definition, err := known.Define(table, ranges, words.Or(catalog.English), services.From(r).Settings.Currency)
	if err != nil {
		return nil, err
	}
	name := known.Table(table.TableTitle).Title()
	x := &xray{
		source: source, name: name, run: models.XrayRun{DatasetGenerated: true, SourceTable: &table.TableTitle},
		dataset: &models.Dataset{DataSourceID: source.ID, Name: cmp.Or(data.String("modelName"), name)},
		subject: kit.Subject{Fields: definition.Fields, Metrics: definition.Metrics, Columns: seen},
	}
	// SQL has no rules for rows, so nobody restricted could read it, and it would show the
	// columns that somebody hid.
	if !source.RowSecurityEnabled && known.HiddenColumns(table.TableTitle) == 0 && may.MustAsk(source.ID, true) == nil {
		if x.subject.SampleSQL, err = sqlgen.AllOf(table.TableTitle, source.Engine); err != nil {
			return nil, err
		}
	}

	return x, semantic.DefineFrom(x.dataset, *definition, source.Engine)
}

// sampled profiles the table. Without a profile there is an X-ray too, that knows less.
func sampled(ctx context.Context, source *models.DataSource, table *models.BrowseTable, known *catalog.Metadata) (map[string]kit.Seen, map[string]meaning.Range, error) {
	profile := &catalog.Profile{}
	if catalog.IsTableName(table.TableTitle) { // otherwise there will be no model either
		var err error
		prober := &catalog.Prober{
			Databases: services.From(ctx).Databases, Source: source, Table: table, Metadata: known, Limits: services.From(ctx).Settings.Probe,
		}
		if profile, err = prober.Profile(ctx, false); err != nil {
			return nil, nil, err
		}
	}
	columns, err := table.Columns()
	if err != nil {
		return nil, nil, err
	}
	seen, ranges := map[string]kit.Seen{}, map[string]meaning.Range{}
	for _, column := range columns {
		seen[column.Name] = kit.Seen{Native: column.Type, Key: column.Meaning().Key}
	}
	for _, column := range profile.Columns {
		one := seen[column.Name]
		one.Distinct, one.Min, one.Max = column.DistinctCount, column.Min, column.Max
		one.Empty = column.SampledRows > 0 && column.NonNull != nil && *column.NonNull == 0
		seen[column.Name] = one
		if column.Type == string(enginemodel.Number) {
			lowest, isLow := number(column.Min)
			highest, isHigh := number(column.Max)
			if isLow && isHigh {
				ranges[column.Name] = meaning.Range{Min: lowest, Max: highest}
			}
		}
	}

	return seen, ranges, nil
}

func number(cell any) (float64, bool) {
	switch n := cell.(type) {
	case int64:
		return float64(n), true
	case float64:
		return n, true
	case string: // a decimal
		n64, err := strconv.ParseFloat(n, 64)

		return n64, err == nil
	}

	return 0, false
}

// DestroyXray moves to the trash what an X-ray made: the widgets, the dashboard, and the
// model when it was made too and nothing else uses it by now.
func DestroyXray(r *web.Request) *web.Response {
	board, may, err := editable(r)
	if err != nil {
		return web.Fail(err)
	}
	run, err := tenant.Query[models.XrayRun](r).WhereEq("dashboard_id", board.ID).First(r)
	if err != nil {
		return web.Fail(err)
	}
	if !mayDiscard(r, &run) {
		return web.Fail(api.Fail(http.StatusForbidden, api.AuthForbidden, "Only who made this X-ray, or an administrator, may discard it.",
			map[string]string{"reason": "xray_of_somebody_else"}))
	}
	var ulids []string
	if err := json.Unmarshal([]byte(run.WidgetULIDs), &ulids); err != nil {
		return web.Fail(err)
	}
	err = db.Transaction(r, func(ctx context.Context) error {
		widgets, err := tenant.Query[models.Widget](ctx).WhereIn("ulid", ulids).OrderBy("id").Get(ctx)
		if err != nil {
			return err
		}
		for i := range widgets {
			w := &widgets[i]
			if err := may.MustEditContent(permissions.Place{Collection: w.CollectionID, Source: &w.DataSourceID}); err != nil {
				return err
			}
			if err := boards.DeleteWidget(ctx, may, w); err != nil {
				return err
			}
		}
		if err := model.Update(ctx, board, db.Values{"deleted_at": date.Now(ctx), "deleted_by": tenant.UserID(ctx)}); err != nil {
			return err
		}
		if run.DatasetGenerated && run.DatasetID != nil {
			if err := discardModel(ctx, may, *run.DatasetID); err != nil {
				return err
			}
		}

		return model.Delete(ctx, &run)
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func discardModel(ctx context.Context, may *permissions.Permissions, id int64) error {
	used, err := tenant.Query[models.Widget](ctx).WhereEq("dataset_id", id).Exists(ctx)
	if err != nil || used {
		return err
	}
	dataset, err := tenant.Query[models.Dataset](ctx).WhereEq("id", id).First(ctx)
	if db.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := may.MustEditContent(permissions.Place{Collection: dataset.CollectionID, Source: &dataset.DataSourceID}); err != nil {
		return err
	}

	return semantic.Delete(ctx, &dataset)
}
