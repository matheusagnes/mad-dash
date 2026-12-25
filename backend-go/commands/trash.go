package commands

import (
	"context"
	"flag"
	"time"

	"go.laravel.com/console"
	"go.laravel.com/date"

	"app/services"
	"app/trash"
)

// PruneTrash erases what has been in the trash for too long.
type PruneTrash struct {
	days int
	dry  bool
}

func (*PruneTrash) Name() string        { return "mad-dash:prune-trash" }
func (*PruneTrash) Description() string { return "Erase for good what was deleted long ago" }

func (p *PruneTrash) Flags(flags *flag.FlagSet) {
	flags.IntVar(&p.days, "days", 0, "How many `days` things stay, instead of MD_TRASH_RETENTION_DAYS")
	flags.BoolVar(&p.dry, "dry-run", false, "Only say how many there are")
}

func (p *PruneTrash) Run(ctx context.Context, c *console.Console) error {
	keep := services.From(ctx).Settings.TrashAge
	if p.days != 0 {
		keep = time.Duration(p.days) * 24 * time.Hour
	}
	if keep < 24*time.Hour {
		c.Error("Things stay in the trash for at least one day.")

		return misused
	}
	erased, err := trash.Prune(ctx, date.Now(ctx).Add(-keep), p.dry)
	total := 0
	for _, kind := range trash.Kinds {
		if erased[kind] > 0 {
			c.Linef("%s: %d", kind, erased[kind])
			total += erased[kind]
		}
	}
	if p.dry {
		c.Infof("%d would be erased.", total)
	} else {
		c.Infof("%d were erased.", total)
	}

	return err
}
