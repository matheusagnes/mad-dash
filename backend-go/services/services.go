package services

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/oidc"
	"app/sources"
)

type Services struct {
	Settings Settings
	// CacheStore is the name PHP gives to the cache in use.
	CacheStore string
	// Databases are the ones of the customers.
	Databases *sources.Databases
	// OIDC is the identity provider of the installation.
	OIDC *oidc.Client
}

func New(env *config.Env, app *laravel.App) Services {
	store := env.String("CACHE_STORE")
	if store == "memory" {
		store = "array"
	}

	read := settings(env)

	return Services{
		Settings:   read,
		CacheStore: store,
		Databases:  sources.New(sourceSettings(env, app.Config().Database)),
		OIDC:       oidc.New(oidcSettings(env, read.URL)),
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
