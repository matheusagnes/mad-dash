package lake

import (
	"fmt"
	"time"

	"app/engine/ordered"
	"app/engine/schedule"
)

// Interval is the kind of a Rhythm that counts minutes.
const Interval schedule.Kind = "interval"

// Shortest is how often a table can be copied. A copy is not a way to see things as they happen.
const Shortest = 15

// Rhythm is when a table is copied again: every so many minutes, or as a schedule.
type Rhythm struct {
	schedule.Schedule
	Minutes int `json:"minutes"`
}

// ParseRhythm reads the decoded JSON of a rhythm.
func ParseRhythm(value any) (Rhythm, error) {
	object, _ := value.(*ordered.Map)
	if object != nil {
		if kind, _ := object.Get("kind"); kind == string(Interval) {
			minutes, _ := object.Get("minutes")
			count, _ := minutes.(int64)
			if count < Shortest || count > 7*24*60 {
				return Rhythm{}, &schedule.Invalid{Field: "minutes", Message: fmt.Sprintf("The minutes must be between %d and %d.", Shortest, 7*24*60)}
			}

			return Rhythm{Schedule: schedule.Schedule{Kind: Interval, Timezone: "UTC"}, Minutes: int(count)}, nil
		}
	}
	at, err := schedule.Parse(value)

	return Rhythm{Schedule: at}, err
}

func (r Rhythm) Next(now time.Time) (time.Time, error) {
	if r.Kind == Interval {
		return now.Add(time.Duration(max(r.Minutes, Shortest)) * time.Minute), nil
	}

	return r.Schedule.Next(now)
}

// Window is the hours of the day when a database may be read.
type Window struct {
	From     int    `json:"from"`
	To       int    `json:"to"` // not included, and before From for one that goes over midnight
	Timezone string `json:"timezone"`
}

func (w Window) Check() error {
	if w.From == w.To || min(w.From, w.To) < 0 || max(w.From, w.To) > 23 {
		return &schedule.Invalid{Field: "from", Message: "The window needs two different hours, from 0 to 23."}
	}

	return (&schedule.Schedule{Kind: schedule.Daily, Hour: w.From, Timezone: w.Timezone}).Check()
}

// Opens is now when the window is open, and otherwise when it will be.
func (w Window) Opens(now time.Time) (time.Time, error) {
	zone, err := time.LoadLocation(w.Timezone)
	if err != nil {
		return now, err
	}
	hour := now.In(zone).Hour()
	open := hour >= w.From && hour < w.To
	if w.From > w.To {
		open = hour >= w.From || hour < w.To
	}
	if open {
		return now, nil
	}

	return schedule.Schedule{Kind: schedule.Daily, Hour: w.From, Timezone: w.Timezone}.Next(now)
}
