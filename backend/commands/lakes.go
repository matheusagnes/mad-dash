package commands

import (
	"context"

	"go.laravel.com/console"

	"app/lakes"
	"app/services"
)

// CopyTables asks for the tables of the lake whose time has come.
type CopyTables struct{}

func (*CopyTables) Name() string        { return "mad-dash:copy-tables" }
func (*CopyTables) Description() string { return "Copy to the lake the tables whose time has come" }

func (*CopyTables) Run(ctx context.Context, c *console.Console) error {
	if services.From(ctx).Lake == nil {
		c.Success("This installation has no lake (MD_LAKE_SOCKET is empty).")

		return nil
	}

	return lakes.Tick(ctx)
}

// TidyLakes deletes the files of the lakes that nothing needs.
type TidyLakes struct{}

func (*TidyLakes) Name() string { return "mad-dash:tidy-lakes" }
func (*TidyLakes) Description() string {
	return "Join the small files of the lakes, and delete the ones that nothing needs"
}

func (*TidyLakes) Run(ctx context.Context, c *console.Console) error {
	if services.From(ctx).Lake == nil {
		c.Success("This installation has no lake (MD_LAKE_SOCKET is empty).")

		return nil
	}

	return lakes.Tidy(ctx)
}
