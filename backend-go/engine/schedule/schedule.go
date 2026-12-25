// Package schedule says when something that repeats every day, week or month is due.
package schedule

import (
	"fmt"
	"time"

	"app/engine/timezone"
)

type Kind string

const (
	Daily   Kind = "daily"
	Weekly  Kind = "weekly"
	Monthly Kind = "monthly"
)

// Schedule is an hour on the clocks of a time zone. The clocks may skip it or show it
// twice: it then happens once, when they first show that hour or a later one.
type Schedule struct {
	Kind Kind `json:"kind"`
	Hour int  `json:"hour"`
	// Weekday is of a weekly one.
	Weekday *time.Weekday `json:"weekday"`
	// Monthday is of a monthly one. A shorter month uses its last day.
	Monthday *int   `json:"monthday"`
	Timezone string `json:"timezone"`
}

// Invalid names what is wrong. Who asked has an error code of their own for it.
type Invalid struct{ Field, Message string }

func (e *Invalid) Error() string { return "schedule: " + e.Message }

// Check refuses a schedule that cannot be followed, and drops the day that its kind does
// not use.
func (s *Schedule) Check() error {
	if s.Kind != Weekly {
		s.Weekday = nil
	}
	if s.Kind != Monthly {
		s.Monthday = nil
	}

	switch {
	case s.Kind != Daily && s.Kind != Weekly && s.Kind != Monthly:
		return &Invalid{"kind", "The schedule kind must be one of: daily, weekly, monthly."}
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
