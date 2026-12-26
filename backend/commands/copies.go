package commands

import (
	"context"
	"flag"
	"time"

	"go.laravel.com/console"
	"go.laravel.com/schedule"

	"app/boards"
	"app/prepared"
	"app/services"
)

// answersAhead is when the answers that do not wait for a data source are made.
func answersAhead(s *schedule.Schedule) {
	s.Command((&MaterializeDatasets{}).Name()).Hourly().OnOneRunner().WithoutOverlappingFor(time.Hour)
	s.Command((&RefreshRollups{}).Name()).Hourly().OnOneRunner().WithoutOverlappingFor(time.Hour)
	s.Command((&WarmCache{}).Name()).EveryFifteenMinutes().OnOneRunner()
}

// MaterializeDatasets makes again the copies of the models whose hour has come.
type MaterializeDatasets struct {
	only string
	dry  bool
}

func (*MaterializeDatasets) Name() string { return "mad-dash:materialize-datasets" }
func (*MaterializeDatasets) Description() string {
	return "Copy again the rows of the models that keep a copy"
}

func (m *MaterializeDatasets) Flags(flags *flag.FlagSet) {
	flags.StringVar(&m.only, "dataset", "", "Copy one model by its ULID, whatever its schedule")
	flags.BoolVar(&m.dry, "dry-run", false, "Only list the models that would be copied")
}

func (m *MaterializeDatasets) Run(ctx context.Context, c *console.Console) error {
	settings := services.From(ctx).Settings.Copies
	if !settings.Enabled {
		c.Success("Dataset materialization is disabled (MD_MATERIALIZE_ENABLED=false).")

		return nil
	}
	due, err := prepared.DueCopies(ctx, m.only)
	if err != nil {
		return err
	}
	if m.dry {
		list(c, due)
		c.Successf("%d dataset(s) due for materialization.", len(due))

		return nil
	}
	made, failed := makeAll(ctx, c, due, settings.Budget)
	c.Successf("Materialized %d dataset(s), %d failed.", made, failed)

	return nil
}

// RefreshRollups makes again the tables of the rollups whose hour has come, and deletes
// the ones that nothing uses.
type RefreshRollups struct {
	only string
	dry  bool
}

func (*RefreshRollups) Name() string { return "mad-dash:refresh-rollups" }
func (*RefreshRollups) Description() string {
	return "Add up again the rollups of the models"
}

func (f *RefreshRollups) Flags(flags *flag.FlagSet) {
	flags.StringVar(&f.only, "rollup", "", "Make one rollup by its ULID, whatever its schedule")
	flags.BoolVar(&f.dry, "dry-run", false, "Only list the rollups that would be made")
}

func (f *RefreshRollups) Run(ctx context.Context, c *console.Console) error {
	settings := services.From(ctx).Settings.Copies
	if !settings.Enabled {
		c.Success("Pre-aggregations are disabled (MD_MATERIALIZE_ENABLED=false).")

		return nil
	}
	due, err := prepared.DueRollups(ctx, f.only)
	if err != nil {
		return err
	}
	if f.dry {
		list(c, due)
		c.Successf("%d rollup(s) due.", len(due))

		return nil
	}
	made, failed := makeAll(ctx, c, due, settings.RollupBudget)
	dropped, err := prepared.SweepAll(ctx)
	c.Successf("Rebuilt %d rollup(s), %d failed, %d orphan table(s) dropped.", made, failed, dropped)

	return err
}

func list(c *console.Console, due []prepared.Due) {
	for _, one := range due {
		c.Linef("due: %s (%s)", one.ULID, one.Name)
	}
}

// makeAll goes on after one that fails, which tells it in the studio. What a database said
// stays out of here: the output of a schedule goes to files.
func makeAll(ctx context.Context, c *console.Console, due []prepared.Due, budget time.Duration) (made, failed int) {
	limited, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	for _, one := range due {
		if limited.Err() != nil {
			c.Warn("There is no more time. The others stay due.")

			break
		}
		rows, err := one.Make(limited)
		if err != nil {
			failed++
			c.Warnf("failed: %s — %s", one.ULID, prepared.Told(err))

			continue
		}
		made++
		c.Linef("ok: %s (%d rows)", one.ULID, rows)
	}

	return made, failed
}

// WarmCache puts in the queue the dashboards whose numbers have to be ready before people
// come.
type WarmCache struct {
	only string
	dry  bool
}

func (*WarmCache) Name() string        { return "mad-dash:warm-cache" }
func (*WarmCache) Description() string { return "Ask for the numbers of dashboards before people do" }

func (w *WarmCache) Flags(flags *flag.FlagSet) {
	flags.StringVar(&w.only, "dashboard", "", "Warm one dashboard by its ULID, whatever its policy")
	flags.BoolVar(&w.dry, "dry-run", false, "Only list the dashboards that would be warmed")
}

func (w *WarmCache) Run(ctx context.Context, c *console.Console) error {
	if !w.dry {
		count, err := boards.QueueWarming(ctx, w.only)
		c.Successf("Queued %d dashboard warm-up(s).", count)

		return err
	}
	due, err := boards.DueToWarm(ctx, w.only)
	if err != nil {
		return err
	}
	for _, board := range due {
		c.Linef("due: %s (%s)", board.ULID, board.Name)
	}
	c.Successf("%d dashboard(s) due for warm-up.", len(due))

	return nil
}
