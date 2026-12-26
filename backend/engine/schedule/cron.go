package schedule

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"app/engine/timezone"
)

// cron is an expression of five fields, with a bit for each value that it has.
type cron struct {
	minutes, hours, days, months, weekdays uint64
	// Without one of them any day will do. With both, a day of either.
	anyDay, anyWeekday bool
}

// longest is how far the next time may be: the 29th of February, across a year like 2100.
const longest = 8*366 + 1

var longestMonths = [...]int{31, 29, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}

func parseCron(expression string) (*cron, error) {
	fields := strings.Fields(expression)
	if len(fields) != 5 {
		return nil, &Invalid{"cron", "A cron expression has five fields: minute, hour, day of the month, month and day of the week."}
	}
	c := &cron{anyDay: fields[2] == "*", anyWeekday: fields[4] == "*"}
	for i, field := range []struct {
		into        *uint64
		first, last int
	}{{&c.minutes, 0, 59}, {&c.hours, 0, 23}, {&c.days, 1, 31}, {&c.months, 1, 12}, {&c.weekdays, 0, 7}} {
		bits, err := bitsOf(fields[i], field.first, field.last)
		if err != nil {
			return nil, err
		}
		*field.into = bits
	}
	c.weekdays |= c.weekdays >> 7 & 1 // 7 is Sunday too
	if !c.anyWeekday {
		return c, nil
	}
	for month, days := range longestMonths {
		if c.months&(1<<(month+1)) != 0 && c.days&(1<<(days+1)-1) != 0 {
			return c, nil
		}
	}

	return nil, &Invalid{"cron", "That day never comes."}
}

// bitsOf reads a list of numbers and ranges, each one with a step or not, such as 1-5,10/2.
func bitsOf(field string, first, last int) (uint64, error) {
	wrong := &Invalid{"cron", fmt.Sprintf("%q is not a list of numbers from %d to %d.", field, first, last)}
	number := func(text string) (int, bool) {
		n, err := strconv.Atoi(text)

		return n, err == nil && n >= first && n <= last && text[0] != '+'
	}
	var bits uint64
	for part := range strings.SplitSeq(field, ",") {
		values, step, isStepped := strings.Cut(part, "/")
		from, to, each := first, last, 1
		if isStepped {
			var err error
			if each, err = strconv.Atoi(step); err != nil || each < 1 || each > last {
				return 0, wrong
			}
		}
		if values != "*" {
			begin, end, isRange := strings.Cut(values, "-")
			var ok bool
			if from, ok = number(begin); !ok {
				return 0, wrong
			}
			switch {
			case isRange:
				if to, ok = number(end); !ok || to < from {
					return 0, wrong
				}
			case !isStepped:
				to = from
			}
		}
		for n := from; n <= to; n += each {
			bits |= 1 << n
		}
	}

	return bits, nil
}

func (c *cron) on(day time.Time) bool {
	if c.months&(1<<day.Month()) == 0 {
		return false
	}
	inMonth, inWeek := c.days&(1<<day.Day()) != 0, c.weekdays&(1<<day.Weekday()) != 0
	switch {
	case c.anyDay:
		return inWeek
	case c.anyWeekday:
		return inMonth
	}

	return inMonth || inWeek
}

// find goes minute by minute through the days that it is on. When the clocks go back, what the
// hour that repeats has happens once.
func (c *cron) find(zone string, now time.Time, step int, wanted func(time.Time) bool) (time.Time, error) {
	year, month, date := now.Date()
	hour, minute, _ := now.Clock()
	for i := range longest {
		day := time.Date(year, month, date+i*step, 0, 0, 0, 0, time.UTC)
		if !c.on(day) {
			continue
		}
		for n := range 24 * 60 {
			if step < 0 {
				n = 24*60 - 1 - n
			}
			if c.hours&(1<<(n/60)) == 0 || c.minutes&(1<<(n%60)) == 0 || i == 0 && (n-hour*60-minute)*step < 0 {
				continue
			}
			at, err := timezone.Start(zone, day.Add(time.Duration(n)*time.Minute))
			if err != nil || wanted(at) {
				return at, err
			}
		}
	}

	return time.Time{}, &Invalid{"cron", "That day never comes."}
}
