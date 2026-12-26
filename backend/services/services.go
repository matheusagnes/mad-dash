package services

import (
	"context"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/console"

	"app/engine/lake"
	"app/engine/llm"
	"app/engine/network"
	"app/engine/paper"
	"app/ldap"
	"app/metrics"
	"app/notify"
	"app/oidc"
	"app/sources"
)

type Services struct {
	Settings Settings
	// CacheStore is where the cache is: database, redis or memory.
	CacheStore string
	// Run runs a command in this process.
	Run func(ctx context.Context, c *console.Console, args ...string) error
	// Databases are the ones of the customers.
	Databases *sources.Databases
	// OIDC is the identity provider of the installation.
	OIDC *oidc.Client
	// LDAP is the directory whose passwords work here.
	LDAP *ldap.Client
	// Guard decides which addresses the server may call, and Sender delivers messages.
	Guard  *network.Guard
	Sender *notify.Sender
	// Models are asked with the key of a person or of an organization.
	Models    *llm.Client
	Providers []llm.Provider
	// Metrics is nil when nobody wants them.
	Metrics *metrics.Metrics
	// Paper makes PDF files. It is nil where its program is not installed.
	Paper *paper.Press
	// Lake is the engine of the copies of whole tables, or nil in an installation without it.
	Lake *lake.Client
}

func New(env *config.Env, app *laravel.App) Services {
	read := settings(env)
	var counts *metrics.Metrics
	if read.Metrics {
		counts = metrics.New()
	}
	ofSources := sourceSettings(env, app.Config().Database)
	ofSources.Observe = counts.Queried
	guard := &network.Guard{BlockPrivate: env.Bool("MD_BLOCK_PRIVATE_NETWORKS", false)}
	press, _ := paper.Find(read.Paper.Program, read.Paper.Limits) // who asks for a PDF is told
	var ofLake *lake.Client
	if read.Lake.Socket != "" {
		ofLake = lake.Dial(read.Lake.Root, read.Lake.Socket)
	}

	return Services{
		Settings:   read,
		CacheStore: app.Config().Cache.Store,
		Run:        app.Call,
		Databases:  sources.New(ofSources),
		OIDC:       oidc.New(oidcSettings(env, read.URL)),
		LDAP:       ldap.New(ldapSettings(env)),
		Guard:      guard,
		Sender:     notify.NewSender(guard, read.Notify),
		Models:     &llm.Client{HTTP: network.ClientFor(guard, 0, llm.MaxStream), Timeout: read.AI.Timeout},
		Providers: llm.Providers(
			strings.TrimRight(env.String("OPENROUTER_URL", "https://openrouter.ai/api/v1"), "/"),
			strings.TrimRight(env.String("MINIMAX_URL", "https://api.minimax.io/v1"), "/"),
		),
		Metrics: counts,
		Paper:   press,
		Lake:    ofLake,
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
