package lakes

import (
	"context"
	"errors"
	"fmt"

	"app/engine/lake"
	"app/services"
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
