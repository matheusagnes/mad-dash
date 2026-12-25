package routes

import (
	"net/http/httputil"
	"net/url"
	"os"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/handlers/collections"
	"app/tenant"
)

func API(route *routing.Router, cfg *config.Config) {
	signed := route.Middleware(auth.Via(tenant.SanctumUser))
	signed.Middleware(tenant.Resolve{}).Get("/v1/collections", collections.Index)

	// Everything not ported yet keeps being answered by PHP.
	if target, err := url.Parse(os.Getenv("LEGACY_URL")); err == nil && target.Host != "" {
		route.Handle("/{path...}", &httputil.ReverseProxy{Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(target)
			p.SetXForwarded()
		}})
	}
}
