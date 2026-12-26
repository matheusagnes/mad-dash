package dashboards

import (
	"go.laravel.com/web"

	"app/api"
	"app/engine/cells"
	"app/input"
)

// Calculate gives the results of a sheet that somebody is writing. It keeps nothing.
func Calculate(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	written, _ := data.Get("sheet")
	sheet, err := cells.Parse(written, "sheet")
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(sheet.Table())
}
