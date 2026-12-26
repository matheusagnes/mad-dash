package access

import (
	"go.laravel.com/web"

	"app/services"
)

// Uploads makes room for the largest file that this installation takes, and for what goes
// with it. The body is read right after the middleware.
type Uploads struct{}

// PostFiles is Uploads for the pictures and videos of the social networks.
type PostFiles struct{}

func (PostFiles) Handle(r *web.Request, next web.Next) *web.Response {
	limits := r.Limits()
	limits.Uploads = services.From(r).Settings.Posts.FileBytes + 1<<20
	r.SetLimits(limits)

	return next(r)
}

func (Uploads) Handle(r *web.Request, next web.Next) *web.Response {
	limits := r.Limits()
	limits.Uploads = int64(services.From(r).Settings.UploadKB)<<10 + 1<<20
	r.SetLimits(limits)

	return next(r)
}
