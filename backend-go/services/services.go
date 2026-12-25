package services

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/config"
)

type Services struct {
	Settings Settings
	// CacheStore is the name PHP gives to the cache in use.
	CacheStore string
}

func New(env *config.Env, app *laravel.App) Services {
	store := env.String("CACHE_STORE")
	if store == "memory" {
		store = "array"
	}

	return Services{Settings: settings(env), CacheStore: store}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
