package commands

import (
	"context"

	"go.laravel.com/console"

	"app/connectors"
)

// SyncAccounts asks for the accounts whose time has come, and keeps their connections alive.
type SyncAccounts struct{}

func (*SyncAccounts) Name() string        { return "mad-dash:sync-accounts" }
func (*SyncAccounts) Description() string { return "Read the connected accounts whose time has come" }

func (*SyncAccounts) Run(ctx context.Context, _ *console.Console) error { return connectors.Tick(ctx) }

// PruneReadings forgets what was read when, after a while.
type PruneReadings struct{}

func (*PruneReadings) Name() string { return "mad-dash:prune-readings" }
func (*PruneReadings) Description() string {
	return "Delete the history of the readings of the accounts"
}

func (*PruneReadings) Run(ctx context.Context, _ *console.Console) error {
	return connectors.Prune(ctx)
}
