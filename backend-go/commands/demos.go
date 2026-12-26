package commands

import (
	"context"

	"go.laravel.com/console"

	"app/demos"
)

// PruneDemos erases the demonstrations that are over, also after the installation stopped
// being one.
type PruneDemos struct{}

func (*PruneDemos) Name() string        { return "mad-dash:prune-demos" }
func (*PruneDemos) Description() string { return "Erase the demonstrations that are over" }

func (*PruneDemos) Run(ctx context.Context, c *console.Console) error {
	count, err := demos.Prune(ctx, 100)
	c.Successf("Removed %d expired demo sessions.", count)

	return err
}
