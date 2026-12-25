package commands

import (
	"context"
	"flag"

	"go.laravel.com/console"

	"app/schemas"
)

// SyncSchemas puts in the queue the reading of the tables of every data source.
type SyncSchemas struct {
	only string
	dry  bool
}

func (*SyncSchemas) Name() string        { return "mad-dash:sync-schemas" }
func (*SyncSchemas) Description() string { return "Read again the tables of the data sources" }

func (s *SyncSchemas) Flags(flags *flag.FlagSet) {
	flags.StringVar(&s.only, "only", "", "Read one data source by its ULID")
	flags.BoolVar(&s.dry, "dry-run", false, "Only list the data sources that would be read")
}

func (s *SyncSchemas) Run(ctx context.Context, c *console.Console) error {
	if !s.dry {
		count, err := schemas.Queue(ctx, s.only)
		c.Successf("Queued %d schema sync(s).", count)

		return err
	}
	sources, err := schemas.All(ctx, s.only)
	if err != nil {
		return err
	}
	for _, source := range sources {
		c.Linef("sync: %s (%s · %s)", source.ULID, source.Name, source.Engine)
	}
	c.Successf("%d data source(s) would sync.", len(sources))

	return nil
}
