package health

import (
	"context"
	"net/http"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/queue"
	"go.laravel.com/schedule"
	"go.laravel.com/web"

	"app/access"
	"app/api"
	"app/commands"
	"app/metrics"
	"app/monitoring"
	"app/services"
)

// Watched is in front of what only whoever runs the installation may read. An installation
// without metrics says that there is nothing here.
type Watched struct{}

func (Watched) Handle(r *web.Request, next web.Next) *web.Response {
	var response *web.Response
	switch {
	case services.From(r).Metrics == nil:
		response = web.Fail(api.NotFound())
	case !access.MayReadMetrics(r):
		response = web.Fail(api.Fail(http.StatusUnauthorized, api.AuthUnauthenticated, "Unauthenticated."))
	default:
		response = next(r)
	}

	return response.WithHeader("Cache-Control", "no-store, private")
}

// Metrics is for Prometheus, which reads text.
func Metrics(r *web.Request) *web.Response {
	in, tasks := services.From(r), []string{}
	for _, command := range commands.All {
		tasks = append(tasks, command.Name())
	}
	text, err := in.Metrics.Write(r, tasks, in.Settings.MetricsQueues)
	if err != nil {
		return web.Fail(err)
	}

	return web.Text(string(text)).WithHeader("Content-Type", metrics.ContentType)
}

type sign struct {
	State            string  `json:"state"` // recent, stale or unknown
	LastSeenAt       *string `json:"lastSeenAt"`
	ThresholdSeconds int     `json:"thresholdSeconds"`
}

type worker struct {
	Queue string `json:"queue"`
	sign
}

type task struct {
	Command string  `json:"command"`
	NextAt  *string `json:"nextAt"`
	LastAt  *string `json:"lastAt"`
	TookMS  *int64  `json:"tookMs"`
	Failed  bool    `json:"failed"` // the last time
}

// tasksOf is what the scheduler does by itself, and how the last time of each one went.
func tasksOf(ctx context.Context, now time.Time) ([]task, error) {
	names := make([]string, len(commands.All))
	for i, command := range commands.All {
		names[i] = command.Name()
	}
	all := schedule.New(schedule.Config{Commands: names, Cache: cache.From(ctx)})
	commands.Schedule(ctx, all)
	listed, err := all.List(ctx, now)
	if err != nil {
		return nil, err
	}
	last, err := monitoring.LastCommands(ctx)
	if err != nil {
		return nil, err
	}
	shown := []task{}
	for _, one := range listed {
		if one.Command == "" {
			continue // the beats
		}
		this := task{Command: one.Command, NextAt: api.Time(&one.Next)}
		if run := last[one.Command]; run != nil {
			this.LastAt, this.TookMS, this.Failed = api.Time(&run.CreatedAt), &run.TookMS, run.ExitCode != 0
		}
		shown = append(shown, this)
	}

	return shown, nil
}

type lost struct {
	Job      string  `json:"job"`
	Queue    string  `json:"queue"`
	FailedAt *string `json:"failedAt"`
}

// lostJobs are the last ones that failed for good. Their errors are in the log: they may have
// what is of a customer.
func lostJobs(ctx context.Context) ([]lost, error) {
	const listed = 20

	jobs, err := db.Table("failed_jobs").OrderByDesc("failed_at").Limit(listed).
		Select("queue", "payload", "failed_at").Get[struct {
		Queue    string
		Payload  []byte
		FailedAt time.Time
	}](ctx)
	shown := make([]lost, len(jobs))
	for i := range jobs {
		job := queue.FailedJob{Payload: jobs[i].Payload}
		shown[i] = lost{job.Name(), jobs[i].Queue, api.Time(&jobs[i].FailedAt)}
	}

	return shown, err
}

// Processes tells when the scheduler and the workers were last seen, for a person.
func Processes(r *web.Request) *web.Response {
	settings, now := &services.From(r).Settings, date.Now(r)
	// Nobody has to work on a queue that does its jobs at once.
	required, workers := queue.From(r).DefaultConnection() != "sync", []worker{}
	seen := metrics.LastSeen(r, settings.MetricsQueues)
	if required {
		for _, name := range settings.MetricsQueues {
			var last *time.Time
			if at, ok := seen.Workers[name]; ok {
				last = &at
			}
			workers = append(workers, worker{name, signOf(last, now, 10*time.Minute)})
		}
	}

	tasks, err := tasksOf(r, now)
	if err != nil {
		return web.Fail(err)
	}
	jobs, err := lostJobs(r)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(struct {
		ObservedAt      *string  `json:"observedAt"`
		Recovery        recovery `json:"recovery"`
		Scheduler       sign     `json:"scheduler"`
		WorkersRequired bool     `json:"workersRequired"`
		Workers         []worker `json:"workers"`
		Tasks           []task   `json:"tasks"`
		FailedJobs      []lost   `json:"failedJobs"`
	}{api.Time(&now), recoveryOf(settings.Recovery, now), signOf(seen.Scheduler, now, 5*time.Minute), required, workers, tasks, jobs})
}

func signOf(last *time.Time, now time.Time, patience time.Duration) sign {
	shown := sign{State: "unknown", ThresholdSeconds: int(patience.Seconds())}
	if last == nil || last.After(now) {
		return shown
	}
	shown.LastSeenAt, shown.State = api.Time(last), "recent"
	if now.Truncate(time.Second).Sub(*last) > patience {
		shown.State = "stale"
	}

	return shown
}
