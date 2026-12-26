package connector

import (
	"errors"
	"fmt"
	"regexp"
	"time"

	"app/engine/ordered"
)

// What can go wrong at a service, in a way that a person or a schedule can do something about.
const (
	Unauthorized = "unauthorized" // the credential does not work any more
	Forbidden    = "forbidden"    // it works, and may not read this
	Limited      = "limited"      // too many requests
	Unavailable  = "unavailable"
	Refused      = "refused" // the address is not one that may be called
	Rejected     = "rejected"
	Missing      = "missing"    // there is no such thing
	Unexpected   = "unexpected" // the answer is not what the documentation says
	TooLarge     = "too_large"
	Values       = "values"  // a value does not fit in the type of its column
	Columns      = "columns" // a column that somebody chose is gone
)

// Failure never has the address or the answer of the service, where the secrets are.
type Failure struct {
	Code   string
	Status int
	// Reason is the code that the service gives to it, or the column of a value.
	Reason string
	// After is how long the service asked to wait.
	After time.Duration
}

func (f *Failure) Error() string {
	text := "connector: " + f.Code
	if f.Status != 0 {
		text += fmt.Sprintf(" (%d)", f.Status)
	}
	if f.Reason != "" {
		text += ": " + f.Reason
	}

	return text
}

// Passing tells whether the same request may work later.
func (f *Failure) Passing() bool { return f.Code == Limited || f.Code == Unavailable }

func fail(code, reason string) *Failure { return &Failure{Code: code, Reason: reason} }

// FailureOf gives nil for an error of another kind.
func FailureOf(err error) *Failure {
	failure, _ := errors.AsType[*Failure](err)

	return failure
}

// Is tells whether an error is a failure with one of the codes.
func Is(err error, codes ...string) bool {
	failure, ok := errors.AsType[*Failure](err)
	if !ok {
		return false
	}
	for _, code := range codes {
		if failure.Code == code {
			return true
		}
	}

	return false
}

// A service may repeat a key in its words, and never does in its codes.
var reasonName = regexp.MustCompile(`^[A-Za-z][A-Za-z_.]{1,60}$|^[0-9]{1,10}$`)

func reason(value any) string {
	text := plain(value)
	if !reasonName.MatchString(text) {
		return ""
	}

	return text
}

// decode reads the JSON of an answer.
func decode(body []byte) (any, error) {
	decoded, err := ordered.Decode(body)
	if err != nil {
		return nil, fail(Unexpected, "json")
	}

	return decoded, nil
}
