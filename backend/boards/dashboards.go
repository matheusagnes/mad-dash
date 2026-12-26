package boards

import (
	"context"
	"encoding/json/v2"
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/engine/dashboard"
	"app/models"
	"app/tenant"
	"app/webhooks"
)

// Create stores a dashboard with nothing on it. Its address comes from the name, when it has
// none, and stays when the name changes.
func Create(ctx context.Context, board *models.Dashboard) error {
	board.CreatedBy, board.DraftUpdatedAt = tenant.Author(ctx), new(date.Now(ctx))
	if board.Layout == "" {
		if err := Arrange(board, &dashboard.Layout{Tabs: []dashboard.Tab{}, Items: []dashboard.Item{}}, []dashboard.Filter{}); err != nil {
			return err
		}
	}

	if board.Slug != "" {
		return insert(ctx, board)
	}

	return tenant.CreateWithSlug(ctx, "dashboards", board.Name, "dashboard", func(ctx context.Context, slug string) error {
		board.Slug = slug

		return insert(ctx, board)
	})
}

func insert(ctx context.Context, board *models.Dashboard) error {
	if err := tenant.Create(ctx, board); err != nil {
		return err
	}
	tell(ctx, webhooks.DashboardCreated, board)

	return nil
}

// Delete puts a dashboard in the trash.
func Delete(ctx context.Context, board *models.Dashboard) error {
	if err := model.Update(ctx, board, db.Values{"deleted_at": date.Now(ctx), "deleted_by": tenant.UserID(ctx)}); err != nil {
		return err
	}
	tell(ctx, webhooks.DashboardDeleted, board)

	return nil
}

func tell(ctx context.Context, event string, board *models.Dashboard) {
	webhooks.Emit(ctx, event, webhooks.Subject{
		Kind: "dashboard", ULID: board.ULID, Name: board.Name, URL: webhooks.Page(ctx, "/dashboards/"+board.ULID),
	}, nil)
}

// Arrange puts a layout and filters in the draft. What is nil stays as it was.
func Arrange(board *models.Dashboard, layout *dashboard.Layout, filters []dashboard.Filter) error {
	if layout != nil {
		stored, err := json.Marshal(layout)
		if err != nil {
			return err
		}
		board.Layout = string(stored)
	}
	if filters != nil {
		stored, err := json.Marshal(filters)
		if err != nil {
			return err
		}
		board.Filters = string(stored)
	}

	return nil
}

// Save writes what is different in edited.
func Save(ctx context.Context, board, edited *models.Dashboard) error {
	values := db.Values{
		"name": edited.Name, "description": edited.Description, "collection_id": edited.CollectionID,
		"layout_json": edited.Layout, "filters_json": edited.Filters, "timelines_json": edited.Timelines,
		"refresh_interval_s": edited.RefreshIntervalS, "theme_id": edited.ThemeID,
	}
	// The rest is not in what is published.
	described := func(d *models.Dashboard) string {
		if d.Description == nil {
			return d.Name
		}

		return d.Name + "\x00" + *d.Description
	}
	if described(edited) != described(board) || edited.Layout != board.Layout || edited.Filters != board.Filters {
		values["draft_updated_at"] = date.Now(ctx)
	}

	return model.Update(ctx, board, values)
}

// Issue is something wrong in a draft.
type Issue struct {
	Code    string `json:"code"`
	Widget  string `json:"widget,omitzero"`
	Filter  string `json:"filter,omitzero"`
	Param   string `json:"param,omitzero"`
	Dataset string `json:"dataset,omitzero"`
	Message string `json:"message"`
}

func unknownWidget(ulid string) Issue {
	return Issue{Code: "layout.unknown_widget", Widget: ulid, Message: "Widget `" + ulid + "` does not exist in this organization."}
}

func refused(message string, issues []Issue) error {
	return api.Fail(http.StatusUnprocessableEntity, api.DashboardInvalidDraft, message, map[string][]Issue{"issues": issues})
}

// CheckWidgets refuses a layout with widgets that do not exist.
func CheckWidgets(ctx context.Context, layout *dashboard.Layout) error {
	ulids := layout.Widgets()
	if len(ulids) == 0 {
		return nil
	}
	found, err := tenant.Query[models.Widget](ctx).WhereIn("ulid", ulids).Pluck[string](ctx, "ulid")
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for _, ulid := range found {
		known[ulid] = true
	}
	var issues []Issue
	for _, ulid := range ulids {
		if !known[ulid] {
			issues = append(issues, unknownWidget(ulid))
		}
	}
	if issues != nil {
		return refused("The dashboard layout references widgets that do not exist.", issues)
	}

	return nil
}
