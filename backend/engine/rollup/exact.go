package rollup

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"time"

	"app/engine/model"
	"app/engine/period"
	"app/engine/sqlgen"
)

var (
	decimal  = regexp.MustCompile(`\A[+-]?([0-9]+(\.[0-9]*)?|\.[0-9]+)([eE][+-]?[0-9]+)?\z`)
	moment   = regexp.MustCompile(`\A[0-9]{4}-[0-9]{2}-[0-9]{2}([ T][0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]+)?(\+00(:00)?|Z)?)?\z`)
	midnight = regexp.MustCompile(`\A([ T]00:00(:00(\.0+)?)?(\+00(:00)?|Z)?)?\z`)
)

// cell gives a value the form SQLite compares and adds as the source does. Its numbers
// have the 15 digits of a float64, or the 19 of an integer.
func cell(value any, kind model.FieldType, engine string) (any, bool) {
	if value == nil {
		return nil, true
	}
	text, isText := value.(string)
	switch kind {
	case model.Number:
		switch value := value.(type) {
		case int64:
			return value, true
		case float64:
			return value, !math.IsNaN(value) && !math.IsInf(value, 0)
		case string:
			if !decimal.MatchString(value) {
				return nil, false
			}
			if n, err := strconv.ParseInt(value, 10, 64); err == nil {
				return n, true
			}
			f, err := strconv.ParseFloat(value, 64)

			return f, err == nil
		}

		return nil, false

	case model.Boolean:
		switch value {
		case true, int64(1):
			return int64(1), true
		case false, int64(0):
			return int64(0), true
		}

		return nil, false

	case model.Date:
		if !isText || len(text) < len(time.DateOnly) {
			return nil, false
		}
		day, clock := text[:len(time.DateOnly)], text[len(time.DateOnly):]
		if at, err := time.Parse(time.DateOnly, day); err != nil || at.Year() == 0 {
			return nil, false
		}
		// There a date is a text already, and is compared as one.
		if engine == sqlgen.SQLite {
			return text, true
		}

		return day, midnight.MatchString(clock)

	case model.Datetime:
		return value, isText && (engine == sqlgen.SQLite || moment.MatchString(text))
	}

	return value, isText
}

// sameTexts tells whether a database takes two texts for the same when SQLite does, byte
// by byte. The usual collations of the others ignore the case, the accents or both.
func sameTexts(engine string) bool { return engine != sqlgen.MySQL && engine != sqlgen.SQLServer }

// sortedTexts tells whether it also orders them by their bytes. PostgreSQL uses a language.
func sortedTexts(engine string) bool { return sameTexts(engine) && engine != sqlgen.PostgreSQL }

// textFilter tells whether a condition on a text keeps the same rows in SQLite.
func textFilter(filter model.Filter, engine string) bool {
	switch filter.Op {
	case "is_null", "is_not_null":
		return true
	case "=", "!=", "in", "not_in":
		return sameTexts(engine)
	case "contains", "starts_with", "ends_with":
		return engine == sqlgen.SQLite // it only ignores the case of the letters without accents
	}

	return sortedTexts(engine)
}

// dayFilter tells whether a condition on a date keeps or leaves each period of a grain as
// a whole. A day in a filter is all of it, so the end of what "until the 31st" keeps is
// the start of the next day.
func dayFilter(filter model.Filter, grain string) bool {
	whole := func(value any, midnightToo bool, after int) bool {
		text, _ := value.(string)
		if _, ok := period.Parse(text); ok {
			return grain == "day"
		}
		if len(text) < len(time.DateOnly) {
			return false
		}
		clock := text[len(time.DateOnly):]
		at, err := time.Parse(time.DateOnly, text[:len(time.DateOnly)])
		if err != nil || clock != "" && !(midnightToo && midnight.MatchString(clock)) {
			return false
		}

		return starts(at.AddDate(0, 0, after), grain)
	}

	switch filter.Op {
	case "is_null", "is_not_null":
		return true
	case ">=", "<":
		return whole(filter.Value, true, 0)
	case ">", "<=":
		return whole(filter.Value, false, 1)
	case "between":
		values, _ := filter.Value.([]any)

		return len(values) == 2 && whole(values[0], true, 0) && whole(values[1], false, 1)
	case "in", "not_in":
		values, _ := filter.Value.([]any)

		return grain == "day" && !slices.ContainsFunc(values, func(value any) bool { return !whole(value, false, 0) })
	}

	return grain == "day" && whole(filter.Value, false, 0)
}

func starts(day time.Time, grain string) bool {
	switch grain {
	case "week":
		return day.Weekday() == time.Monday
	case "month":
		return day.Day() == 1
	case "quarter":
		return day.Day() == 1 && (day.Month()-1)%3 == 0
	case "year":
		return day.YearDay() == 1
	}

	return true
}

// textual tells whether the values of a field are compared as texts.
func textual(field *model.Field) bool { return field != nil && field.Type == model.String }
