package access

import (
	"go.laravel.com/web"

	"app/services"
)

// Uploads makes room for the largest file that this installation takes, and for what goes
// with it. The body is read right after the middleware.
type Uploads struct{}

func (Uploads) Handle(r *web.Request, next web.Next) *web.Response {
	limits := r.Limits()
	limits.Uploads = int64(services.From(r).Settings.UploadKB)<<10 + 1<<20
	r.SetLimits(limits)

	return next(r)
}
