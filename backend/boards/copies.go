package boards

import (
	"cmp"
	"context"
	"slices"

	"go.laravel.com/db"

	"app/audit"
	"app/content"
	"app/engine/dashboard"
	"app/engine/ordered"
	"app/models"
	"app/permissions"
	"app/tenant"
)

// Copying says how something is copied.
type Copying struct {
	// Cards makes a new card of each one, that changes by itself. Without it both dashboards
	// show the same cards, but for the ones that are only for the first.
	Cards bool
	// Folder is where the copy goes, and Confirmed that it may be seen by more people there.
	Folder    *int64
	Confirmed bool
}

// Copy makes a draft like a dashboard. Who it is shared with, its links, its subscriptions, its
// versions and its badge stay with the first one.
func Copy(ctx context.Context, may *permissions.Permissions, board *models.Dashboard, name string, how Copying) (*models.Dashboard, error) {
	move, err := content.Between(ctx, may, models.DashboardKind, board.ID, board.CollectionID, how.Folder)
	if err != nil {
		return nil, err
	}
	if err := content.MustConfirm(move.Opens, how.Confirmed); err != nil {
		return nil, err
	}
	// Somebody who may not change it copies what they see.
	document, err := Draft(board)
	if !may.EditContent(permissions.Place{Collection: board.CollectionID}) {
		document, err = Open(ctx, may, board, false)
	}
	if err != nil {
		return nil, err
	}
	copied := &models.Dashboard{
		Name: name, Description: board.Description, CollectionID: how.Folder, Timelines: board.Timelines,
		RefreshIntervalS: board.RefreshIntervalS, ThemeID: board.ThemeID, CachePolicy: board.CachePolicy,
	}
	err = move.Write(ctx, audit.OfDashboard(board), func(ctx context.Context) error {
		return db.Transaction(ctx, func(ctx context.Context) error {
			made, own, err := copyWidgets(ctx, may, document.Layout.Widgets(), board, how)
			if err != nil {
				return err
			}
			layout := document.Layout.Showing(made)
			filters := append([]dashboard.Filter{}, document.Filters...)
			for i := range filters {
				if other := made[filters[i].In]; other != "" {
					filters[i].In = other
				}
			}
			if err := Arrange(copied, &layout, filters); err != nil {
				return err
			}
			if err := Create(ctx, copied); err != nil || len(own) == 0 {
				return err
			}
			_, err = tenant.Query[models.Widget](ctx).WhereIn("id", own).Update(ctx, db.Values{"dashboard_id": copied.ID})

			return err
		})
	})

	return copied, err
}

// CopyWidgets makes a card like each one, and gives the new ones by the old. The ones that the
// member may not know of stay as they are. A copy goes to the folder of the first one, or to
// the one in how when they may not put anything there.
func CopyWidgets(ctx context.Context, may *permissions.Permissions, ulids []string, how Copying) (map[string]string, error) {
	how.Cards = true
	made, _, err := copyWidgets(ctx, may, ulids, nil, how)

	return made, err
}

// copyWidgets is CopyWidgets for the copy of a dashboard too, when there is one. The cards that
// are only for it are copied anyway, to where the copy goes, and own are the new ones.
func copyWidgets(ctx context.Context, may *permissions.Permissions, ulids []string, board *models.Dashboard, how Copying) (made map[string]string, own []int64, err error) {
	made = map[string]string{}
	if len(ulids) == 0 {
		return made, nil, nil
	}
	found, err := content.Query[models.Widget](ctx, may).WhereIn("ulid", ulids).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, nil, err
	}

	// The ones that read others come after them, to read the new ones.
	reads := map[int64][]string{}
	for i := range found {
		if spec, err := specOf(found[i].Kind, found[i].Spec); err == nil {
			reads[found[i].ID] = spec.Display.Style.Borrowed()
		}
	}
	slices.SortStableFunc(found, func(a, b models.Widget) int { return cmp.Compare(len(reads[a.ID]), len(reads[b.ID])) })

	err = db.Transaction(ctx, func(ctx context.Context) error {
		for i := range found {
			w := &found[i]
			isOwn := board != nil && w.DashboardID != nil && *w.DashboardID == board.ID
			if !how.Cards && !isOwn {
				continue
			}
			copied := &models.Widget{
				Name: w.Name, Description: w.Description, Kind: w.Kind, Spec: w.Spec, SpecHash: w.SpecHash,
				DatasetID: w.DatasetID, DataSourceID: w.DataSourceID, CollectionID: w.CollectionID,
			}
			if len(reads[w.ID]) > 0 {
				if err := readNew(copied, made); err != nil {
					return err
				}
			}
			move := content.Move{To: w.CollectionID}
			switch {
			case isOwn: // whoever copies the dashboard said yes for them too
				copied.CollectionID = how.Folder
			case !may.EditContent(permissions.Place{Collection: w.CollectionID}):
				if move, err = content.Between(ctx, may, models.WidgetKind, w.ID, w.CollectionID, how.Folder); err != nil {
					return err
				}
				if err := content.MustConfirm(move.Opens, how.Confirmed); err != nil {
					return err
				}
				copied.CollectionID = move.To
			case board == nil:
				copied.DashboardID = w.DashboardID // for another tab of the same one
			}
			err := move.Write(ctx, audit.OfWidget(w), func(ctx context.Context) error { return CreateWidget(ctx, copied) })
			if err != nil {
				return err
			}
			made[w.ULID] = copied.ULID
			if isOwn {
				own = append(own, copied.ID)
			}
		}

		return nil
	})

	return made, own, err
}

// readNew makes a copy read the copies of the cards that the first one read, where there is one.
func readNew(w *models.Widget, made map[string]string) error {
	tree, err := ordered.Decode([]byte(w.Spec))
	if err != nil {
		return err
	}
	at := func(object any, name string) any {
		if object, ok := object.(*ordered.Map); ok {
			value, _ := object.Get(name)

			return value
		}

		return nil
	}
	change := func(object any, name string) {
		if ulid, _ := at(object, name).(string); made[ulid] != "" {
			object.(*ordered.Map).Set(name, made[ulid])
		}
	}
	display := at(tree, "display")
	cards := at(at(at(display, "style"), "mix"), "cards")
	for name := range ordered.Entries(cards) {
		change(cards, name)
	}
	for _, name := range []string{"goals", "zones", "conditions"} {
		for _, limit := range ordered.Entries(at(at(display, "style"), name)) {
			change(limit, "card")
		}
	}
	written, err := ordered.Canonical(tree)
	if err != nil {
		return err
	}
	w.Spec = string(written)
	w.SpecHash, err = hash(written)

	return err
}
