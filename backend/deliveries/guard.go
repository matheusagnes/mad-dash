package deliveries

import (
	"context"

	"app/boards"
	"app/models"
	"app/rowaccess"
)

// Guard tells which deliveries the member only hears of when they are their own, for the others
// may have been about more than the member may read.
type Guard struct {
	ruled bool
	lake  *models.DataSource // when it has tables that are not for the member
}

func GuardOf(ctx context.Context) (*Guard, error) {
	// An administrator reads everything, and still not what was sent with the access of somebody else.
	ruled, err := rowaccess.Enforced(ctx)
	if err != nil || ruled {
		return &Guard{ruled: ruled}, err
	}
	lake, err := rowaccess.LakeOfOthers(ctx)

	return &Guard{lake: lake}, err
}

// Card tells it of the alerts on a card, and of where its rows are sent.
func (g *Guard) Card(w *models.Widget) bool {
	return g.ruled || g.lake != nil && g.lake.ID == w.DataSourceID
}

// Subscription tells it of what is sent of a dashboard.
func (g *Guard) Subscription(ctx context.Context, board *models.Dashboard) (bool, error) {
	if g.ruled || g.lake == nil || board.PublishedVersionID == nil {
		return g.ruled, nil
	}
	version, err := boards.Versions(board).WhereEq("id", *board.PublishedVersionID).First(ctx)
	if err != nil {
		return false, err
	}

	return boards.ReadsFrom(&version, g.lake)
}
