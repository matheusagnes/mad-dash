// Package boards keeps what people look at, the widgets and the dashboards they are on,
// and draws them.
package boards

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/engine/dashboard"
	"app/engine/ordered"
	"app/engine/sqlgen"
	"app/engine/widget"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/semantic"
	"app/tenant"
)

// Define puts in the widget a spec that somebody sent, after checking that it can be asked
// to the database. The model is nil for a SELECT of its own.
func Define(ctx context.Context, w *models.Widget, kind string, written any, dataset *models.Dataset, source *models.DataSource) error {
	spec, err := check(ctx, kind, written, dataset, source)
	if err != nil {
		return err
	}
	stored, err := json.Marshal(spec)
	if err != nil {
		return err
	}
	w.Kind, w.Spec, w.DataSourceID, w.DatasetID = kind, string(stored), source.ID, nil
	if dataset != nil {
		w.DatasetID = &dataset.ID
	}
	w.SpecHash, err = hash(stored)

	return err
}

func check(ctx context.Context, kind string, written any, dataset *models.Dataset, source *models.DataSource) (*widget.Spec, error) {
	var m *sqlgen.Model
	if dataset != nil {
		var err error
		if m, err = openFor(ctx, dataset, source); err != nil {
			return nil, err
		}
	}

	return widget.ParseFor(widget.Kind(kind), written, m, source.Engine)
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

// SaveWidget writes what is different in edited.
func SaveWidget(ctx context.Context, w, edited *models.Widget) error {
	return model.Update(ctx, w, db.Values{
		"name": edited.Name, "description": edited.Description, "collection_id": edited.CollectionID,
		"kind": edited.Kind, "spec": edited.Spec, "spec_hash": edited.SpecHash,
		"dataset_id": edited.DatasetID, "data_source_id": edited.DataSourceID,
	})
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
		params = append(params, Param{param.Name, cmp.Or(param.Label, param.Name), cmp.Or(param.Kind, "search"), string(param.Type)})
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
			params = append(params, Param{param.Name, param.Name, "search", string(param.Type)})
		}
	}

	return params, nil
}
