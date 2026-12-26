// Package background remembers how the work that nobody waits for went. Failing to remember
// is never a reason for the work to fail.
package background

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/model"
	"go.laravel.com/schedule"

	"app/api"
	"app/engine/failure"
	"app/models"
	"app/tenant"
)

const (
	Done   = "done"
	Quiet  = "quiet" // there was nothing to tell
	Failed = "failed"
)

// Run is one time that something was done in the organization of the context.
type Run struct {
	Task      models.Task
	Kind      models.Kind // of what it was about, with SubjectID
	SubjectID int64
	Began     time.Time
	Status    string
	Reason    string
}

func Note(ctx context.Context, run Run) {
	ctx = context.WithoutCancel(ctx)
	now := date.Now(ctx)
	row := models.BackgroundRun{Task: run.Task, Status: run.Status, TookMS: max(0, now.Sub(run.Began).Milliseconds())}
	if run.Kind != "" {
		row.SubjectType, row.SubjectID = &run.Kind, &run.SubjectID
	}
	if run.Reason != "" {
		row.Reason = &run.Reason
	}
	if err := tenant.Create(ctx, &row); err != nil {
		slog.WarnContext(ctx, "How a background task went was not written down.", "task", run.Task, "error", err)
	}
}

// Ended is Note for what ends with an error or without one.
func Ended(ctx context.Context, run Run, err error) {
	run.Status = Done
	if err != nil {
		run.Status, run.Reason = Failed, Reason(err)
	}
	Note(ctx, run)
}

// Reason is the code of an error. The words of a database can hold what is in it.
func Reason(err error) string {
	if known, ok := errors.AsType[*api.Error](err); ok {
		return known.Code
	}
	if refused, ok := errors.AsType[*failure.Error](err); ok {
		return refused.Code
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return api.QueryTimeout
	}

	return api.InternalUnexpected
}

// CommandDone writes down a command that the scheduler ran.
func CommandDone(ctx context.Context, e schedule.TaskFinished) error {
	if e.Result.Task.Command == "" {
		return nil // the beats, which only show that somebody works
	}

	return model.Create(ctx, &models.ScheduledRun{
		Command: e.Result.Task.Command, ExitCode: int64(e.Result.ExitCode), TookMS: e.Result.Duration.Milliseconds(),
	})
}
