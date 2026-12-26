package commands

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"flag"
	"fmt"
	"os"

	"go.laravel.com/console"

	"app/datatests"
	"app/engine/lake"
	"app/lakes"
	"app/services"
	"app/transforms"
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

// MakeTables goes on with the generated tables that wait for their turn.
type MakeTables struct{}

func (*MakeTables) Name() string        { return "mad-dash:make-tables" }
func (*MakeTables) Description() string { return "Make the tables of the transforms that are waiting" }

func (*MakeTables) Run(ctx context.Context, _ *console.Console) error { return transforms.Tick(ctx) }

// CheckModels looks at the tests of the models whose time has come.
type CheckModels struct{}

func (*CheckModels) Name() string { return "mad-dash:check-models" }
func (*CheckModels) Description() string {
	return "Look at the tests of the models whose time has come"
}

func (*CheckModels) Run(ctx context.Context, _ *console.Console) error { return datatests.Tick(ctx) }

// PruneTables forgets when the generated tables were made, after a while.
type PruneTables struct{}

func (*PruneTables) Name() string        { return "mad-dash:prune-tables" }
func (*PruneTables) Description() string { return "Delete the history of the tables of the transforms" }

func (*PruneTables) Run(ctx context.Context, _ *console.Console) error { return transforms.Prune(ctx) }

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

// MoveLakes is for whoever chose another place for the files.
type MoveLakes struct {
	to string
}

func (*MoveLakes) Name() string { return "mad-dash:move-lakes" }
func (*MoveLakes) Description() string {
	return "Move the files of the lakes to the store that the engine was told of, or back to the disk"
}

func (m *MoveLakes) Flags(flags *flag.FlagSet) {
	flags.StringVar(&m.to, "to", "", "`store` or disk")
}

func (m *MoveLakes) Run(ctx context.Context, c *console.Console) error {
	if m.to != lake.ToStore && m.to != lake.ToDisk {
		return fmt.Errorf("say where to: -to %s or -to %s", lake.ToStore, lake.ToDisk)
	}
	c.Line("The tables go as they are now. Their older versions are deleted.")
	c.Line("Dashboards go on. A copy that begins in the middle waits, and goes to the new place.")

	return lakes.Move(ctx, m.to, func(home string, moved *lake.Moved) {
		if !moved.Moved {
			c.Line(home + ": it was there already.")

			return
		}
		c.Success(fmt.Sprintf("%s: %d tables, with %d rows.", home, moved.Tables, moved.Rows))
	})
}

// ListErasures writes who was erased from the lakes, as codes.
type ListErasures struct{}

func (*ListErasures) Name() string { return "mad-dash:lake-erasures" }
func (*ListErasures) Description() string {
	return "Write the people who were erased from the lakes, as codes, to keep away from the backups"
}

func (*ListErasures) Run(ctx context.Context, c *console.Console) error {
	return lakes.Everybody(ctx, func(gone lakes.Gone) error {
		line, err := json.Marshal(gone)
		if err != nil {
			return err
		}
		c.Line(string(line))

		return nil
	})
}

// RepeatErasures is for a lake that came from a backup, which may have people who were erased since.
type RepeatErasures struct {
	list string
}

func (*RepeatErasures) Name() string { return "mad-dash:lake-erase-again" }
func (*RepeatErasures) Description() string {
	return "Erase again, from lakes that came from a backup, everybody who was erased"
}

func (r *RepeatErasures) Flags(flags *flag.FlagSet) {
	flags.StringVar(&r.list, "list", "", "The `file` that mad-dash:lake-erasures wrote last, for whoever was erased after the backup")
}

func (r *RepeatErasures) Run(ctx context.Context, c *console.Console) error {
	if services.From(ctx).Lake == nil {
		c.Success("This installation has no lake (MD_LAKE_SOCKET is empty).")

		return nil
	}
	if r.list != "" {
		text, err := os.ReadFile(r.list)
		if err != nil {
			return err
		}
		added := 0
		for line := range bytes.Lines(text) {
			var gone lakes.Gone
			if len(bytes.TrimSpace(line)) == 0 {
				continue
			}
			if err := json.Unmarshal(line, &gone); err != nil {
				return fmt.Errorf("%s: %w", r.list, err)
			}
			took, err := lakes.Remember(ctx, gone)
			if err != nil {
				return err
			}
			if took {
				added++
			}
		}
		c.Success(fmt.Sprintf("%d people were erased after this backup.", added))
	}
	count, err := lakes.Repeat(ctx)
	if err != nil {
		return err
	}
	c.Success(fmt.Sprintf("%d people were erased again.", count))

	return nil
}
