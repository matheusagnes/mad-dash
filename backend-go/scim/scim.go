// Package scim is the protocol identity providers speak to say who works in an
// organization: RFC 7643 for the resources and RFC 7644 for the requests. It does not
// touch the database.
package scim

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.laravel.com/db"
	"go.laravel.com/web"
)

// Error is a failure in the words of the protocol. Providers show Detail to whoever
// watches the synchronization.
type Error struct {
	Status int
	Type   string
	Detail string
}

func (e *Error) Error() string   { return "scim: " + e.Detail }
func (e *Error) StatusCode() int { return e.Status }

func badRequest(kind, format string, values ...any) *Error {
	return &Error{http.StatusBadRequest, kind, fmt.Sprintf(format, values...)}
}

func InvalidValue(format string, values ...any) *Error {
	return badRequest("invalidValue", format, values...)
}

func Mutability(format string, values ...any) *Error {
	return badRequest("mutability", format, values...)
}

func invalidSyntax(format string, values ...any) *Error {
	return badRequest("invalidSyntax", format, values...)
}

func Uniqueness(detail string) *Error { return &Error{http.StatusConflict, "uniqueness", detail} }

func NotFound(detail string) *Error { return &Error{Status: http.StatusNotFound, Detail: detail} }

// Unauthorized does not say why: whoever tries tokens would learn which ones existed.
func Unauthorized() *Error {
	return &Error{Status: http.StatusUnauthorized, Detail: "Invalid or revoked SCIM token."}
}

var unexpected = map[int]string{
	http.StatusBadRequest:            "The request could not be understood.",
	http.StatusNotFound:              "Resource not found.",
	http.StatusMethodNotAllowed:      "Method not allowed on this endpoint.",
	http.StatusRequestEntityTooLarge: "The request is too large. Send fewer members at a time.",
	http.StatusTooManyRequests:       "Too many provisioning requests — retry later.",
}

// Render writes the errors of this channel, and leaves the others alone.
func Render(r *web.Request, err error) *web.Response {
	if !r.Is("scim/*") {
		return nil
	}
	known, ok := errors.AsType[*Error](err)
	if !ok {
		known = &Error{Status: web.StatusOf(err)}
		if db.IsNotFound(err) {
			known.Status = http.StatusNotFound
		}
		if known.Status == http.StatusBadRequest {
			known.Type = "invalidSyntax"
		}
		known.Detail = unexpected[known.Status]
		if known.Detail == "" {
			known.Detail = "The provisioning request could not be completed."
		}
	}

	return Answer(struct {
		Schemas []string `json:"schemas"`
		Status  string   `json:"status"`
		Type    string   `json:"scimType,omitzero"`
		Detail  string   `json:"detail"`
	}{[]string{"urn:ietf:params:scim:api:messages:2.0:Error"}, strconv.Itoa(known.Status), known.Type, known.Detail}).
		WithStatus(known.Status)
}

func Answer(resource any) *web.Response {
	return web.JSON(resource).WithHeader("Content-Type", "application/scim+json")
}

// Object is a JSON object with its names in lower case, since the protocol does not tell
// them apart.
type Object map[string]any

func ReadObject(body []byte) (Object, error) {
	var decoded map[string]any
	if err := json.Unmarshal(body, &decoded); err != nil || len(decoded) == 0 {
		return nil, invalidSyntax("The request body must be a JSON object.")
	}

	return lowered(decoded)
}

func lowered(object map[string]any) (Object, error) {
	out := Object{}
	for name, value := range object {
		value, err := loweredValue(value)
		if err != nil {
			return nil, err
		}
		name = strings.ToLower(name)
		if _, twice := out[name]; twice {
			return nil, invalidSyntax("The attribute %q is there twice.", name)
		}
		out[name] = value
	}

	return out, nil
}

func loweredValue(value any) (any, error) {
	switch value := value.(type) {
	case map[string]any:
		return lowered(value)
	case []any:
		for i := range value {
			item, err := loweredValue(value[i])
			if err != nil {
				return nil, err
			}
			value[i] = item
		}
	}

	return value, nil
}

// longest is what the columns hold.
const longest = 255

// text reads an attribute that is a string. Missing and null are the empty one.
func text(attribute string, value any) (string, error) {
	if value == nil {
		return "", nil
	}
	read, ok := value.(string)
	read = strings.TrimSpace(read)
	switch {
	case !ok || strings.ContainsRune(read, 0):
		return "", InvalidValue("`%s` must be a string.", attribute)
	case utf8.RuneCountInString(read) > longest:
		return "", InvalidValue("`%s` is longer than %d characters.", attribute, longest)
	}

	return read, nil
}

// identifier is the externalId, which may be taken away.
func identifier(value any) (*string, error) {
	read, err := text("externalId", value)
	if read == "" {
		return nil, err
	}

	return &read, err
}

// truth reads a boolean, which some providers send as text.
func truth(attribute string, value any) (bool, error) {
	if read, ok := value.(bool); ok {
		return read, nil
	}
	if read, ok := value.(string); ok {
		switch strings.ToLower(strings.TrimSpace(read)) {
		case "true":
			return true, nil
		case "false":
			return false, nil
		}
	}

	return false, InvalidValue("`%s` must be true or false.", attribute)
}
