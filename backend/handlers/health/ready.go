package health

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/queue"
	"go.laravel.com/web"

	"app/access"
	"app/api"
	"app/database/migrations"
	"app/services"
)

// patience is how long each dependency has to answer. Without it a database that
// swallows packets holds the probe until the orchestrator gives up on this server.
const patience = 5 * time.Second

type check struct {
	Status    string `json:"status"`
	LatencyMS int64  `json:"latencyMs"`
	Detail    string `json:"detail,omitzero"`
}

type checks struct {
	Database   check `json:"database"`
	Cache      check `json:"cache"`
	Queue      check `json:"queue"`
	Migrations check `json:"migrations"`
}

// Ready says whether what a request depends on answers, so that a balancer stops sending
// requests here while it does not. Migrations are shown but do not count: during an
// update the old version is still serving with the new ones pending.
func Ready(r *web.Request) *web.Response {
	found := checks{run(r, database), run(r, store), run(r, jobs), run(r, schema)}
	detailed := access.MaySeeDetail(r)

	for _, required := range []check{found.Database, found.Cache, found.Queue} {
		if required.Status != "ok" {
			details := any([]any{})
			if detailed {
				details = map[string]checks{"checks": found}
			}

			return web.Fail(api.Fail(http.StatusServiceUnavailable, api.ServiceNotReady,
				"One or more dependencies are unavailable.", details))
		}
	}
	type answer struct {
		Status string `json:"status"`
		Checks checks `json:"checks,omitzero"`
	}
	if !detailed {
		found = checks{}
	}

	return api.OK(answer{"ok", found})
}

func run(ctx context.Context, probe func(context.Context) (string, error)) check {
	ctx, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	started := time.Now()
	detail, err := probe(ctx)
	result := check{Status: "ok", Detail: detail}
	if err != nil {
		result.Status, result.Detail = "failed", err.Error()
	}
	result.LatencyMS = time.Since(started).Milliseconds()
	if text := []rune(result.Detail); len(text) > 200 {
		result.Detail = string(text[:200]) + "..."
	}

	return result
}

func database(ctx context.Context) (string, error) {
	name := map[db.Dialect]string{db.Postgres: "pgsql", db.SQLite: "sqlite"}[db.From(ctx).Dialect()]
	_, err := db.Unprepared(ctx, "select 1")

	return name, err
}

func store(ctx context.Context) (string, error) {
	key, value := "md:ready:"+queue.NewID(), date.Now(ctx).UnixNano()
	if err := cache.Put(ctx, key, value, 10*time.Second); err != nil {
		return "", err
	}
	seen, _, err := cache.Get[int64](ctx, key)
	if err == nil && seen != value {
		err = errors.New("the cache did not return the value it was given")
	}
	if err == nil {
		err = cache.Forget(ctx, key)
	}

	return services.From(ctx).CacheStore, err
}

func jobs(ctx context.Context) (string, error) {
	connection := queue.From(ctx).DefaultConnection()
	_, _, err := queue.From(ctx).Sizes(ctx, connection, services.From(ctx).Settings.ReadyQueue)

	return connection, err
}

func schema(ctx context.Context) (string, error) {
	statuses, err := db.Migrator{DB: db.From(ctx), Migrations: migrations.All}.Status(ctx)
	pending := 0
	for _, migration := range statuses {
		if migration.Batch == 0 {
			pending++
		}
	}
	if pending > 0 {
		return strconv.Itoa(pending) + " pending", err
	}

	return "up to date", err
}
