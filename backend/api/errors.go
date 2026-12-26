// Package api holds the shapes every answer of the API shares: {"data": …} and
// {"error": {"code", "message", "details"}}.
package api

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/engine/failure"
	"app/engine/ordered"
)

// Error is a failure the client is told about.
type Error struct {
	Status  int
	Code    string
	Message string
	// Details is left out of the answer when nil.
	Details any
}

func (e *Error) Error() string   { return e.Code + ": " + e.Message }
func (e *Error) StatusCode() int { return e.Status }

func Fail(status int, code, message string, details ...any) *Error {
	e := &Error{Status: status, Code: code, Message: message}
	if len(details) > 0 {
		e.Details = details[0]
	}

	return e
}

// Invalid lists the rules each field broke.
func Invalid(failures *ordered.Map) *Error {
	return Fail(http.StatusUnprocessableEntity, ValidationFailed, "The request payload is invalid.", failures)
}

// NotFound does not say what is missing: it may exist in another organization.
func NotFound() *Error { return Fail(http.StatusNotFound, ResourceNotFound, "Not found.") }

var unexpected = map[int]Error{
	http.StatusBadRequest:         {Code: RequestMalformed, Message: "The request could not be understood."},
	http.StatusUnauthorized:       {Code: AuthUnauthenticated, Message: "Unauthenticated."},
	http.StatusForbidden:          {Code: AuthForbidden, Message: "Forbidden."},
	http.StatusNotFound:           {Code: ResourceNotFound, Message: "Not found."},
	http.StatusMethodNotAllowed:   {Code: RequestMalformed, Message: "Method not allowed."},
	http.StatusTooManyRequests:    {Code: RateLimitExceeded, Message: "Too many requests."},
	http.StatusServiceUnavailable: {Code: ServiceNotReady, Message: "The service is not available right now."},
}

// Render gives every error the envelope.
func Render(r *web.Request, err error) *web.Response {
	if !r.Is("api/*", "mcp/*") {
		return nil
	}
	shown := known(err)

	return web.JSON(map[string]Body{"error": {shown.Code, shown.Message, shown.Details}}).WithStatus(shown.Status)
}

// Body is what goes inside the envelope of an error.
type Body struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details any    `json:"details,omitzero"`
}

// MarshalJSONTo always writes the details in the same order, so that two errors that say the same
// are the same text.
func (b Body) MarshalJSONTo(to *jsontext.Encoder) error {
	type plain Body

	return json.MarshalEncode(to, plain(b), json.Deterministic(true))
}

// Envelope is Render for who is not reading an answer of HTTP.
func Envelope(err error) Body {
	shown := known(err)

	return Body{shown.Code, shown.Message, shown.Details}
}

// known is what may be said of an error. What the product did not foresee keeps its message
// for the log, since it can hold SQL, paths and hosts.
func known(err error) *Error {
	if known, ok := errors.AsType[*Error](err); ok {
		return known
	}
	if refused, ok := errors.AsType[*failure.Error](err); ok {
		answer := Error{Status: refused.Status, Code: refused.Code, Message: refused.Message}
		if refused.Details != nil {
			answer.Details = refused.Details
		}

		return &answer
	}

	status := web.StatusOf(err)
	if db.IsNotFound(err) {
		status = http.StatusNotFound
	}
	answer, ok := unexpected[status]
	switch {
	case ok:
	case status >= http.StatusInternalServerError:
		answer = Error{Code: InternalUnexpected, Message: "An unexpected error occurred."}
	default:
		answer = Error{Code: RequestMalformed, Message: "The request could not be completed."}
	}
	answer.Status = status

	return &answer
}
