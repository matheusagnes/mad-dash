// Package legacy forwards the routes that are not ported yet to the PHP backend.
// It exists only during the rewrite: development and CI run this server in front
// of PHP, production keeps running PHP until everything is ported.
package legacy

import (
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"

	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// Register sends every path no other route matches to target, in any method.
func Register(route *routing.Router, target *url.URL) {
	route.Handle("/{path...}", proxy(target)).
		Limits(web.Limits{Body: web.NoLimit, Uploads: web.NoLimit, Fields: web.NoLimit, Files: web.NoLimit}).
		Timeout(0)
}

func proxy(target *url.URL) http.Handler {
	return &httputil.ReverseProxy{
		Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(target)
			p.Out.Host = p.In.Host
			p.SetXForwarded()
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			slog.WarnContext(r.Context(), "legacy backend did not answer", "path", r.URL.Path, "error", err)
			w.WriteHeader(http.StatusBadGateway)
		},
	}
}
