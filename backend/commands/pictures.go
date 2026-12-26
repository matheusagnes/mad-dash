package commands

import (
	"context"

	"go.laravel.com/console"

	"app/appearance"
)

// PrunePictures deletes the pictures that no dashboard has any more.
type PrunePictures struct{}

func (*PrunePictures) Name() string { return "mad-dash:prune-pictures" }
func (*PrunePictures) Description() string {
	return "Delete the pictures that no version of a dashboard has"
}

func (*PrunePictures) Run(ctx context.Context, c *console.Console) error {
	gone, err := appearance.PruneAll(ctx)
	c.Infof("%d pictures were deleted.", gone)

	return err
}
