// Package meaning guesses what the column of a table is for, from its name and from the
// type the database gives it. What it says is a start for people to correct.
package meaning

import (
	"regexp"
	"slices"
	"strings"

	"app/engine/model"
)

var (
	wrapper   = regexp.MustCompile(`^(?:NULLABLE|LOWCARDINALITY)\((.*)\)$`)
	arguments = regexp.MustCompile(`\(.*$`)

	// Databases without a type for dates, such as SQLite, keep them as text.
	dateName = regexp.MustCompile(`(?i)(_date$|^date$|^data$|_data$|_at$|_time$|_datetime$)`)
	dayName  = regexp.MustCompile(`(?i)(_date$|^date$|^data$|_data$)`)
)

// base is the type without its size and without what only says that it may be empty.
func base(native string) string {
	native = strings.ToUpper(strings.TrimSpace(native))
	for {
		inside := wrapper.FindStringSubmatch(native)
		if inside == nil {
			return strings.TrimSpace(arguments.ReplaceAllString(native, ""))
		}
		native = strings.TrimSpace(inside[1])
	}
}

// Type is what a field over the column would be in a model.
func Type(native, name string) model.FieldType {
	native = base(native)
	has := func(parts ...string) bool {
		return slices.ContainsFunc(parts, func(part string) bool { return strings.Contains(native, part) })
	}
	switch {
	case (native == "" || native == "TEXT") && dayName.MatchString(name):
		return model.Date
	case (native == "" || native == "TEXT") && dateName.MatchString(name):
		return model.Datetime
	case has("INTERVAL", "POINT", "RANGE", "ARRAY", "[]"): // INTERVAL has an INT in it
		return model.String
	case has("DATETIME", "TIMESTAMP"):
		return model.Datetime
	case has("DATE"):
		return model.Date
	case has("BOOL"):
		return model.Boolean
	case has("INT", "DEC", "NUMERIC", "NUMBER", "FLOAT", "DOUBLE", "REAL", "MONEY", "SERIAL", "FIXED"):
		return model.Number
	}

	return model.String
}
