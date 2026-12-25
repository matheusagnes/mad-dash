package services

import "go.laravel.com/config"

// Settings are the MD_* variables of an installation, with the names and defaults of
// config/mad-dash.php and config/demo.php.
type Settings struct {
	RegistrationEnabled bool // MD_REGISTRATION_ENABLED
	AuthPerMinute       int  // MD_AUTH_PER_MINUTE
	Demo                bool // MD_DEMO_MODE
}

func settings(env *config.Env) Settings {
	return Settings{
		RegistrationEnabled: env.Bool("MD_REGISTRATION_ENABLED", true),
		AuthPerMinute:       env.Int("MD_AUTH_PER_MINUTE", 5),
		Demo:                env.Bool("MD_DEMO_MODE", false),
	}
}
