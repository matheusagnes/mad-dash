// Package boards keeps what people look at, the widgets and the dashboards they are on,
// and draws them.
package boards

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"reflect"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/content"
	"app/engine/dashboard"
	"app/engine/modelcode"
	"app/engine/ordered"
	"app/engine/sqlgen"
	"app/engine/widget"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/semantic"
	"app/tenant"
	"app/versions"
)

// Define puts in the widget a spec that somebody sent, after checking that it can be asked
// to the database. The model is nil for a SELECT of its own.
func Define(ctx context.Context, w *models.Widget, kind string, written any, dataset *models.Dataset, source *models.DataSource) error {
	return DefineAmong(ctx, w, kind, written, dataset, source, nil)
}

// DefineAmong is for a card that is about to be saved with others that it may read.
func DefineAmong(ctx context.Context, w *models.Widget, kind string, written any, dataset *models.Dataset, source *models.DataSource, unsaved Unsaved) error {
	card, err := compose(ctx, w, kind, written, dataset, source, unsaved)
	if err != nil {
		return err
	}
	stored, err := json.Marshal(card.Spec)
	if err != nil {
		return err
	}
	w.Kind, w.Spec, w.DataSourceID, w.DatasetID = kind, string(stored), source.ID, nil
	if card.Dataset != nil {
		w.DatasetID = &card.Dataset.ID
	}
	w.SpecHash, err = hash(stored)

	return err
}

// openFor opens a model for somebody who writes with it: the names that are hidden from them
// do not exist.
func openFor(ctx context.Context, dataset *models.Dataset, source *models.DataSource) (*sqlgen.Model, error) {
	m, err := semantic.Open(dataset)
	if err != nil {
		return nil, err
	}
	known, err := rowaccess.Known(ctx, *source)
	if err != nil {
		return nil, err
	}

	if err := m.Closed(known[source.ID]); err != nil {
		return nil, err
	}

	return m.For(known[source.ID]), nil
}

func hash(stored []byte) (string, error) {
	value, err := ordered.Decode(stored)
	if err != nil {
		return "", err
	}

	return ordered.Hash(value)
}

// OnlyThere refuses to file a widget that is only for one dashboard, and goes where it goes.
func OnlyThere() error {
	return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "This widget is only for one dashboard, and goes where it goes.",
		map[string]string{"field": "collectionUlid", "reason": "only_on_dashboard"})
}

// CreateWidget stores a new widget. Without a slug, it gets one of its name.
func CreateWidget(ctx context.Context, w *models.Widget) error {
	w.CreatedBy, w.OwnerID = tenant.Author(ctx), tenant.Author(ctx)
	if err := permissions.MayAsk(ctx, w.DataSourceID, w.Kind == string(widget.SQL)); err != nil {
		return err
	}
	if w.Slug != "" {
		return insertWidget(ctx, w)
	}

	return tenant.CreateWithSlug(ctx, "widgets", w.Name, "card", func(ctx context.Context, slug string) error {
		w.Slug = slug

		return insertWidget(ctx, w)
	})
}

func insertWidget(ctx context.Context, w *models.Widget) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Create(ctx, w); err != nil {
			return err
		}

		return addVersion(ctx, w, nil, nil)
	})
}

// SaveWidget writes what is different in edited.
func SaveWidget(ctx context.Context, w, edited *models.Widget) error {
	return saveWidget(ctx, w, edited, nil)
}

func saveWidget(ctx context.Context, w, edited *models.Widget, restored *int64) error {
	changes, err := compare(w, edited)
	if err != nil {
		return err
	}
	if w.SpecHash != edited.SpecHash || w.Kind != edited.Kind || w.DataSourceID != edited.DataSourceID {
		if err := permissions.MayAsk(ctx, edited.DataSourceID, edited.Kind == string(widget.SQL)); err != nil {
			return err
		}
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		values := db.Values{
			"name": edited.Name, "description": edited.Description, "collection_id": edited.CollectionID, "owner_id": edited.OwnerID,
			"dashboard_id": edited.DashboardID,
			"kind":         edited.Kind, "spec": edited.Spec, "spec_hash": edited.SpecHash, "dataset_id": edited.DatasetID,
		}
		if edited.DataSourceID != w.DataSourceID {
			// Only then: everything may have moved to another connection since the card was read.
			values["data_source_id"] = edited.DataSourceID
		}
		if err := model.Update(ctx, w, values); err != nil || changes == nil {
			return err
		}

		return addVersion(ctx, w, changes, restored)
	})
}

// savedWidget is what a version keeps of a widget.
type savedWidget struct {
	Kind         string         `json:"kind"`
	DatasetID    *int64         `json:"dataset"`
	DataSourceID int64          `json:"source"`
	Spec         jsontext.Value `json:"spec"`
}

func addVersion(ctx context.Context, w *models.Widget, changes []modelcode.Change, restored *int64) error {
	body, err := json.Marshal(savedWidget{w.Kind, w.DatasetID, w.DataSourceID, jsontext.Value(w.Spec)})
	if err != nil {
		return err
	}

	return versions.Add(ctx, &models.ContentVersion{
		SubjectType: models.WidgetKind, SubjectID: w.ID, Name: w.Name, Description: w.Description, Body: string(body), RestoredFrom: restored,
	}, changes)
}

// compare says which parts of a widget are not the same.
func compare(before, after *models.Widget) ([]modelcode.Change, error) {
	var changes []modelcode.Change
	add := func(changed bool, section string) {
		if changed {
			changes = append(changes, modelcode.Change{Section: section})
		}
	}
	add(before.Name != after.Name, "name")
	add(!reflect.DeepEqual(before.Description, after.Description), "description")
	add(!reflect.DeepEqual(before.DatasetID, after.DatasetID) || before.DataSourceID != after.DataSourceID, "source")
	if before.SpecHash == after.SpecHash && before.Kind == after.Kind {
		return changes, nil
	}
	var questions, displays [2]string
	for i, w := range []*models.Widget{before, after} {
		stored, err := ordered.Decode([]byte(w.Spec))
		if err != nil && i == 0 {
			stored = nil // what cannot be read may be replaced
		} else if err != nil {
			return nil, err
		}
		question := &ordered.Map{}
		for key, value := range ordered.Entries(stored) {
			if key != "display" {
				question.Set(key, value)

				continue
			}
			if displays[i], err = ordered.Hash(value); err != nil {
				return nil, err
			}
		}
		if questions[i], err = ordered.Hash(question); err != nil {
			return nil, err
		}
	}
	add(questions[0] != questions[1] || before.Kind != after.Kind, "question")
	add(displays[0] != displays[1], "display")

	return changes, nil
}

// WidgetAt is the widget as it was in a version. Its model and its data source have to be
// there still, and to have all that it used.
func WidgetAt(ctx context.Context, may *permissions.Permissions, w *models.Widget, version *models.ContentVersion) (*models.Widget, error) {
	// Neither what goes nor what comes back can be hidden from whoever does it.
	if _, err := SpecAt(ctx, may, w, version); err != nil {
		return nil, err
	}
	concealed, err := Conceals(ctx, w)
	if err != nil {
		return nil, err
	}
	if concealed {
		return nil, rowaccess.Refused("row_scope_hidden_parts")
	}
	edited := *w
	edited.Name, edited.Description = version.Name, version.Description
	var frozen savedWidget
	if err := json.Unmarshal([]byte(version.Body), &frozen); err != nil {
		return nil, err
	}
	gone := api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The model or the data source of this version is not there any more.",
		map[string]string{"reason": "source_gone"})
	source, err := content.Query[models.DataSource](ctx, may).WhereEq("id", frozen.DataSourceID).First(ctx)
	if db.IsNotFound(err) {
		return nil, gone
	}
	if err != nil {
		return nil, err
	}
	var dataset *models.Dataset
	if frozen.DatasetID != nil {
		found, err := content.Query[models.Dataset](ctx, may).WhereEq("id", *frozen.DatasetID).First(ctx)
		if db.IsNotFound(err) {
			return nil, gone
		}
		if err != nil {
			return nil, err
		}
		dataset = &found
	}
	spec, err := ordered.Decode(frozen.Spec)
	if err != nil {
		return nil, err
	}

	return &edited, Define(ctx, &edited, frozen.Kind, spec, dataset, &source)
}

// RestoreWidget saves what WidgetAt gave.
func RestoreWidget(ctx context.Context, w, edited *models.Widget, version int64) error {
	return saveWidget(ctx, w, edited, &version)
}

// DeleteWidget moves a widget to the trash and takes it out of the drafts that show it.
// The published versions keep it.
func DeleteWidget(ctx context.Context, may *permissions.Permissions, w *models.Widget) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		err := TakeOut(ctx, w.ULID, func(board *models.Dashboard) error {
			if may.EditContent(permissions.Place{Collection: board.CollectionID}) {
				return nil
			}

			return api.Fail(http.StatusForbidden, api.AuthForbidden, "This widget is on a dashboard that you may not change.",
				map[string]string{"requiredPermission": "edit"})
		})
		if err != nil {
			return err
		}

		return model.Update(ctx, w, db.Values{"deleted_at": date.Now(ctx), "deleted_by": tenant.Author(ctx)})
	})
}

// TakeOut takes a widget out of the drafts, those in the trash too. Allow is asked about
// each dashboard before it changes, and may be nil. It has to run in a transaction.
func TakeOut(ctx context.Context, ulid string, allow func(*models.Dashboard) error) error {
	// A layout holds the ULID as text, so the database can find the few that matter.
	holding, err := tenant.WithTrash[models.Dashboard](ctx).WhereRaw("CAST(layout_json AS TEXT) LIKE ?", "%"+ulid+"%").LockForUpdate().Get(ctx)
	if err != nil {
		return err
	}
	for i := range holding {
		board := &holding[i]
		layout, err := layoutOf(board.Layout)
		if err != nil {
			return fmt.Errorf("the dashboard %d: %w", board.ID, err)
		}
		if !layout.Remove(ulid) {
			continue
		}
		if allow != nil {
			if err := allow(board); err != nil {
				return err
			}
		}
		stored, err := json.Marshal(layout)
		if err != nil {
			return err
		}
		if err := model.Update(ctx, board, db.Values{"layout_json": string(stored), "draft_updated_at": date.Now(ctx)}); err != nil {
			return err
		}
	}

	return nil
}

// InTrash counts the widgets of a draft that are in the trash. The dashboard may be there
// too.
func InTrash(ctx context.Context, dashboard int64) (int, error) {
	board, err := tenant.WithTrash[models.Dashboard](ctx).WhereEq("id", dashboard).First(ctx)
	if err != nil {
		return 0, err
	}
	layout, err := layoutOf(board.Layout)
	if err != nil {
		return 0, err
	}
	shown := layout.Widgets()
	if len(shown) == 0 {
		return 0, nil
	}

	return tenant.WithTrash[models.Widget](ctx).WhereIn("ulid", shown).WhereNotNull("deleted_at").Count(ctx)
}

func specOf(kind, stored string) (*widget.Spec, error) {
	value, err := ordered.Decode([]byte(stored))
	if err != nil {
		return nil, err
	}

	return widget.Parse(widget.Kind(kind), value)
}

func layoutOf(stored string) (dashboard.Layout, error) {
	value, err := ordered.Decode([]byte(stored))
	if err != nil {
		return dashboard.Layout{}, err
	}

	return dashboard.ParseLayout(value)
}

func filtersOf(stored string) ([]dashboard.Filter, error) {
	value, err := ordered.Decode([]byte(stored))
	if err != nil {
		return nil, err
	}

	return dashboard.ParseFilters(value)
}

// Param is something that a reader may give a value to.
type Param struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	Kind  string `json:"kind"`
	Type  string `json:"type"`
	// Multiple is a list of values. The options and the default are only in the spec, because
	// they may say things that not every reader knows.
	Multiple bool `json:"multiple,omitzero"`
}

// Params are the ones of the widget, and then the ones in the SQL of its model.
func Params(w *models.Widget, dataset *models.Dataset) ([]Param, error) {
	spec, err := specOf(w.Kind, w.Spec)
	if err != nil {
		return nil, err
	}
	params := []Param{}
	named := map[string]bool{}
	for _, param := range spec.Params {
		params = append(params, Param{param.Name, cmp.Or(param.Label, param.Name), cmp.Or(param.Kind, "search"), string(param.Type), param.Multiple})
		named[param.Name] = true
	}
	if dataset == nil {
		return params, nil
	}
	m, err := semantic.Open(dataset)
	if err != nil {
		return nil, err
	}
	for _, param := range m.Definition().Params {
		if !named[param.Name] {
			params = append(params, Param{param.Name, param.Name, "search", string(param.Type), param.Multiple})
		}
	}

	return params, nil
}

// SpecAt is the spec that a widget had in a version, for who may see what it read then.
func SpecAt(ctx context.Context, may *permissions.Permissions, w *models.Widget, version *models.ContentVersion) (jsontext.Value, error) {
	var frozen savedWidget
	if err := json.Unmarshal([]byte(version.Body), &frozen); err != nil {
		return nil, err
	}
	source, err := tenant.WithTrash[models.DataSource](ctx).WhereEq("id", frozen.DataSourceID).First(ctx)
	if err != nil && !db.IsNotFound(err) {
		return nil, err
	}
	if err == nil && !may.SeeContent(permissions.Place{Source: &source.ID}) {
		return nil, api.NotFound()
	}
	concealed, err := ConcealsAt(ctx, w, version)
	if err != nil {
		return nil, err
	}
	if concealed {
		return nil, rowaccess.Refused("row_scope_hidden_parts")
	}

	return frozen.Spec, nil
}
