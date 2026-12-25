package bootstrap

import (
	"net/url"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/mail"
	"go.laravel.com/middleware"
	"go.laravel.com/web"

	"app/database/migrations"
	"app/routes"
	"app/services"
)

func Options() laravel.Options {
	env := environment(config.ReadEnv(config.Root()))

	return laravel.Options{
		Env:       env,
		Configure: configure,
		Routes: laravel.Routes{
			API:  routes.API,
			Bare: routes.Bare(legacyURL(env)),
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			// Requests on their way to PHP must arrive exactly as they were sent,
			// so what the framework runs for every request runs for the API only.
			m.API = append(m.Global, m.API...)
			m.API.Remove(middleware.SpoofMethods{})
			m.Global = web.Stack{}
			m.Web = web.Stack{}
		},

		Drivers:    []db.Driver{postgres.Driver, sqlite.Driver},
		Migrations: migrations.All,
		Mailers:    map[string]mail.Transport{"smtp": unportedMailer{}},

		Services: laravel.BuildServices(services.New),
	}
}

func configure(cfg *config.Config, env *config.Env) {
	configureDatabase(&cfg.Database, env)
}

// legacyURL is where PHP answers, or nil once nothing needs it.
func legacyURL(env *config.Env) *url.URL {
	return env.Value("LEGACY_URL", nil, func(value string) (*url.URL, error) {
		return url.ParseRequestURI(value)
	})
}
