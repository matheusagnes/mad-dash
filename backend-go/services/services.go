package services

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/engine/network"
	"app/notify"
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
	// Guard decides which addresses the server may call, and Sender delivers messages.
	Guard  *network.Guard
	Sender *notify.Sender
}

func New(env *config.Env, app *laravel.App) Services {
	store := env.String("CACHE_STORE")
	if store == "memory" {
		store = "array"
	}

	read := settings(env)
	guard := &network.Guard{BlockPrivate: env.Bool("MD_BLOCK_PRIVATE_NETWORKS", false)}

	return Services{
		Settings:   read,
		CacheStore: store,
		Databases:  sources.New(sourceSettings(env, app.Config().Database)),
		OIDC:       oidc.New(oidcSettings(env, read.URL)),
		Guard:      guard,
		Sender:     notify.NewSender(guard, read.Notify),
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
