package sqlgen

import (
	"errors"
	"slices"
	"time"

	"app/engine/model"
	"app/engine/period"
	"app/engine/timezone"
)

// Dated gives a filter on a date the days of its periods. "= last-1-month" is all of that
// month, ">=" is since its first day, and "<=" is until its last.
func (o Options) Dated(filter model.Filter) (model.Filter, error) {
	if !Moves(filter) {
		return filter, nil
	}
	today, err := o.Today()
	if err != nil {
		return filter, err
	}

	return dated(filter, today)
}

func dated(filter model.Filter, today period.Day) (model.Filter, error) {
	values, isList := filter.Value.([]any)
	if !isList {
		values = []any{filter.Value}
	}
	days := make([]any, len(values))
	for i, value := range values {
		text, _ := value.(string)
		p, ok := period.Parse(text)
		if !ok {
			days[i] = value

			continue
		}
		first, last := period.First(text, today), period.Last(text, today)
		days[i] = first
		switch filter.Op {
		case ">", "<=":
			days[i] = last
		case "between":
			if i > 0 {
				days[i] = last
			}
		case "=":
			filter.Period = text
			if !p.IsDay() {
				filter.Op, filter.Value = "between", []any{first, last}

				return filter, nil
			}
		case "!=", "in", "not_in":
			if !p.IsDay() {
				return filter, refuse(filter.Field, "Op '%s' on '%s' takes days, and '%s' is a period.", filter.Op, filter.Field, text)
			}
		}
	}
	filter.Value = days
	if !isList {
		filter.Value = days[0]
	}

	return filter, nil
}

// Moves tells whether a filter on a date has a period, which means other days tomorrow.
func Moves(filter model.Filter) bool {
	values, isList := filter.Value.([]any)
	if !isList {
		values = []any{filter.Value}
	}

	return slices.ContainsFunc(values, func(value any) bool {
		text, _ := value.(string)
		_, ok := period.Parse(text)

		return ok
	})
}

// Today is the day that the periods count from.
func (o Options) Today() (period.Day, error) {
	if o.Now.IsZero() {
		return period.Day{}, errors.New("sqlgen: a period needs Options.Now")
	}
	zone, err := time.LoadLocation(o.Timezone) // UTC when empty
	if err != nil {
		return period.Day{}, err
	}

	return period.Day{Time: period.Today(o.Now, zone), Week: o.Week}, nil
}

// span is what somebody means by a value: a moment, or a whole day when it has no time.
type span struct {
	from, to fragment // to is the start of the next day
	day      bool
}

// compareMoments keeps the days of a filter the same as those of a chart: they begin at
// midnight in the zone, and "until the 31st" includes that day. The column is compared as
// it is, so that an index or a partition still serves.
func (w *writer) compareMoments(left fragment, filter model.Filter) (fragment, error) {
	values, err := operands(filter)
	if err != nil {
		return fragment{}, err
	}
	spans := make([]span, len(values))
	for i, value := range values {
		if spans[i], err = w.span(value, filter.Field); err != nil {
			return fragment{}, err
		}
	}
	first, last := spans[0], spans[len(spans)-1]

	switch filter.Op {
	case ">=":
		return format("({0} >= {1})", left, first.from), nil
	case "<":
		return format("({0} < {1})", left, first.from), nil
	case ">":
		if first.day {
			return format("({0} >= {1})", left, first.to), nil
		}

		return format("({0} > {1})", left, first.from), nil
	case "<=":
		return format("({0} {1})", left, last.until()), nil
	case "between":
		return format("({0} >= {1} and {0} {2})", left, first.from, last.until()), nil
	}

	matches := make([]fragment, len(spans))
	for i, span := range spans {
		if span.day {
			matches[i] = format("({0} >= {1} and {0} < {2})", left, span.from, span.to)
		} else {
			matches[i] = format("({0} = {1})", left, span.from)
		}
	}
	if filter.Op == "!=" || filter.Op == "not_in" {
		return format("(not ({0}))", joinAll(matches, " or ")), nil
	}
	if len(matches) == 1 {
		return matches[0], nil
	}

	return format("({0})", joinAll(matches, " or ")), nil
}

func (s span) until() fragment {
	if s.day {
		return format("< {0}", s.to)
	}

	return format("<= {0}", s.from)
}

func (w *writer) span(v any, ref string) (span, error) {
	checked, err := checkValue(v, model.Datetime, ref)
	if err != nil {
		return span{}, err
	}
	text := checked.(string)
	if at, err := time.Parse(time.DateTime, text); err == nil {
		from, err := w.moment(at)

		return span{from: from}, err
	}
	at, err := time.Parse(time.DateOnly, text)
	if err != nil {
		return span{}, err
	}
	from, err := w.moment(at)
	if err != nil {
		return span{}, err
	}
	to, err := w.moment(at.AddDate(0, 0, 1))

	return span{from, to, true}, err
}

// The databases read years of four digits.
var (
	earliest = time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC)
	latest   = time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)
)

// moment is a time on the clocks of the zone, as the database stores it: in UTC, and so
// that neither the zone of the session nor the language of the server changes it.
func (w *writer) moment(clock time.Time) (fragment, error) {
	value := func(text string) fragment { return w.dated(value(text)) }
	// SQLite groups by the days of UTC, having no zones, and the filter has to agree.
	if w.options.Timezone == "" || w.name == SQLite {
		clock = within(clock)
		// Without the time, it also compares with a date that is stored as a text.
		if clock.Equal(clock.Truncate(24 * time.Hour)) {
			return value(clock.Format(time.DateOnly)), nil
		}

		return value(clock.Format(time.DateTime)), nil
	}

	at, err := timezone.Start(w.options.Timezone, clock)
	if err != nil {
		return fragment{}, err
	}
	at = within(at)
	switch w.name {
	case PostgreSQL:
		// A column without a zone ignores the +00.
		return value(at.Format("2006-01-02 15:04:05+00")), nil
	case SQLServer:
		return value(at.Format("2006-01-02T15:04:05")), nil
	case ClickHouse:
		// It would read a text in the zone of the column. The first type is the one of most
		// columns, and holds the years from 1970 to 2105.
		template := "toDateTime({0}, 'UTC')"
		if at.Year() < 1970 || at.Year() > 2105 {
			template = "toDateTime64({0}, 0, 'UTC')"
		}

		return format(template, value(at.Format(time.DateTime))), nil
	}

	return value(at.Format(time.DateTime)), nil
}

// dated writes a text that is next to a date.
func (d *dialect) dated(text fragment) fragment {
	if d.typedDates {
		return format("cast({0} as timestamp)", text)
	}

	return text
}

func within(at time.Time) time.Time {
	if at.Before(earliest) {
		return earliest
	}
	if at.After(latest) {
		return latest
	}

	return at
}
