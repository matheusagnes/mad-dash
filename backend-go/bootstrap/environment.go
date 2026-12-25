package bootstrap

import (
	"net"
	"net/url"
	"strings"

	"go.laravel.com/config"
)

// environment translates the variables whose values differ between the PHP framework
// and this one, so an existing installation keeps its settings file unchanged.
func environment(env *config.Env) *config.Env {
	changed := map[string]string{}
	translate := func(name string, to func(value string) string) {
		if value := env.String(name); value != "" {
			changed[name] = to(strings.ToLower(value))
		}
	}

	// PHP's channels all end in the container's log or in a file; here it is always
	// standard error.
	translate("LOG_CHANNEL", func(channel string) string {
		if channel == "json" {
			changed["LOG_FORMAT"] = "json"
		}

		return "stderr"
	})
	translate("CACHE_STORE", func(store string) string {
		switch store {
		case "array":
			return "memory"
		case "file":
			return "database"
		}

		return store
	})
	translate("MAIL_MAILER", func(mailer string) string {
		if mailer == "array" {
			return "log"
		}

		return mailer
	})
	translate("BROADCAST_CONNECTION", func(string) string { return "discard" })

	// PHP uses the database when these are missing; here that depends on DATABASE_URL.
	for _, name := range []string{"CACHE_STORE", "QUEUE_CONNECTION"} {
		if env.String(name) == "" {
			changed[name] = "database"
		}
	}

	// The two backends encode cached values and jobs differently, so neither may read
	// the other's.
	changed["CACHE_PREFIX"] = env.String("CACHE_PREFIX", "mad_dash_") + "go_"
	changed["DB_CACHE_TABLE"] = "go_cache"
	changed["DB_CACHE_LOCK_TABLE"] = "go_cache_locks"
	changed["DB_QUEUE_TABLE"] = "go_jobs"
	changed["DB_QUEUE_FAILED_TABLE"] = "go_failed_jobs"

	if host := env.String("REDIS_HOST"); host != "" && env.String("REDIS_URL") == "" {
		changed["REDIS_URL"] = redisURL(env, host)
	}

	return env.With(changed)
}

func redisURL(env *config.Env, host string) string {
	u := url.URL{Scheme: "redis"}
	if scheme, name, ok := strings.Cut(host, "://"); ok {
		host = name
		if scheme == "tls" || scheme == "rediss" {
			u.Scheme = "rediss"
		}
	}
	u.Host = net.JoinHostPort(host, env.String("REDIS_PORT", "6379"))
	if password := env.String("REDIS_PASSWORD"); password != "" {
		u.User = url.UserPassword(env.String("REDIS_USERNAME"), password)
	}

	return u.String()
}
