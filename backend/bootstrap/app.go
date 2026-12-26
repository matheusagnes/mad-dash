package bootstrap

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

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
	"app/commands"
	"app/database/migrations"
	"app/database/seeders"
	"app/jobs"
	"app/lang"
	"app/listeners"
	"app/logs"
	"app/resources"
	"app/routes"
	"app/scim"
	"app/services"
	"app/smtp"
	"app/usage"
)

func Options() laravel.Options {
	options := OptionsFrom(config.ReadEnv(config.Root()))
	// One makes the key, and the other only reads files, where there is no installation.
	if slices.Contains(os.Args, "key:generate") || slices.Contains(os.Args, (&commands.ValidateModels{}).Name()) {
		options.Register = nil
	}

	return options
}

// OptionsFrom takes the variables of an installation.
func OptionsFrom(env *config.Env) laravel.Options {
	return laravel.Options{
		Env:        env,
		LogHandler: logs.Private,
		Configure:  configure,
		Register:   func(app *laravel.Registrar) error { return errors.Join(services.Problem(env), mayRun(app)) },
		Routes: laravel.Routes{
			API:  routes.API,
			Bare: routes.Bare,
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			// Each channel has its own list, in routes. TrustHosts is in none of them:
			// probes and reverse proxies call by addresses APP_URL does not name.
			m.API = web.Stack{access.Counted{}, access.Compressed{}, access.Private{}, middleware.SecurityHeaders{}, middleware.HandleCORS{}}
			m.Global = web.Stack{}
			m.Web = web.Stack{}
			m.Proxies = proxies(env)
		},

		Drivers:    []db.Driver{postgres.Driver, sqlite.Driver},
		Migrations: migrations.All,
		Seeders:    seeders.All,
		Mailers:    map[string]mail.Transport{"smtp": smtp.FromEnv(env)},
		Views:      resources.Views,

		Translations: lang.Files,

		Commands:  commands.All,
		Jobs:      jobs.All,
		Workflows: jobs.Workflows,
		Schedule:  commands.Schedule,
		// Often, so that who looks at the use of a key sees it.
		Ticks:     []laravel.Tick{{Name: "key-requests", Every: 5 * time.Second, Run: usage.WriteKeys, RunOnShutdown: true}},
		Listeners: listeners.All,
		Services:  laravel.BuildServices(services.New),
		Errors:    web.Errors{Render: render},
	}
}

// mayRun stops an installation that would only fail later, and harder to understand.
func mayRun(app *laravel.Registrar) error {
	// It would sign its links and embed tokens with nothing, so anybody could make them.
	if app.Config().App.Key == "" {
		return errors.New("APP_KEY is not set. Make one with `key:generate --show`, and keep it with the backups of the database")
	}
	if app.Config().Database.URL == "" {
		return errors.New("DATABASE_URL is not set. It is postgres://user:password@host:5432/name, or sqlite: and the path of a file")
	}
	// SQLite and long uploads need it, in the middle of something.
	file, err := os.CreateTemp("", "mad-dash-*")
	if err != nil {
		return fmt.Errorf("there is nowhere for temporary files. In a read-only container, add a tmpfs at %s: %w", os.TempDir(), err)
	}
	file.Close()

	return os.Remove(file.Name())
}

// render lets each channel write its errors.
func render(r *web.Request, err error) *web.Response {
	if response := scim.Render(r, err); response != nil {
		return response
	}

	return api.Render(r, err)
}

func configure(cfg *config.Config, env *config.Env) {
	// The API and the hashes of what is published have whole seconds.
	cfg.Database.TimePrecision = time.Second
	// Only signing in with Google, Microsoft or GitHub has a session of the browser, and only
	// until it comes back.
	cfg.Session.Driver, cfg.Session.Cookie, cfg.Session.Path = "cookie", "md_social", "/api/v1/auth/social/"
	cfg.Session.Lifetime, cfg.Session.SameSite = 10*time.Minute, http.SameSiteLaxMode
	if strings.HasPrefix(cfg.App.URL, "https:") {
		cfg.Session.Secure = config.SecureAlways
	}
	// The server, the worker and the schedule have limits and locks in common.
	if env.String("CACHE_STORE") == "" {
		cfg.Cache.Store = "database"
	}
}

// proxies are the addresses allowed to say who a request is really from.
func proxies(env *config.Env) []string {
	var trusted []string
	for address := range strings.SplitSeq(env.String("MD_TRUSTED_PROXIES"), ",") {
		switch address = strings.TrimSpace(address); address {
		case "":
		case "*", "**", "REMOTE_ADDR":
			return []string{"*"}
		default:
			trusted = append(trusted, address)
		}
	}

	return trusted
}
