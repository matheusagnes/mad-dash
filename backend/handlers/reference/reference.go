// Package reference gives the description of the API itself.
package reference

import (
	"go.laravel.com/web"

	"app/openapi"
)

// Show answers without an account: it says nothing that the source, which is public, does not.
func Show(r *web.Request) *web.Response {
	return web.Text(string(openapi.Document)).
		WithHeader("Content-Type", "application/json").
		WithHeader("Cache-Control", "public, max-age=300").
		WithHeader("Access-Control-Allow-Origin", "*")
}
