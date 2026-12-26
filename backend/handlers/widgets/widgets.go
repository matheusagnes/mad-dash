// Package widgets manages the widgets and draws them.
package widgets

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/boards"
	"app/content"
	"app/engine/dashboard"
	"app/engine/ordered"
	"app/engine/widget"
	"app/input"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/tenant"
)

type summary struct {
	ULID        string              `json:"ulid"`
	Permissions models.Abilities    `json:"permissions"`
	Name        string              `json:"name"`
	Description *string             `json:"description"`
	Kind        string              `json:"kind"`
	Chart       string              `json:"chart,omitzero"` // what it is drawn as
	DataSource  *content.Source     `json:"dataSource"`
	Dataset     *dataset            `json:"dataset"`
	Collection  *content.Collection `json:"collection"`
	// Dashboard is the only one that it is for, null in the library.
	Dashboard *home           `json:"dashboard"`
	Owner     *content.Person `json:"owner"`
	SpecHash  string          `json:"specHash"`
	Params    []boards.Param  `json:"params"`
	CreatedAt *string         `json:"createdAt"`
	UpdatedAt *string         `json:"updatedAt"`
	content.Marks
	// Unreadable is for a widget that cannot be read, or whose model cannot.
	Unreadable bool `json:"unreadable,omitzero"`
	// Spec holds the SQL, which only editors read. It is not in the lists.
	Spec jsontext.Value `json:"spec,omitzero"`
	// Withheld is for a spec that asks for something hidden from this editor.
	Withheld bool `json:"withheld,omitzero"`
}

type home struct {
	ULID string `json:"ulid"`
	Name string `json:"name"`
}

type dataset struct {
	ULID string `json:"ulid"`
	Name string `json:"name"`
}

var kinds = input.In(string(widget.Model), string(widget.SQL), string(widget.Pivot))

func Index(r *web.Request) *web.Response {
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	var home *models.Dashboard
	if ulid := r.URL.Query().Get("dashboard"); ulid != "" {
		if home, err = content.Find[models.Dashboard](r, may, ulid); err != nil {
			return web.Fail(err)
		}
	}
	page, err := content.List(r, may, models.WidgetKind,
		func(data input.Data, query *model.Builder[models.Widget]) *model.Builder[models.Widget] {
			ulids := data.String("ulids")
			switch {
			case home != nil:
				query = query.WhereEq("dashboard_id", home.ID)
			case ulids != "": // whoever knows them wants their names, wherever they are
				query = query.WhereIn("ulid", strings.Split(ulids, ","))
			default:
				query = content.Library(query)
			}
			if kind := data.String("kind"); kind != "" {
				query = query.WhereEq("kind", kind)
			}

			return content.LastChanged(data, query)
		}, input.F("kind", "sometimes|string", kinds), input.F("ulids", "sometimes|nullable|string|max:2700"), input.F("dashboard", "sometimes|string|max:26"))
	if err != nil {
		return web.Fail(err)
	}
	shown, err := summaries(r, may, page.Items()...)
	if err != nil {
		return web.Fail(err)
	}

	return api.Page(page, shown)
}

func Show(r *web.Request) *web.Response {
	w, may, err := find(r)
	if err != nil {
		return web.Fail(err)
	}

	return show(r, may, w, api.OK)
}

func Store(r *web.Request) *web.Response {
	data, may, err := read(r,
		input.F("name", "required|string|max:255"),
		input.F("description", "sometimes|nullable|string|max:2000"),
		input.F("dataSourceUlid", "required_without:datasetUlid|string|max:26"),
		input.F("datasetUlid", "sometimes|nullable|string|max:26"),
		input.F("kind", "required|string", kinds),
		input.F("spec", "required|array"),
		input.F("collectionUlid", "sometimes|nullable|string|max:26"),
		input.F("dashboardUlid", "sometimes|nullable|string|max:26"),
	)
	if err != nil {
		return web.Fail(err)
	}
	folder, err := content.Placed(r, may, data)
	if err != nil {
		return web.Fail(err)
	}
	w := models.Widget{Name: data.String("name"), Description: data.StringOrNil("description"), CollectionID: folder}
	if ulid := data.String("dashboardUlid"); ulid != "" {
		board, err := content.Find[models.Dashboard](r, may, ulid)
		if err != nil {
			return web.Fail(err)
		}
		if err := may.MustEditContent(permissions.Place{Collection: board.CollectionID}); err != nil {
			return web.Fail(err)
		}
		w.DashboardID, w.CollectionID = &board.ID, board.CollectionID
	}
	dataset, source, err := readBy(r, may, data)
	if err != nil {
		return web.Fail(err)
	}
	spec, _ := data.Get("spec")
	if err := boards.Define(r, &w, data.String("kind"), spec, dataset, source); err != nil {
		return web.Fail(err)
	}
	if err := boards.CreateWidget(r, &w); err != nil {
		return web.Fail(err)
	}

	return show(r, may, &w, api.Created)
}

func Update(r *web.Request) *web.Response {
	w, may, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := may.MustEditContent(place(w)); err != nil {
		return web.Fail(err)
	}
	data, _, err := read(r, append(content.MoveFields,
		input.F("name", "sometimes|string|max:255"),
		input.F("description", "sometimes|nullable|string|max:2000"),
		input.F("dataSourceUlid", "sometimes|string|max:26"),
		input.F("datasetUlid", "sometimes|nullable|string|max:26"),
		input.F("kind", "sometimes|string", kinds),
		input.F("spec", "sometimes|array"),
		input.F("ownerUlid", "sometimes|nullable|string|max:26"),
		input.F("dashboardUlid", "sometimes|nullable|string|max:0"), // only out of it, to the library
	)...)
	if err != nil {
		return web.Fail(err)
	}

	edited := *w
	if data.Has("name") {
		edited.Name = data.String("name")
	}
	if data.Has("description") {
		edited.Description = data.StringOrNil("description")
	}
	if data.Has("dashboardUlid") {
		edited.DashboardID = nil
	}
	if edited.DashboardID != nil && data.Has("collectionUlid") {
		return web.Fail(boards.OnlyThere())
	}
	move, err := content.Moved(r, may, data, models.WidgetKind, w.ID, w.CollectionID)
	if err != nil {
		return web.Fail(err)
	}
	edited.CollectionID = move.To
	if edited.OwnerID, err = content.Owned(r, data, w.OwnerID); err != nil {
		return web.Fail(err)
	}
	if data.Has("spec") || data.Has("kind") || data.Has("datasetUlid") || data.Has("dataSourceUlid") {
		if withheld, err := boards.Conceals(r, w); err != nil || withheld {
			return web.Fail(cmp.Or(err, rowaccess.Refused("row_scope_hidden_parts")))
		}
		if err := redefine(r, may, &edited, data); err != nil {
			return web.Fail(err)
		}
	}
	err = move.Write(r, audit.OfWidget(w), func(ctx context.Context) error { return boards.SaveWidget(ctx, w, &edited) })
	if err != nil {
		return web.Fail(err)
	}

	return show(r, may, w, api.OK)
}

// Duplicate makes new cards like several, to put them in another tab of a dashboard that shows
// them already. It gives the new ones by the old.
func Duplicate(r *web.Request) *web.Response {
	data, may, err := read(r, append(content.MoveFields,
		input.F("widgets", fmt.Sprintf("required|list|min:1|max:%d", dashboard.MaxItems)),
		input.F("widgets.*", "required|string|max:26"),
	)...)
	if err != nil {
		return web.Fail(err)
	}
	how := boards.Copying{Confirmed: data.Bool("confirmAccess")}
	if ulid := data.String("collectionUlid"); ulid != "" {
		folder, err := may.Collection(r, ulid)
		if err != nil {
			return web.Fail(err)
		}
		how.Folder = &folder.ID
	}
	made, err := boards.CopyWidgets(r, may, data.Strings("widgets"), how)
	if err != nil {
		return web.Fail(err)
	}

	return api.Created(map[string]any{"copies": made})
}

func Destroy(r *web.Request) *web.Response {
	w, may, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := may.MustEditContent(place(w)); err != nil {
		return web.Fail(err)
	}
	if err := boards.DeleteWidget(r, may, w); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// readBy finds the model and the data source that were sent. The source of a model is the
// one it was made for.
func readBy(ctx context.Context, may *permissions.Permissions, data input.Data) (dataset *models.Dataset, source *models.DataSource, err error) {
	if ulid := data.String("datasetUlid"); ulid != "" {
		if dataset, err = content.Find[models.Dataset](ctx, may, ulid); err != nil {
			return nil, nil, err
		}
	}
	if ulid := data.String("dataSourceUlid"); ulid != "" {
		if source, err = content.Find[models.DataSource](ctx, may, ulid); err != nil {
			return nil, nil, err
		}
	}
	if dataset == nil {
		return nil, source, nil
	}
	if source != nil && source.ID != dataset.DataSourceID {
		return nil, nil, api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed,
			"datasetUlid and dataSourceUlid reference different data sources.", map[string]string{"field": "dataSourceUlid"})
	}
	source, err = sourceOf(ctx, dataset.DataSourceID)

	return dataset, source, err
}

func sourceOf(ctx context.Context, id int64) (*models.DataSource, error) {
	source, err := tenant.Query[models.DataSource](ctx).WhereEq("id", id).First(ctx)
	if web.StatusOf(err) == http.StatusNotFound {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.DatasourceInvalid, "The widget has no usable data source.")
	}

	return &source, err
}

// redefine changes what a widget asks. What was not sent stays.
func redefine(ctx context.Context, may *permissions.Permissions, w *models.Widget, data input.Data) error {
	dataset, source, err := readBy(ctx, may, data)
	if err != nil {
		return err
	}
	if dataset == nil && !data.Has("datasetUlid") && w.DatasetID != nil {
		kept, err := tenant.Query[models.Dataset](ctx).WhereEq("id", *w.DatasetID).First(ctx)
		if err == nil {
			dataset = &kept
		} else if web.StatusOf(err) != http.StatusNotFound {
			return err
		}
	}
	if source == nil {
		id := w.DataSourceID
		if dataset != nil {
			id = dataset.DataSourceID
		}
		if source, err = sourceOf(ctx, id); err != nil {
			return err
		}
	}
	if dataset != nil && dataset.DataSourceID != source.ID {
		return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed,
			"datasetUlid and dataSourceUlid reference different data sources.", map[string]string{"field": "dataSourceUlid"})
	}
	kind := w.Kind
	if data.Has("kind") {
		kind = data.String("kind")
	}
	spec, sent := data.Get("spec")
	if !sent {
		if spec, err = ordered.Decode([]byte(w.Spec)); err != nil {
			return err
		}
	}

	return boards.Define(ctx, w, kind, spec, dataset, source)
}

func read(r *web.Request, fields ...input.Field) (input.Data, *permissions.Permissions, error) {
	data, err := input.Read(r)
	if err != nil {
		return data, nil, err
	}
	data, err = data.Validate(r, fields...)
	if err != nil {
		return data, nil, err
	}
	may, err := permissions.Of(r)

	return data, may, err
}

func find(r *web.Request) (*models.Widget, *permissions.Permissions, error) {
	may, err := permissions.Of(r)
	if err != nil {
		return nil, nil, err
	}
	w, err := content.Find[models.Widget](r, may, r.PathValue("ulid"))

	return w, may, err
}

func place(w *models.Widget) permissions.Place {
	return permissions.Place{Collection: w.CollectionID, Source: &w.DataSourceID}
}

func show(ctx context.Context, may *permissions.Permissions, w *models.Widget, answer func(any) *web.Response) *web.Response {
	shown, err := summaries(ctx, may, *w)
	if err != nil {
		return web.Fail(err)
	}
	if shown[0].Unreadable {
		return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "What is stored of this widget, or of its model, cannot be read.", nil))
	}
	if tenant.Role(ctx).Includes(models.Editor) {
		if shown[0].Withheld, err = boards.Conceals(ctx, w); err != nil {
			return web.Fail(err)
		}
		if !shown[0].Withheld {
			shown[0].Spec = jsontext.Value(w.Spec)
		}
	}

	return answer(shown[0])
}

// chartOf is empty for a spec that cannot be read, which the lists tell in another way.
func chartOf(w *models.Widget) string {
	if w.Kind == string(widget.Pivot) {
		return w.Kind
	}
	var spec struct {
		Display struct {
			Type string `json:"type"`
		} `json:"display"`
	}
	if json.Unmarshal([]byte(w.Spec), &spec) != nil {
		return ""
	}

	return spec.Display.Type
}

// homesOf are the dashboards that the widgets are only for, by id.
func homesOf(ctx context.Context, may *permissions.Permissions, widgets []models.Widget) (map[int64]*home, error) {
	homes := map[int64]*home{}
	for i := range widgets {
		if id := widgets[i].DashboardID; id != nil {
			homes[*id] = &home{}
		}
	}
	if len(homes) == 0 {
		return homes, nil
	}
	found, err := content.Query[models.Dashboard](ctx, may).WhereIn("id", slices.Collect(maps.Keys(homes))).Get(ctx)
	for i := range found {
		homes[found[i].ID] = &home{found[i].ULID, found[i].Name}
	}

	return homes, err
}

func summaries(ctx context.Context, may *permissions.Permissions, widgets ...models.Widget) ([]summary, error) {
	items := make([]content.Item, len(widgets))
	var ids []int64
	for i := range widgets {
		items[i] = content.Item{ID: widgets[i].ID, Place: place(&widgets[i]), Owner: widgets[i].OwnerID}
		if id := widgets[i].DatasetID; id != nil {
			ids = append(ids, *id)
		}
	}
	details, err := content.Describe(ctx, may, models.WidgetKind, items...)
	if err != nil {
		return nil, err
	}
	homes, err := homesOf(ctx, may, widgets)
	if err != nil {
		return nil, err
	}
	datasets := map[int64]*models.Dataset{}
	if len(ids) > 0 {
		found, err := tenant.Query[models.Dataset](ctx).WhereIn("id", ids).Get(ctx)
		if err != nil {
			return nil, err
		}
		for i := range found {
			datasets[found[i].ID] = &found[i]
		}
	}

	enforced, err := rowaccess.Guarded(ctx)
	if err != nil {
		return nil, err
	}

	shown := make([]summary, len(widgets))
	for i := range widgets {
		w := &widgets[i]
		shown[i] = summary{
			ULID: w.ULID, Permissions: details[i].Permissions, Name: w.Name, Description: w.Description, Kind: w.Kind, Chart: chartOf(w),
			DataSource: details[i].DataSource, Collection: details[i].Collection, Owner: details[i].Owner, SpecHash: w.SpecHash,
			CreatedAt: api.Time(&w.CreatedAt), UpdatedAt: api.Time(&w.UpdatedAt), Marks: details[i].Marks,
		}
		if w.DashboardID != nil {
			shown[i].Dashboard = homes[*w.DashboardID]
		}
		var of *models.Dataset
		if w.DatasetID != nil {
			of = datasets[*w.DatasetID]
		}
		// Somebody may see a widget and not the collection that its model is in.
		if of != nil && may.SeeContent(permissions.Place{Collection: of.CollectionID, Source: &of.DataSourceID}) {
			shown[i].Dataset = &dataset{of.ULID, of.Name}
		}
		if shown[i].Params, err = boards.Params(w, of); err != nil {
			tenant.Unreadable(ctx, "widget", w.ID, err)
			shown[i].Params, shown[i].Unreadable = []boards.Param{}, true
		}
		if enforced && len(shown[i].Params) > 0 {
			// A parameter can have the name of the column that it filters.
			concealed, err := boards.Conceals(ctx, w)
			if err != nil {
				return nil, err
			}
			if concealed {
				shown[i].Params = []boards.Param{}
			}
		}
	}

	return shown, nil
}
