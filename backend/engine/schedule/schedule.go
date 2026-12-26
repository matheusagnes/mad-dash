// Package schedule says when something that repeats is due: every few minutes, every hour, day, week or month, or as a cron expression says.
package schedule

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"app/engine/ordered"
	"app/engine/timezone"
)

type Kind string

const (
	Minutes Kind = "minutes"
	Hourly  Kind = "hourly"
	Daily   Kind = "daily"
	Weekly  Kind = "weekly"
	Monthly Kind = "monthly"
	Cron    Kind = "cron"
)

// Kinds are all of them, from the most frequent.
var Kinds = []Kind{Minutes, Hourly, Daily, Weekly, Monthly, Cron}

// Steps are the minutes that may go by between two times, so that they are the same in every hour.
var Steps = []int{1, 2, 5, 10, 15, 20, 30}

// Schedule is an hour on the clocks of a time zone. The clocks may skip it or show it
// twice: it then happens once, when they first show that hour or a later one.
type Schedule struct {
	Kind Kind `json:"kind"`
	// Hour is of the ones that happen once in a day. An hourly one happens when the clocks show a
	// new hour.
	Hour int `json:"hour"`
	// Weekday is of a weekly one.
	Weekday *time.Weekday `json:"weekday"`
	// Monthday is of a monthly one. A shorter month uses its last day.
	Monthday *int   `json:"monthday"`
	Timezone string `json:"timezone"`
	// Every is of the one that counts minutes, one of Steps.
	Every int `json:"every,omitzero"`
	// Cron is the expression of the kind with its name.
	Cron string `json:"cron,omitzero"`
}

// Invalid names what is wrong. Who asked has an error code of their own for it.
type Invalid struct{ Field, Message string }

func (e *Invalid) Error() string { return "schedule: " + e.Message }

// In is the address of what is wrong in a document that has the schedule at name.
func (e *Invalid) In(name string) string {
	if e.Field == "" {
		return name
	}

	return name + "." + e.Field
}

// Parse reads the decoded JSON of a schedule of one of the kinds. UTC is the zone of one that
// does not say it. Without kinds it is for what reads whole tables again, which is too much for
// every hour.
func Parse(value any, kinds ...Kind) (Schedule, error) {
	if kinds == nil {
		kinds = []Kind{Daily, Weekly, Monthly}
	}
	object, ok := value.(*ordered.Map)
	if !ok {
		return Schedule{}, &Invalid{"", "A schedule is required."}
	}
	number := func(name string) *int {
		value, _ := object.Get(name)
		if n, ok := value.(int64); ok && n == int64(int8(n)) {
			return new(int(n))
		}

		return nil
	}

	kind, _ := object.Get("kind")
	written, _ := kind.(string)
	if !slices.Contains(kinds, Kind(written)) {
		return Schedule{}, unknown(kinds)
	}
	s := Schedule{Kind: Kind(written), Hour: -1, Monthday: number("monthday"), Timezone: "UTC"}
	if hour := number("hour"); hour != nil {
		s.Hour = *hour
	}
	if every := number("every"); every != nil {
		s.Every = *every
	}
	if expression, _ := object.Get("cron"); expression != nil {
		s.Cron, _ = expression.(string)
	}
	if day := number("weekday"); day != nil {
		s.Weekday = new(time.Weekday(*day))
	}
	if zone, _ := object.Get("timezone"); zone != nil {
		s.Timezone, _ = zone.(string)
	}

	return s, s.Check()
}

func unknown(kinds []Kind) error {
	names := make([]string, len(kinds))
	for i, kind := range kinds {
		names[i] = string(kind)
	}

	return &Invalid{"kind", "The schedule kind must be one of: " + strings.Join(names, ", ") + "."}
}

// Check refuses a schedule that cannot be followed, and drops the day that its kind does
// not use.
func (s *Schedule) Check() error {
	if s.Kind != Weekly {
		s.Weekday = nil
	}
	if s.Kind != Monthly {
		s.Monthday = nil
	}

	if s.Kind != Minutes {
		s.Every = 0
	}
	if s.Kind != Cron {
		s.Cron = ""
	}
	if s.Kind == Minutes || s.Kind == Hourly || s.Kind == Cron {
		s.Hour = 0
	}

	switch {
	case !slices.Contains(Kinds, s.Kind):
		return unknown(Kinds)
	case s.Kind == Minutes && !slices.Contains(Steps, s.Every):
		return &Invalid{"every", "It may be looked at every 1, 2, 5, 10, 15, 20 or 30 minutes."}
	case s.Hour < 0 || s.Hour > 23:
		return &Invalid{"hour", "The schedule hour must be between 0 and 23."}
	case s.Kind == Weekly && (s.Weekday == nil || *s.Weekday < time.Sunday || *s.Weekday > time.Saturday):
		return &Invalid{"weekday", "A weekly schedule needs a weekday, from 0 for Sunday to 6 for Saturday."}
	case s.Kind == Monthly && (s.Monthday == nil || *s.Monthday < 1 || *s.Monthday > 31):
		return &Invalid{"monthday", "A monthly schedule needs a day of the month, from 1 to 31."}
	}
	// Browsers still send old names, such as Asia/Calcutta, that nobody can choose here.
	// The empty name and Local are for Go the zone of the server.
	if _, err := time.LoadLocation(s.Timezone); err != nil || s.Timezone == "" || s.Timezone == "Local" {
		return &Invalid{"timezone", fmt.Sprintf("%q is not a time zone.", s.Timezone)}
	}
	if s.Kind == Cron {
		_, err := parseCron(s.Cron)

		return err
	}

	return nil
}

// Due tells whether it was to happen after since, which is the last time it did, or when
// the schedule was made. However many times were missed, it is due once.
func (s Schedule) Due(since, now time.Time) (bool, error) {
	last, err := s.Last(now)

	return err == nil && last.After(since), err
}

// Last is the most recent time it was to happen.
func (s Schedule) Last(now time.Time) (time.Time, error) {
	return s.find(now, -1, func(at time.Time) bool { return !at.After(now) })
}

// Next is the first time it is to happen after now.
func (s Schedule) Next(now time.Time) (time.Time, error) {
	return s.find(now, 1, func(at time.Time) bool { return at.After(now) })
}

// find goes through the days from today on, in the zone of the schedule.
func (s Schedule) find(now time.Time, step int, wanted func(time.Time) bool) (time.Time, error) {
	if err := s.Check(); err != nil {
		return time.Time{}, err
	}
	location, err := time.LoadLocation(s.Timezone)
	if err != nil {
		return time.Time{}, err
	}
	if s.Kind == Hourly || s.Kind == Minutes {
		every := 60
		if s.Kind == Minutes {
			every = s.Every
		}
		_, minute, second := now.In(location).Clock()
		at := now.Add(-time.Duration(minute%every)*time.Minute - time.Duration(second)*time.Second).Truncate(time.Second)
		if !wanted(at) {
			at = at.Add(time.Duration(every) * time.Minute)
		}

		return at, nil
	}
	if s.Kind == Cron {
		c, err := parseCron(s.Cron)
		if err != nil {
			return time.Time{}, err
		}

		return c.find(s.Timezone, now.In(location), step, wanted)
	}

	year, month, day := now.In(location).Date()
	for clock := time.Date(year, month, day, s.Hour, 0, 0, 0, time.UTC); ; clock = clock.AddDate(0, 0, step) {
		if !s.on(clock) {
			continue
		}
		at, err := timezone.Start(s.Timezone, clock)
		if err != nil || wanted(at) {
			return at, err
		}
	}
}

func (s Schedule) on(day time.Time) bool {
	switch s.Kind {
	case Weekly:
		return day.Weekday() == *s.Weekday
	case Monthly:
		last := time.Date(day.Year(), day.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()

		return day.Day() == min(*s.Monthday, last)
	}

	return true
}
