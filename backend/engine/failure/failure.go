// Package failure is how the engine refuses something the client asked for. Any other
// error is a fault of ours.
package failure

import (
	"net/http"

	"app/engine/ordered"
)

// Codes a client can receive from the engine. They are keys of the frontend's
// translations.
const (
	Invalid           = "validation.failed"
	InvalidExpression = "dataset.invalid_expression"
	UnknownField      = "dataset.unknown_field"
	FanoutKeyMissing  = "semantic.fanout_key_missing"
	Calculation       = "semantic.invalid_calculation"
	TooManyGroups     = "semantic.too_many_groups"
	InvalidWidget     = "widget.invalid_spec"
	PivotTooLarge     = "pivot.too_large"
	InvalidParams     = "params.invalid"
	Forbidden         = "auth.forbidden"
	SQLForbidden      = "sql.forbidden"
	SQLPiece          = "sql.optional_piece" // a [[ piece ]] that is not one
	SQLList           = "sql.parameter_list" // several values where one fits
	InvalidDatasource = "datasource.invalid"
	NotFound          = "resource.not_found"
	NotPublished      = "dashboard.not_published"
	InvalidRollup     = "rollup.invalid"
	CopyNeedsParams   = "materialization.params_required"
	CopyTooLarge      = "materialization.too_large"
	CopyFailed        = "materialization.failed"
	EngineTooOld      = "query.engine_too_old" // the version of the database
	MetricUnavailable = "alert.metric_unavailable"
)

type Error struct {
	Status  int
	Code    string
	Message string
	// Details is nil when there is nothing to add.
	Details *ordered.Map
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// StatusCode tells the framework that the client is at fault: only our faults are reported.
func (e *Error) StatusCode() int { return e.Status }

// New refuses with status 422.
func New(code, message string, details *ordered.Map) *Error {
	return &Error{Status: http.StatusUnprocessableEntity, Code: code, Message: message, Details: details}
}

// Details builds the map from names and values in turn. An empty value is left out.
func Details(pairs ...any) *ordered.Map {
	details := &ordered.Map{}
	for i := 0; i+1 < len(pairs); i += 2 {
		if value := pairs[i+1]; value != "" {
			details.Set(pairs[i].(string), value)
		}
	}
	if details.Len() == 0 {
		return nil
	}

	return details
}
