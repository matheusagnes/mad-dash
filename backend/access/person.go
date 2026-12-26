package access

import (
	"net/http"
	"strings"

	"go.laravel.com/web"

	"app/api"
	"app/models"
)

// Person keeps the keys of the API out of what decides who enters: other keys, sessions,
// passwords, members and single sign-on. Whoever steals one must not be able to make another
// way in for themselves. A public link that it made is another matter: see outside.MadeBy.
type Person struct{}

func (Person) Handle(r *web.Request, next web.Next) *web.Response {
	if user := r.User[models.User](); user != nil && user.Service {
		return web.Fail(api.Fail(http.StatusForbidden, api.AuthForbidden, "An API key cannot do this.",
			map[string]string{"reason": "api_key"}))
	}

	return next(r)
}

// reads tells whether a request only asks for something.
func reads(r *web.Request) bool {
	return onlyReads(strings.TrimPrefix(r.Route().Name, "v1."), r.Method)
}
