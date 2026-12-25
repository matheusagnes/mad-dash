package services

import (
	"strings"

	"go.laravel.com/config"
)

// Settings are the MD_* variables of an installation, with the names and defaults of
// config/mad-dash.php and config/demo.php.
type Settings struct {
	RegistrationEnabled bool // MD_REGISTRATION_ENABLED
	AuthPerMinute       int  // MD_AUTH_PER_MINUTE
	Demo                bool // MD_DEMO_MODE

	StudioURL string // MD_STUDIO_URL

	TrustedIPs []string // MD_OBSERVABILITY_TRUSTED_IPS
	ProbeToken string   // MD_PROBE_TOKEN
	ReadyQueue string   // MD_READY_QUEUE
}

func settings(env *config.Env) Settings {
	return Settings{
		RegistrationEnabled: env.Bool("MD_REGISTRATION_ENABLED", true),
		AuthPerMinute:       env.Int("MD_AUTH_PER_MINUTE", 5),
		Demo:                env.Bool("MD_DEMO_MODE", false),

		StudioURL: strings.TrimRight(env.String("MD_STUDIO_URL", env.String("APP_URL", "http://localhost")), "/"),

		TrustedIPs: strings.Split(env.String("MD_OBSERVABILITY_TRUSTED_IPS", "127.0.0.1,::1"), ","),
		ProbeToken: env.String("MD_PROBE_TOKEN"),
		ReadyQueue: env.String("MD_READY_QUEUE", "default"),
	}
}
