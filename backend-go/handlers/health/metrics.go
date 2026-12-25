package health

import (
	"net/http"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/queue"
	"go.laravel.com/web"

	"app/access"
	"app/api"
	"app/commands"
	"app/metrics"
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

	return api.OK(struct {
		ObservedAt      *string  `json:"observedAt"`
		Recovery        recovery `json:"recovery"`
		Scheduler       sign     `json:"scheduler"`
		WorkersRequired bool     `json:"workersRequired"`
		Workers         []worker `json:"workers"`
	}{api.Time(&now), recoveryOf(settings.Recovery, now), signOf(seen.Scheduler, now, 5*time.Minute), required, workers})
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
