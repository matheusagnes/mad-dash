package metrics

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"go.laravel.com/cache"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/queue"
	"go.laravel.com/schedule"
)

// The scheduler and the workers are other processes, and nobody can ask them anything. They
// write in the cache, which all of them share, when they last did something.
const (
	prefix    = "metrics:"
	scheduler = prefix + "scheduler"
	worker    = prefix + "worker:" // and the queue
	processed = prefix + "jobs:processed"
	failed    = prefix + "jobs:failed"
	remember  = 90 * 24 * time.Hour
)

type task struct {
	At     int64 `json:"at"`
	TookMS int64 `json:"tookMs"`
}

func taskKey(name string) string     { return prefix + "task:" + name }
func failuresKey(name string) string { return prefix + "failures:" + name }

// Beat goes through a queue to show that somebody works on it.
type Beat struct{ Queue string }

func (Beat) JobName() string    { return "metrics.beat" }
func (b Beat) UniqueID() string { return b.Queue }

// Without anybody working, one is enough to wait.
func (Beat) JobOptions() queue.Options { return queue.Options{UniqueFor: time.Hour} }

func (b Beat) Handle(ctx context.Context) error {
	return WorkerSeen(ctx, b.Queue, date.Now(ctx))
}

// SchedulerSeen writes down when the scheduler was last working.
func SchedulerSeen(ctx context.Context, at time.Time) error {
	return cache.Put(ctx, scheduler, at.Unix(), remember)
}

// WorkerSeen writes down when somebody was last working on a queue.
func WorkerSeen(ctx context.Context, queue string, at time.Time) error {
	return cache.Put(ctx, worker+queue, at.Unix(), remember)
}

// SendBeats is called by the scheduler.
func SendBeats(ctx context.Context, queues []string) error {
	if err := SchedulerSeen(ctx, date.Now(ctx)); err != nil {
		return err
	}
	for _, name := range queues {
		if _, err := queue.OnQueue(name).Dispatch(ctx, Beat{name}); err != nil {
			return err
		}
	}

	return nil
}

// JobDone writes down a job that ended, for good or not.
func JobDone(ctx context.Context, e queue.JobProcessed) error {
	key := ""
	switch {
	case e.Job.Name == Beat{}.JobName():
		return nil // nobody asked for it
	case e.Outcome == queue.Succeeded:
		key = processed
	case e.Outcome == queue.Failed:
		key = failed
	default:
		return nil // it will be tried again, or there was nothing to do
	}
	_, err := cache.IncrementOrAdd(ctx, key, 1, remember)

	return err
}

// TaskDone writes down a command that the scheduler ran.
func TaskDone(ctx context.Context, e schedule.TaskFinished) error {
	name, ok := strings.CutPrefix(e.Result.Task.Command, commandPrefix)
	if !ok {
		return nil
	}
	if err := cache.Put(ctx, taskKey(name), task{date.Now(ctx).Unix(), e.Result.Duration.Milliseconds()}, remember); err != nil {
		return err
	}
	if e.Result.Err == nil {
		return nil
	}
	_, err := cache.IncrementOrAdd(ctx, failuresKey(name), 1, remember)

	return err
}

const commandPrefix = "mad-dash:"

// Seen says when the scheduler and the workers of each queue last did something. What
// never did is not in it.
type Seen struct {
	Scheduler *time.Time
	Workers   map[string]time.Time
}

func LastSeen(ctx context.Context, queues []string) Seen {
	seen := Seen{Workers: map[string]time.Time{}}
	if at, ok := read[int64](ctx, scheduler); ok {
		seen.Scheduler = new(time.Unix(at, 0))
	}
	for _, name := range queues {
		if at, ok := read[int64](ctx, worker+name); ok {
			seen.Workers[name] = time.Unix(at, 0)
		}
	}

	return seen
}

// read takes a cache that does not answer for one that has nothing.
func read[T any](ctx context.Context, key string) (T, bool) {
	value, ok, err := cache.Get[T](ctx, key)
	if err != nil {
		slog.WarnContext(ctx, "a metric cannot be read", "error", err)
	}

	return value, ok && err == nil
}

// shared gathers what is the same for every server.
func shared(ctx context.Context, tasks, queues []string) *prometheus.Registry {
	registry := prometheus.NewRegistry()
	gauge := func(name, help string, labels ...string) *prometheus.GaugeVec {
		v := prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: name, Help: help}, labels)
		registry.MustRegister(v)

		return v
	}
	counter := func(name, help string, labels ...string) *prometheus.CounterVec {
		v := prometheus.NewCounterVec(prometheus.CounterOpts{Name: name, Help: help}, labels)
		registry.MustRegister(v)

		return v
	}
	ran := gauge("mad_dash_scheduler_last_run_timestamp_seconds", "When each command of the schedule last ended.", "command")
	took := gauge("mad_dash_scheduler_last_duration_seconds", "How long each command of the schedule last took.", "command")
	failures := counter("mad_dash_scheduler_failures_total", "Commands of the schedule that failed.", "command")
	tick := gauge("mad_dash_scheduler_tick_timestamp_seconds", "When the scheduler was last seen working.")
	loop := gauge("mad_dash_queue_worker_loop_timestamp_seconds", "When somebody was last seen working on each queue.", "queue")
	jobs := counter("mad_dash_queue_jobs_total", "Jobs that ended, by result.", "status")
	pending := gauge("mad_dash_queue_pending_jobs", "Jobs that wait in each queue now.", "queue")
	broken := gauge("mad_dash_queue_failed_jobs", "Jobs that failed and are kept.")

	for _, name := range tasks {
		name = strings.TrimPrefix(name, commandPrefix)
		if last, ok := read[task](ctx, taskKey(name)); ok {
			ran.WithLabelValues(name).Set(float64(last.At))
			took.WithLabelValues(name).Set((time.Duration(last.TookMS) * time.Millisecond).Seconds())
		}
		if count, ok := read[int64](ctx, failuresKey(name)); ok {
			failures.WithLabelValues(name).Add(float64(count))
		}
	}
	for status, key := range map[string]string{"processed": processed, "failed": failed} {
		if count, ok := read[int64](ctx, key); ok {
			jobs.WithLabelValues(status).Add(float64(count))
		}
	}
	seen := LastSeen(ctx, queues)
	if seen.Scheduler != nil {
		tick.WithLabelValues().Set(float64(seen.Scheduler.Unix()))
	}
	for name, at := range seen.Workers {
		loop.WithLabelValues(name).Set(float64(at.Unix()))
	}

	all := queue.From(ctx)
	for _, name := range slices.Compact(slices.Sorted(slices.Values(queues))) {
		sizes, ok, err := all.Sizes(ctx, all.DefaultConnection(), name)
		if err != nil {
			slog.WarnContext(ctx, "the size of a queue cannot be read", "queue", name, "error", err)
		} else if ok {
			pending.WithLabelValues(name).Set(float64(sizes.Pending))
		}
	}
	if count, err := db.Table("go_failed_jobs").Count(ctx); err != nil {
		slog.WarnContext(ctx, "the jobs that failed cannot be read", "error", err)
	} else {
		broken.WithLabelValues().Set(float64(count))
	}

	return registry
}
