package commands

import (
	"context"
	"errors"
	"flag"

	"go.laravel.com/console"

	"app/models"
	"app/schemas"
)

// SyncSchemas puts in the queue the reading of the tables of every data source.
type SyncSchemas struct {
	only string
	due  bool
	dry  bool
}

func (*SyncSchemas) Name() string        { return "mad-dash:sync-schemas" }
func (*SyncSchemas) Description() string { return "Read again the tables of the data sources" }

func (s *SyncSchemas) Flags(flags *flag.FlagSet) {
	flags.StringVar(&s.only, "only", "", "Read one data source by its ULID")
	flags.BoolVar(&s.due, "due", false, "Read only the ones whose time has come")
	flags.BoolVar(&s.dry, "dry-run", false, "Only list the data sources that would be read")
}

func (s *SyncSchemas) Run(ctx context.Context, c *console.Console) error {
	if s.due && (s.dry || s.only != "") {
		return errors.New("--due goes alone")
	}
	read := func() ([]models.DataSource, error) { return schemas.All(ctx, s.only) }
	if s.due {
		read = func() ([]models.DataSource, error) { return schemas.Due(ctx) }
	}
	sources, err := read()
	if err != nil {
		return err
	}
	if !s.dry {
		err := schemas.Queue(ctx, sources)
		c.Successf("Queued %d schema sync(s).", len(sources))

		return err
	}
	for _, source := range sources {
		c.Linef("sync: %s (%s · %s)", source.ULID, source.Name, source.Engine)
	}
	c.Successf("%d data source(s) would sync.", len(sources))

	return nil
}
