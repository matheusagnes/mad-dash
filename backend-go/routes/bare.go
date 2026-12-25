package routes

import (
	"net/url"

	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/legacy"
)

// Bare returns the routes that run outside the API: only the way to PHP, when
// LEGACY_URL names it.
func Bare(target *url.URL) func(*routing.Router, *config.Config) {
	return func(route *routing.Router, _ *config.Config) {
		if target != nil {
			legacy.Register(route, target)
		}
	}
}
