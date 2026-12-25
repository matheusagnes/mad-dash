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
		"sqlite":  {URL: "sqlite:" + env.String("DB_DATABASE", "database/database.sqlite")},
		"mysql":   {URL: serverURL(env, "mysql", "3306", mysqlOptions(env))},
		"mariadb": {URL: serverURL(env, "mariadb", "3306", mysqlOptions(env))},
		"pgsql":   {URL: serverURL(env, "postgres", "5432", url.Values{"sslmode": {env.String("DB_SSLMODE", "prefer")}})},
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

func serverURL(env *config.Env, scheme, port string, options url.Values) string {
	u := url.URL{
		Scheme:   scheme,
		User:     url.UserPassword(env.String("DB_USERNAME", "root"), env.String("DB_PASSWORD")),
		Host:     net.JoinHostPort(env.String("DB_HOST", "127.0.0.1"), env.String("DB_PORT", port)),
		Path:     "/" + env.String("DB_DATABASE", "laravel"),
		RawQuery: options.Encode(),
	}

	return u.String()
}

func mysqlOptions(env *config.Env) url.Values {
	options := url.Values{}
	if collation := env.String("DB_COLLATION"); collation != "" {
		options.Set("collation", collation)
	}

	return options
}
