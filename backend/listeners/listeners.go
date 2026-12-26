// Package listeners lists what happens after something else did.
package listeners

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/queue"
	"go.laravel.com/schedule"

	"app/background"
	"app/metrics"
	"app/services"
)

var All = []laravel.Listener{
	laravel.Listen(counted[queue.JobProcessed](metrics.JobDone)),
	laravel.Listen(counted[schedule.TaskFinished](metrics.TaskDone)),
	laravel.Listen(background.CommandDone),
}

// counted does nothing in an installation without metrics.
func counted[E any](listener func(context.Context, E) error) func(context.Context, E) error {
	return func(ctx context.Context, e E) error {
		if services.From(ctx).Metrics == nil {
			return nil
		}

		return listener(ctx, e)
	}
}
