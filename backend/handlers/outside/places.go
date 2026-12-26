package outside

import (
	"encoding/json/jsontext"

	"go.laravel.com/web"

	"app/api"
	"app/engine/places"
)

// Places answers with the outlines of the municipalities of a state, which are public. The
// studio, the links and the embeds draw their maps with them.
func Places(r *web.Request) *web.Response {
	region := places.Of(r.PathValue("uf"))
	if region == nil {
		return web.Fail(api.NotFound())
	}

	return web.JSON(jsontext.Value(region.File)).WithHeader("Cache-Control", "public, max-age=86400")
}
