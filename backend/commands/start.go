package commands

import (
	"context"
	"errors"
	"strings"

	"go.laravel.com/console"

	"app/services"
)

// Start is a whole installation in one process, for the ones that need no more than one.
type Start struct{}

func (*Start) Name() string { return "mad-dash:start" }
func (*Start) Description() string {
	return "Migrate, then serve, work on the queue and run the schedule"
}
func (*Start) LongRunning() bool { return true }

func (*Start) Run(ctx context.Context, c *console.Console) error {
	run := func(ctx context.Context, line string) error {
		return services.From(ctx).Run(ctx, console.New(nil, c.Stdout(), c.Stderr()), strings.Fields(line)...)
	}
	if err := run(ctx, "migrate --force"); err != nil {
		return err
	}
	if services.From(ctx).Settings.SetupFile != "" {
		if err := run(ctx, "mad-dash:setup"); err != nil {
			return err
		}
	}

	// Each one finishes what it is doing when the context ends. When one stops by itself, the
	// others stop too, for whoever started this to start it again.
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	lines := []string{"serve", "queue:work --concurrency=4", "schedule:work"}
	ended := make(chan error)
	for _, line := range lines {
		go func() { ended <- run(ctx, line) }()
	}
	err := <-ended
	stop()
	for range lines[1:] {
		err = errors.Join(err, <-ended)
	}

	return err
}
