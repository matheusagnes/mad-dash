package health

import (
	"go.laravel.com/web"

	"app/api"
	"app/release"
)

// Show says that the process answers. It asks nothing of the database, so that nobody
// restarts a healthy server because the database blinked.
func Show(r *web.Request) *web.Response {
	return api.OK(struct {
		Status  string `json:"status"`
		Version string `json:"version"`
	}{"ok", release.Version()})
}
