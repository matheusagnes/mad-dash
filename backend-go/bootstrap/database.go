package bootstrap

import (
	"net"
	"net/url"
	"time"

	"go.laravel.com/config"
)

// configureDatabase reads the DB_* variables an existing installation already has,
// so replacing the PHP image needs no new settings. DATABASE_URL still wins.
func configureDatabase(database *config.Database, env *config.Env) {
	// The columns were created without fractional seconds.
	database.TimePrecision = time.Second
	if database.URL != "" {
		database.Default = ""
		return
	}

	if database.Default == "" {
		database.Default = "sqlite"
	}
	database.Connections = map[string]config.Connection{
		"sqlite": {URL: "sqlite:" + env.String("DB_DATABASE", "database/database.sqlite")},
		"pgsql":  {URL: postgresURL(env)},
	}
	for name, connection := range database.Connections {
		if own := env.String("DB_URL"); own != "" {
			connection.URL = own
		}
		connection.MaxConnections = database.MaxConnections
		connection.TimePrecision = database.TimePrecision
		database.Connections[name] = connection
	}
}

func postgresURL(env *config.Env) string {
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(env.String("DB_USERNAME", "root"), env.String("DB_PASSWORD")),
		Host:     net.JoinHostPort(env.String("DB_HOST", "127.0.0.1"), env.String("DB_PORT", "5432")),
		Path:     "/" + env.String("DB_DATABASE", "laravel"),
		RawQuery: url.Values{"sslmode": {env.String("DB_SSLMODE", "prefer")}}.Encode(),
	}

	return u.String()
}
