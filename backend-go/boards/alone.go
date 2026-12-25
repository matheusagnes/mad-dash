package boards

import (
	"context"

	"go.laravel.com/db"

	"app/models"
	"app/tenant"
)

// Alone makes the ones who change the same thing of a dashboard wait for each other, and
// reads it again for each one.
func Alone(ctx context.Context, board *models.Dashboard, change func(context.Context) error) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		now, err := tenant.Query[models.Dashboard](ctx).WhereEq("id", board.ID).LockForUpdate().First(ctx)
		if err != nil {
			return err
		}
		*board = now

		return change(ctx)
	})
}
