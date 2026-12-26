package lakes

import (
	"context"
	"errors"
	"fmt"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/engine/lake"
	"app/models"
	"app/services"
	"app/tenant"
)

// Move takes the files of every lake to another place, one at a time, while people use them. A lake
// that fails stays where it was, and asking again goes on from there.
func Move(ctx context.Context, to string, told func(home string, moved *lake.Moved)) error {
	engine, err := Must(ctx)
	if err != nil {
		return err
	}
	homes, err := engine.Lakes()
	if err != nil {
		return err
	}
	var failed []error
	for _, home := range homes {
		if !folderName.MatchString(home) {
			continue
		}
		moved, err := engine.Move(ctx, home, to)
		if err == nil && moved.Moved {
			err = movedAway(ctx, home)
		}
		if err == nil {
			// It deletes the files of before, also the ones of a move that stopped here.
			err = engine.Tidy(ctx, home, lake.Tidying{Versions: int64(services.From(ctx).Settings.Lake.Past), Grace: int64(grace)})
		}
		if err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", home, err))

			continue
		}
		told(home, moved)
	}

	return errors.Join(failed...)
}

// movedAway is after a move, which takes the tables as they are and none of their versions.
func movedAway(ctx context.Context, home string) error {
	organization, err := model.Query[models.Organization]().WhereEq("ulid", home).First(ctx)
	if db.IsNotFound(err) {
		return nil // the next Tidy deletes its lake
	}
	if err != nil {
		return err
	}

	return pastGone(tenant.WithOrganization(ctx, &organization))
}
