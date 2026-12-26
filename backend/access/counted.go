package access

import (
	"time"

	"go.laravel.com/web"

	"app/services"
)

// Counted is for the metrics of the installation.
type Counted struct{}

func (Counted) Handle(r *web.Request, next web.Next) *web.Response {
	metrics := services.From(r).Metrics
	if metrics == nil {
		return next(r)
	}
	started := time.Now()
	response := next(r)
	metrics.Request(r.Route().Name, r.Method, response.Status, time.Since(started))

	return response
}
