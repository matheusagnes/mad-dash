package outside

import (
	"errors"
	"io/fs"

	"go.laravel.com/web"

	"app/api"
	"app/deliveries"
)

// Chart is a picture that a message shows. The address is the only key to it.
func Chart(r *web.Request) *web.Response {
	path, err := deliveries.Picture(r, r.PathValue("token"))
	if errors.Is(err, fs.ErrNotExist) {
		err = api.NotFound()
	}
	if err != nil {
		return web.Fail(err)
	}

	return web.File(path)
}
