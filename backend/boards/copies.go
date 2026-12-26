package boards

import (
	"context"

	"go.laravel.com/db"

	"app/audit"
	"app/content"
	"app/engine/dashboard"
	"app/models"
	"app/permissions"
)

// Copying says how something is copied.
type Copying struct {
	// Cards makes a new card of each one, that changes by itself. Without it both dashboards
	// show the same cards.
	Cards bool
	// Folder is where the copy goes, and Confirmed that it may be seen by more people there.
	Folder    *int64
	Confirmed bool
}

// Copy makes a draft like a dashboard. Who it is shared with, its links, its subscriptions, its
// versions and its badge stay with the first one.
func Copy(ctx context.Context, may *permissions.Permissions, board *models.Dashboard, name string, how Copying) (*models.Dashboard, error) {
	move, err := content.Between(ctx, board.CollectionID, how.Folder, how.Confirmed)
	if err != nil {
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
			layout := document.Layout
			if how.Cards {
				made, err := CopyWidgets(ctx, may, layout.Widgets(), how)
				if err != nil {
					return err
				}
				layout = layout.Showing(made)
			}
			if err := Arrange(copied, &layout, append([]dashboard.Filter{}, document.Filters...)); err != nil {
				return err
			}

			return Create(ctx, copied)
		})
	})

	return copied, err
}

// CopyWidgets makes a card like each one, and gives the new ones by the old. The ones that the
// member may not know of stay as they are. A copy goes to the folder of the first one, or to
// the one in how when they may not put anything there.
func CopyWidgets(ctx context.Context, may *permissions.Permissions, ulids []string, how Copying) (map[string]string, error) {
	made := map[string]string{}
	if len(ulids) == 0 {
		return made, nil
	}
	found, err := content.Query[models.Widget](ctx, may).WhereIn("ulid", ulids).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}

	return made, db.Transaction(ctx, func(ctx context.Context) error {
		for i := range found {
			w := &found[i]
			copied := &models.Widget{
				Name: w.Name, Description: w.Description, Kind: w.Kind, Spec: w.Spec, SpecHash: w.SpecHash,
				DatasetID: w.DatasetID, DataSourceID: w.DataSourceID, CollectionID: w.CollectionID,
			}
			move := content.Move{To: w.CollectionID}
			if !may.EditContent(permissions.Place{Collection: w.CollectionID}) {
				if move, err = content.Between(ctx, w.CollectionID, how.Folder, how.Confirmed); err != nil {
					return err
				}
				copied.CollectionID = move.To
			}
			err := move.Write(ctx, audit.OfWidget(w), func(ctx context.Context) error { return CreateWidget(ctx, copied) })
			if err != nil {
				return err
			}
			made[w.ULID] = copied.ULID
		}

		return nil
	})
}
