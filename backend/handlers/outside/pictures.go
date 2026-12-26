package outside

import (
	"go.laravel.com/web"

	"app/deliveries"
)

// Picture is a chart that a message shows. The address is the only key to it.
func Picture(r *web.Request) *web.Response {
	return web.File(deliveries.PictureFile(r, r.PathValue("token")))
}
