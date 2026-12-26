package bootstrap

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"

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
)

func Options() laravel.Options {
	options := OptionsFrom(config.ReadEnv(config.Root()))
	// One makes the key, and the other only reads files, where there is no installation.
	if slices.Contains(os.Args, "key:generate") || slices.Contains(os.Args, (&commands.ValidateModels{}).Name()) {
		options.Register = nil
	}

	return options
}

// OptionsFrom takes the variables of an installation of the PHP backend.
func OptionsFrom(installation *config.Env) laravel.Options {
	env := environment(installation)

	return laravel.Options{
		Env:        env,
		LogHandler: logs.Private,
		Configure:  configure,
		Register:   mayRun,
		Routes: laravel.Routes{
			API:  routes.API,
			Bare: routes.Bare(legacyURL(env)),
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			// Requests on their way to PHP must arrive exactly as they were sent, so
			// nothing runs for every request. TrustHosts is left out of the API too:
			// probes and reverse proxies call it by addresses APP_URL does not name.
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
		Schedule:  commands.Schedule,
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
	configureDatabase(&cfg.Database, env)
	// No variable names these two.
	cfg.Queue.Batches = config.JobBatches{Table: "go_job_batches", JobsTable: "go_job_batch_jobs"}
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

// legacyURL is where PHP answers, or nil once nothing needs it.
func legacyURL(env *config.Env) *url.URL {
	return env.Value("LEGACY_URL", nil, func(value string) (*url.URL, error) {
		return url.ParseRequestURI(value)
	})
}
