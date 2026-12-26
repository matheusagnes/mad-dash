package tenant

import (
	"context"
	"log/slog"
	"reflect"

	"go.laravel.com/model"
)

// Readable is Get for lists where one row that cannot be read must not take the others with
// it. That one is left out, and the log says why.
func Readable[M any](ctx context.Context, query *model.Builder[M]) ([]M, error) {
	rows, failure := query.Get(ctx)
	if failure == nil {
		return rows, nil
	}
	ids, err := query.Pluck[int64](ctx, "id")
	if err != nil {
		return nil, failure
	}
	rows = nil
	for _, id := range ids {
		found, err := query.WhereEq("id", id).Get(ctx)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			Unreadable(ctx, reflect.TypeFor[M]().Name(), id, err)

			continue
		}
		rows = append(rows, found...)
	}

	return rows, nil
}

// Unreadable leaves in the log why something stored cannot be read.
func Unreadable(ctx context.Context, what string, id int64, err error) {
	slog.WarnContext(ctx, "Something stored cannot be read.", "what", what, "id", id, "error", err)
}
