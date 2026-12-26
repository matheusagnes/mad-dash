// Package period reads periods that move with the calendar, like "last-30-days". They are
// stored as they were written, and become days when somebody asks.
//
//	today, yesterday, tomorrow
//	this-month                    the whole of it, also for week, quarter and year
//	month-to-date                 from its first day until today
//	last-3-months                 the three before this one
//	last-3-months-with-current    two before and this one, until today
//	next-2-weeks                  the two after this one
//	next-2-weeks-with-current     from today until the end of the next one
//
// Any of them may end in -from-7-days-ago, which counts from another day than today. Weeks
// begin on the day that the organization chose. frontend/src/shared/period follows the same
// cases, in testdata.
package period

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

const units = `(day|week|month|quarter|year)`

var written = regexp.MustCompile(`\A(?:(today|yesterday|tomorrow)|this-(week|month|quarter|year)|(week|month|quarter|year)-to-date|` +
	`(last|next)-([1-9][0-9]{0,4})-` + units + `s?(-with-current)?)(?:-from-([1-9][0-9]{0,4})-` + units + `s?-ago)?\z`)

// A hundred years of each unit.
var most = map[string]int{"day": 36500, "week": 5200, "month": 1200, "quarter": 400, "year": 100}

// Week is the day that weeks begin on, as the days that it is after Monday.
type Week int

// Day is a day to count from, and where its weeks begin.
type Day struct {
	time.Time
	Week Week
}

// Period is a rule. Its days depend on the day it is asked.
type Period struct {
	name        string // today, yesterday, tomorrow, this, to-date, last or next
	unit        string
	count       int
	withCurrent bool

	ago     int // how far back it counts from, in agoUnit
	agoUnit string
}

// Parse tells whether a text is a period.
func Parse(text string) (Period, bool) {
	match := written.FindStringSubmatch(text)
	if match == nil {
		return Period{}, false
	}
	p := Period{name: match[1], agoUnit: match[9], withCurrent: match[7] != ""}
	switch {
	case match[2] != "":
		p.name, p.unit = "this", match[2]
	case match[3] != "":
		p.name, p.unit = "to-date", match[3]
	case match[4] != "":
		p.name, p.unit = match[4], match[6]
		p.count, _ = strconv.Atoi(match[5])
	}
	p.ago, _ = strconv.Atoi(match[8])

	return p, p.count <= most[p.unit] && p.ago <= most[p.agoUnit]
}

// IsDay tells whether it is always a single day.
func (p Period) IsDay() bool { return p.unit == "" }

// Length is how long it is, so that the one before it is the same rule that many units ago.
// A month to date has the length of a month: it is compared with the same days of the last.
func (p Period) Length() (count int, unit string) {
	if p.unit == "" {
		return 1, "day"
	}

	return max(1, p.count), p.unit
}

// Days are the first and the last day, for whom it is today.
func (p Period) Days(on Day) (first, last time.Time) {
	today := Add(on.Time, p.agoUnit, -p.ago)
	current := on.Week.Start(today, p.unit)
	switch p.name {
	case "yesterday":
		today = today.AddDate(0, 0, -1)
	case "tomorrow":
		today = today.AddDate(0, 0, 1)
	case "this":
		return current, Add(current, p.unit, 1).AddDate(0, 0, -1)
	case "to-date":
		return current, today
	case "last":
		if p.withCurrent {
			return Add(current, p.unit, 1-p.count), today
		}

		return Add(current, p.unit, -p.count), current.AddDate(0, 0, -1)
	case "next":
		if p.withCurrent {
			return today, Add(current, p.unit, p.count).AddDate(0, 0, -1)
		}

		return Add(current, p.unit, 1), Add(current, p.unit, 1+p.count).AddDate(0, 0, -1)
	}

	return today, today
}

// Start is the first day of the week, month, quarter or year a day is in.
func (w Week) Start(day time.Time, unit string) time.Time {
	switch unit {
	case "week":
		return day.AddDate(0, 0, -(int(day.Weekday())+13-int(w))%7)
	case "month":
		return day.AddDate(0, 0, 1-day.Day())
	case "quarter":
		return time.Date(day.Year(), (day.Month()-1)/3*3+1, 1, 0, 0, 0, 0, time.UTC)
	case "year":
		return time.Date(day.Year(), 1, 1, 0, 0, 0, 0, time.UTC)
	}

	return day
}

// Add moves a day. A month without that day gives its last one: a month before March 31st
// is the end of February.
func Add(day time.Time, unit string, count int) time.Time {
	switch unit {
	case "":
		return day
	case "day":
		return day.AddDate(0, 0, count)
	case "week":
		return day.AddDate(0, 0, 7*count)
	case "quarter":
		count *= 3
	case "year":
		count *= 12
	}
	moved := day.AddDate(0, 0, 1-day.Day()).AddDate(0, count, 0)

	return moved.AddDate(0, 0, min(day.Day(), moved.AddDate(0, 1, -1).Day())-1)
}

// Today is the day it is in a zone, as its midnight in UTC: days have no clock to change.
func Today(now time.Time, zone *time.Location) time.Time {
	year, month, day := now.In(zone).Date()

	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

// First gives the first day of a period, and any other text as it is. It is for where only
// one day fits.
func First(text string, today Day) string {
	p, ok := Parse(text)
	if !ok {
		return text
	}
	first, _ := p.Days(today)

	return first.Format(time.DateOnly)
}

// Last is First with the last day.
func Last(text string, today Day) string {
	p, ok := Parse(text)
	if !ok {
		return text
	}
	_, last := p.Days(today)

	return last.Format(time.DateOnly)
}

// Range reads a period, or two ends as in 2026-01-01..today, either of them maybe empty.
// The ends that are not periods come as they are.
func Range(text string, today Day) (from, to string, ok bool) {
	if _, ok := Parse(text); ok {
		return First(text, today), Last(text, today), true
	}
	from, to, ok = strings.Cut(text, "..")

	return First(from, today), Last(to, today), ok
}
