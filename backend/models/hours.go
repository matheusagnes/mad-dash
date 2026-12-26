package models

import (
	"slices"
	"time"
)

// Hours is a part of the week when an organization is open, in its time zone.
type Hours struct {
	Days []int  `json:"days"` // 0 is Sunday
	From string `json:"from"` // 08:00
	To   string `json:"to"`   // 18:00. One that is not after From is of the next day
}

// Clock reads an hour of the day like 08:00, as how long after midnight it is.
func Clock(text string) (time.Duration, bool) {
	at, err := time.Parse("15:04", text)

	return time.Duration(at.Hour())*time.Hour + time.Duration(at.Minute())*time.Minute, err == nil && len(text) == len("15:04")
}

// covers takes the time as the clock on the wall of the organization shows it.
func (h Hours) covers(at time.Time) bool {
	from, first := Clock(h.From)
	to, second := Clock(h.To)
	if !first || !second {
		return false
	}
	now, today := time.Duration(at.Hour())*time.Hour+time.Duration(at.Minute())*time.Minute, int(at.Weekday())
	if from < to {
		return slices.Contains(h.Days, today) && from <= now && now < to
	}

	return slices.Contains(h.Days, today) && now >= from || slices.Contains(h.Days, (today+6)%7) && now < to
}

// Open are the hours that the organization chose. None means always.
func (o *Organization) Open() []Hours {
	if o.OpenHours == nil {
		return []Hours{}
	}

	return o.OpenHours.V
}

// OpenAt tells whether whoever is not an owner may enter now.
func (o *Organization) OpenAt(now time.Time) (bool, error) {
	hours := o.Open()
	if len(hours) == 0 {
		return true, nil
	}
	zone, err := o.Clock()
	if err != nil {
		return false, err
	}

	return slices.ContainsFunc(hours, func(one Hours) bool { return one.covers(now.In(zone)) }), nil
}
