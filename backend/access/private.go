package access

import "go.laravel.com/web"

// Private keeps proxies from storing answers, which are for one user, unless the
// handler said otherwise.
type Private struct{}

func (Private) Handle(r *web.Request, next web.Next) *web.Response {
	response := next(r)
	if response.Header.Get("Cache-Control") == "" {
		response = response.WithHeader("Cache-Control", "no-cache, private")
	}

	return response
}
