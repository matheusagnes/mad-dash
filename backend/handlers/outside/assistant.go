package outside

import (
	"go.laravel.com/web"

	"app/api"
	"app/explainer"
	"app/outside"
)

// Ask answers a question about the dashboard. It changes nothing, so it is a GET, as all
// that a page of another site may send.
func Ask(r *web.Request) *web.Response {
	visit := outside.Of(r)
	document, err := open(r, visit)
	if err != nil {
		return web.Fail(err)
	}
	answer, err := explainer.Ask(r, visit, document, r.URL.Query().Get("q"))
	if err != nil {
		return web.Fail(err)
	}

	return api.WithMeta(map[string]string{"answer": answer.Text}, map[string]any{"usage": answer.Quota})
}
