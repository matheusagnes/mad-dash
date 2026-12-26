package sqlgen

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"app/engine/model"
)

// Buckets that are not a period of the calendar. The ones that come around are numbers, so
// that they sort: Monday is 1, January is 1, and the hours go from 0 to 23.
const (
	HourOfDay   = "hour-of-day"
	DayOfWeek   = "day-of-week"
	MonthOfYear = "month-of-year"
	// Range puts numbers together, from a multiple of the step until before the next one.
	Range = "range"
)

var (
	// Calendar are the periods that a control of a dashboard can change into one another.
	Calendar = []string{"day", "week", "month", "quarter", "year"}
	buckets  = append([]string{"hour"}, append(slices.Clone(Calendar), HourOfDay, DayOfWeek, MonthOfYear, Range)...)

	extracted = map[string]string{HourOfDay: "hour", MonthOfYear: "month"}
	// kinds are how the numbers of a bucket are written for people.
	kinds = map[string]string{HourOfDay: model.Hour, DayOfWeek: model.Weekday, MonthOfYear: model.Month, Range: model.Range}
)

// IsCalendar tells whether it groups by days, weeks, months, quarters or years.
func (d Dimension) IsCalendar() bool { return slices.Contains(Calendar, d.Bucket) }

// IsValue tells whether the group is a value that a filter on the field can look for. A
// Tuesday is not one, nor is a range.
func (d Dimension) IsValue() bool { return d.Bucket == "" || d.IsCalendar() }

// Type is the one of the groups, for a field of some type.
func (d Dimension) Type(of model.FieldType) model.FieldType {
	switch {
	case d.Bucket == "":
		return of
	case d.Bucket == "hour":
		return model.Datetime
	case d.IsCalendar():
		return model.Date
	}

	return model.Number
}

// NeedsStep tells whether the width of the ranges is still to be chosen, from the numbers
// that there are.
func (d Dimension) NeedsStep() bool { return d.Bucket == Range && d.Step == 0 }

// ranges is how many of them an automatic step is after.
const ranges = 10

// StepFor is a width that people count with, for around ten ranges.
func StepFor(low, high float64) float64 {
	width := (high - low) / ranges
	if !(width > 0) || math.IsInf(width, 0) {
		return 1
	}
	power := math.Pow(10, math.Floor(math.Log10(width)))
	for _, nice := range []float64{1, 2, 2.5, 5} {
		if width <= nice*power {
			return tidy(nice * power)
		}
	}

	return tidy(10 * power)
}

// tidy takes away what a float64 adds to 0.3.
func tidy(step float64) float64 {
	const digits = 12
	scale := math.Pow(10, digits-math.Ceil(math.Log10(step)))
	if math.IsInf(scale, 0) || scale == 0 {
		return step
	}

	return math.Round(step*scale) / scale
}

// bucket groups a field that was read.
func (w *writer) bucket(read fragment, field *model.Field, dimension Dimension) (fragment, Column, error) {
	name := dimension.Field
	column := Column{Type: dimension.Type(field.Type), Bucket: dimension.Bucket}
	if !slices.Contains(buckets, dimension.Bucket) {
		return read, column, refuse(name, "Unknown bucket '%s' (use: %s).", dimension.Bucket, strings.Join(buckets, ", "))
	}
	if kind := kinds[dimension.Bucket]; kind != "" {
		column.Format = &model.Format{Kind: kind, NoSum: true, Step: dimension.Step}
		if kind == model.Weekday {
			column.Format.First = int(w.options.Week)
		}
	}

	if dimension.Bucket == Range {
		if field.Type != model.Number {
			return read, column, refuse(name, "Ranges require a number field ('%s' is %s).", name, field.Type)
		}
		if dimension.NeedsStep() {
			return read, column, refuse(name, "The ranges of '%s' need a step here, such as 10.", name)
		}

		return w.rangeOf(read, dimension.Step), column, nil
	}

	hours := dimension.Bucket == "hour" || dimension.Bucket == HourOfDay
	switch {
	case field.Type == model.Date && hours:
		return read, column, refuse(name, "'%s' is a date without a time, so it has no hours.", name)
	case field.Type == model.Date:
		// A calendar date is the same day in every zone.
	case field.Type == model.Datetime:
		if w.options.Timezone != "" && !w.model.isLocal(name) {
			var err error
			if read, err = w.localTime(read, w.options.Timezone, w.options.Now); err != nil {
				return read, column, err
			}
		}
	default:
		return read, column, refuse(name, "Bucket requires a date field ('%s' is %s).", name, field.Type)
	}
	if _, ok := w.buckets[dimension.Bucket]; !ok {
		return w.extractUnit(extracted[dimension.Bucket], read), column, nil
	}

	return w.begin(dimension.Bucket, read), column, nil
}

// begin is where the period of a date begins. The databases know the weeks from Monday: any
// other one is found by moving the days there and back.
func (w *writer) begin(unit string, read fragment) fragment {
	if unit != "week" || w.options.Week == 0 {
		return format(w.buckets[unit], read)
	}
	move := func(date fragment, by int) fragment {
		return format(w.buckets["day"], w.add("day", raw(strconv.Itoa(by)), date))
	}
	monday := format(w.buckets["week"], move(format(w.buckets["day"], read), -int(w.options.Week)))

	return move(monday, int(w.options.Week))
}

// rangeOf is where the range of a number begins. A step such as 0.05 is a division by 20:
// three times 0.05 is not 0.15 for a database that keeps no decimals.
func (w *writer) rangeOf(number fragment, step float64) fragment {
	if parts := math.Round(1 / step); step < 1 && math.Abs(parts*step-1) < 1e-9 {
		return format("({0} / {1})", w.call("floor", []fragment{format("({0} * {1})", number, w.fixed(parts))}), w.divisor(parts))
	}

	return format("({0} * {1})", w.call("floor", []fragment{format("({0} / {1})", number, w.divisor(step))}), w.fixed(step))
}

// divisor is fixed for what divides. In Firebird, Trino, Druid and Spark a division has few
// more decimals than its numbers, or none, so there it is not a decimal.
func (w *writer) divisor(number float64) fragment {
	if w.name == Firebird || w.name == Trino || w.name == Druid || w.name == Spark {
		return format(w.casts["number"], w.fixed(number))
	}

	return w.fixed(number)
}

// fixed writes a number that is ours as it is, and never as an integer: those would divide
// without decimals.
func (w *writer) fixed(number float64) fragment {
	text := strconv.FormatFloat(number, 'f', -1, 64)
	if !strings.Contains(text, ".") {
		text += ".0"
	}

	return raw(text)
}
