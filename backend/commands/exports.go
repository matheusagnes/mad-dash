package commands

import (
	"context"

	"go.laravel.com/console"

	"app/exports"
)

// PruneExports deletes the files that nobody may download any more.
type PruneExports struct{}

func (*PruneExports) Name() string        { return "mad-dash:prune-exports" }
func (*PruneExports) Description() string { return "Delete the exported files whose time is over" }

func (*PruneExports) Run(ctx context.Context, c *console.Console) error {
	gone, err := exports.Prune(ctx)
	c.Infof("%d exports were deleted.", gone)

	return err
}
