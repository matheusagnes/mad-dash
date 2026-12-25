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

	"app/access"
	"app/api"
	"app/database/migrations"
	"app/routes"
	"app/services"
)

func Options() laravel.Options { return OptionsFrom(config.ReadEnv(config.Root())) }

// OptionsFrom takes the variables of an installation of the PHP backend.
func OptionsFrom(installation *config.Env) laravel.Options {
	env := environment(installation)

	return laravel.Options{
		Env:       env,
		Configure: configure,
		Routes: laravel.Routes{
			API:  routes.API,
			Bare: routes.Bare(legacyURL(env)),
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			// Requests on their way to PHP must arrive exactly as they were sent, so
			// nothing runs for every request. TrustHosts is left out of the API too:
			// probes and reverse proxies call it by addresses APP_URL does not name.
			m.API = web.Stack{access.Private{}, middleware.SecurityHeaders{}, middleware.HandleCORS{}}
			m.Global = web.Stack{}
			m.Web = web.Stack{}
		},

		Drivers:    []db.Driver{postgres.Driver, sqlite.Driver},
		Migrations: migrations.All,
		Mailers:    map[string]mail.Transport{"smtp": unportedMailer{}},

		Services: laravel.BuildServices(services.New),
		Errors:   web.Errors{Render: api.Render},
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
