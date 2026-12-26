package access

import (
	"go.laravel.com/web"

	"app/audit"
	"app/models"
)

// Channel remembers which way a request came in, and from where, for the audit trail.
type Channel struct{ Name models.Channel }

func (m Channel) Handle(r *web.Request, next web.Next) *web.Response {
	return next(r.WithContext(audit.From(r.Context(), m.Name, r.IP())))
}
