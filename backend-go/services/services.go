package services

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/sources"
)

type Services struct {
	Settings Settings
	// CacheStore is the name PHP gives to the cache in use.
	CacheStore string
	// Databases are the ones of the customers.
	Databases *sources.Databases
}

func New(env *config.Env, app *laravel.App) Services {
	store := env.String("CACHE_STORE")
	if store == "memory" {
		store = "array"
	}

	return Services{
		Settings:   settings(env),
		CacheStore: store,
		Databases:  sources.New(sourceSettings(env, app.Config().Database)),
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
