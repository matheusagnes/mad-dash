package commands

import (
	"context"
	"encoding/json/v2"
	"path/filepath"

	laravel "go.laravel.com"
	"go.laravel.com/console"

	"app/recovery"
)

// CheckRecovery is what deploy/recovery.py runs in the copy that it restores.
type CheckRecovery struct{}

func (*CheckRecovery) Name() string { return "mad-dash:check-recovery" }
func (*CheckRecovery) Description() string {
	return "Check that a restored copy has its secrets and its files"
}

func (*CheckRecovery) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "DIRECTORY", Description: "Where the files of the installation are", Required: true}}
}

func (*CheckRecovery) Run(ctx context.Context, c *console.Console) error {
	directory, err := filepath.Abs(c.Args[0])
	if err != nil {
		return err
	}
	report, err := recovery.Check(ctx, directory)
	if err != nil {
		return err
	}
	text, err := json.Marshal(report, json.Deterministic(true))
	if err != nil {
		return err
	}
	c.Line(string(text))

	return nil
}
