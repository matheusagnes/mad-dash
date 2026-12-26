package services

import (
	"cmp"
	"context"
	"path/filepath"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/console"

	"app/engine/chart"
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
	// Charts draws cards. It is nil where the compiled frontend is not beside the program.
	Charts *chart.Painter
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
	// Without one of these, who asks for a PDF is told.
	press, _ := paper.Find(read.Paper.Program, read.Paper.Limits)
	beside := filepath.Join(app.Config().App.BasePath, "frontend", "server", "charts.js")
	painter, _ := chart.Find(cmp.Or(read.Charts.Path, beside), read.Charts.Limits)

	address := func(name, usual string) string { return strings.TrimRight(env.String(name, usual), "/") }

	return Services{
		Settings:   read,
		CacheStore: app.Config().Cache.Store,
		Run:        app.Call,
		Databases:  sources.New(ofSources),
		OIDC:       oidc.New(oidcSettings(env, read.URL)),
		LDAP:       ldap.New(ldapSettings(env)),
		Guard:      guard,
		Sender:     notify.NewSender(guard, read.Notify),
		Models:     &llm.Client{HTTP: network.ClientForSecrets(guard, 0, llm.MaxStream), Timeout: read.AI.Timeout},
		Providers: llm.Providers(llm.Addresses{
			OpenRouter: address("OPENROUTER_URL", "https://openrouter.ai/api/v1"),
			MiniMax:    address("MINIMAX_URL", "https://api.minimax.io/v1"),
			Anthropic:  address("ANTHROPIC_URL", "https://api.anthropic.com/v1"),
			OpenAI:     address("OPENAI_URL", "https://api.openai.com/v1"),
			Gemini:     address("GEMINI_URL", "https://generativelanguage.googleapis.com/v1beta/openai"),
			Bedrock:    address("BEDROCK_URL", "https://bedrock-runtime.{region}.amazonaws.com"),
		}),
		Metrics: counts,
		Paper:   press,
		Charts:  painter,
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
