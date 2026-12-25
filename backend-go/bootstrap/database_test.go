package bootstrap

import (
	"testing"

	"go.laravel.com/config"
)

func TestTheDatabaseComesFromTheVariablesPHPUses(t *testing.T) {
	for name, tt := range map[string]struct {
		env  map[string]string
		want string
	}{
		"nothing set": {nil, "sqlite:database/database.sqlite"},
		"sqlite file": {map[string]string{"DB_CONNECTION": "sqlite", "DB_DATABASE": "/data/app.sqlite"}, "sqlite:/data/app.sqlite"},
		"postgres": {
			map[string]string{"DB_CONNECTION": "pgsql", "DB_HOST": "db", "DB_DATABASE": "mad_dash", "DB_USERNAME": "mad", "DB_PASSWORD": "p@ss/w:rd%"},
			"postgres://mad:p%40ss%2Fw%3Ard%25@db:5432/mad_dash?sslmode=prefer",
		},
		"postgres with tls": {
			map[string]string{"DB_CONNECTION": "pgsql", "DB_HOST": "db", "DB_PORT": "6432", "DB_DATABASE": "d", "DB_USERNAME": "u", "DB_SSLMODE": "verify-full"},
			"postgres://u:@db:6432/d?sslmode=verify-full",
		},
		"mysql":        {map[string]string{"DB_CONNECTION": "mysql", "DB_USERNAME": "u", "DB_PASSWORD": "p"}, "mysql://u:p@127.0.0.1:3306/laravel"},
		"DB_URL":       {map[string]string{"DB_CONNECTION": "pgsql", "DB_HOST": "ignored", "DB_URL": "postgres://u@h/d"}, "postgres://u@h/d"},
		"DATABASE_URL": {map[string]string{"DB_CONNECTION": "pgsql", "DATABASE_URL": "sqlite::memory:"}, "sqlite::memory:"},
	} {
		t.Run(name, func(t *testing.T) {
			env := config.NewEnv(tt.env)
			database := config.FromEnv(env).Database
			configureDatabase(&database, env)

			got := database.URL
			if database.Default != "" {
				got = database.Connections[database.Default].URL
			}
			if got != tt.want {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}
