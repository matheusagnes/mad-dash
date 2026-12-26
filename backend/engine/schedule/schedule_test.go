package schedule

import (
	"encoding/json/v2"
	"errors"
	"testing"
	"time"

	"app/engine/ordered"
)

func at(text string) time.Time {
	moment, err := time.Parse(time.RFC3339, text)
	if err != nil {
		panic(err)
	}

	return moment
}

func daily(hour int, zone string) Schedule { return Schedule{Kind: Daily, Hour: hour, Timezone: zone} }

func weekly(hour int, day time.Weekday, zone string) Schedule {
	return Schedule{Kind: Weekly, Hour: hour, Weekday: &day, Timezone: zone}
}

func monthly(hour, day int, zone string) Schedule {
	return Schedule{Kind: Monthly, Hour: hour, Monthday: &day, Timezone: zone}
}

func expression(text, zone string) Schedule { return Schedule{Kind: Cron, Cron: text, Timezone: zone} }

func TestLastAndNext(t *testing.T) {
	for name, c := range map[string]struct {
		schedule        Schedule
		now, last, next string
	}{
		"the hour has passed": {daily(9, "UTC"), "2026-03-10T15:00:00Z", "2026-03-10T09:00:00Z", "2026-03-11T09:00:00Z"},
		"before the hour":     {daily(9, "UTC"), "2026-03-10T08:59:59Z", "2026-03-09T09:00:00Z", "2026-03-10T09:00:00Z"},
		"at the hour":         {daily(9, "UTC"), "2026-03-10T09:00:00Z", "2026-03-10T09:00:00Z", "2026-03-11T09:00:00Z"},
		"the clocks of São Paulo": {
			daily(9, "America/Sao_Paulo"), "2026-03-10T11:00:00Z", "2026-03-09T12:00:00Z", "2026-03-10T12:00:00Z",
		},
		"it is already tomorrow in Tokyo": {
			daily(0, "Asia/Tokyo"), "2026-03-10T15:00:00Z", "2026-03-10T15:00:00Z", "2026-03-11T15:00:00Z",
		},
		"the hour stays when the offset changes": {
			daily(8, "Europe/Berlin"), "2026-03-28T12:00:00Z", "2026-03-28T07:00:00Z", "2026-03-29T06:00:00Z",
		},
		// The clocks go from 2:00 to 3:00. PHP counted from the 3:00 it found that day, and
		// was an hour late on the days next to it.
		"an hour that was skipped": {
			daily(2, "America/New_York"), "2026-03-08T12:00:00Z", "2026-03-08T07:00:00Z", "2026-03-09T06:00:00Z",
		},
		"before a skipped hour": {
			daily(2, "America/New_York"), "2026-03-08T06:59:00Z", "2026-03-07T07:00:00Z", "2026-03-08T07:00:00Z",
		},
		"a midnight that was skipped": {
			daily(0, "America/Sao_Paulo"), "2018-11-04T12:00:00Z", "2018-11-04T03:00:00Z", "2018-11-05T02:00:00Z",
		},
		// The clocks show 1:00 at 5:00Z and again at 6:00Z.
		"the first of the hours that repeat": {
			daily(1, "America/New_York"), "2026-11-01T05:30:00Z", "2026-11-01T05:00:00Z", "2026-11-02T06:00:00Z",
		},
		"the second of the hours that repeat": {
			daily(1, "America/New_York"), "2026-11-01T06:30:00Z", "2026-11-01T05:00:00Z", "2026-11-02T06:00:00Z",
		},
		"a day that was skipped": {
			daily(9, "Pacific/Apia"), "2011-12-30T09:00:00Z", "2011-12-29T19:00:00Z", "2011-12-30T10:00:00Z",
		},
		"yesterday": {
			weekly(7, time.Monday, "UTC"), "2026-03-10T15:00:00Z", "2026-03-09T07:00:00Z", "2026-03-16T07:00:00Z",
		},
		"later this week": {
			weekly(7, time.Wednesday, "UTC"), "2026-03-10T15:00:00Z", "2026-03-04T07:00:00Z", "2026-03-11T07:00:00Z",
		},
		"today, but later": {
			weekly(23, time.Tuesday, "UTC"), "2026-03-10T15:00:00Z", "2026-03-03T23:00:00Z", "2026-03-10T23:00:00Z",
		},
		// It is still Sunday there.
		"the day of the week of the zone": {
			weekly(20, time.Sunday, "America/Los_Angeles"), "2026-03-16T04:00:00Z", "2026-03-16T03:00:00Z", "2026-03-23T03:00:00Z",
		},
		"this month":       {monthly(6, 5, "UTC"), "2026-03-10T15:00:00Z", "2026-03-05T06:00:00Z", "2026-04-05T06:00:00Z"},
		"the month before": {monthly(6, 15, "UTC"), "2026-03-10T15:00:00Z", "2026-02-15T06:00:00Z", "2026-03-15T06:00:00Z"},
		// PHP made it the 28 of every month.
		"the last day of a short month": {
			monthly(6, 31, "UTC"), "2026-02-28T06:00:00Z", "2026-02-28T06:00:00Z", "2026-03-31T06:00:00Z",
		},
		"after a short month":  {monthly(6, 30, "UTC"), "2026-03-01T05:00:00Z", "2026-02-28T06:00:00Z", "2026-03-30T06:00:00Z"},
		"in a leap year":       {monthly(6, 29, "UTC"), "2028-03-01T00:00:00Z", "2028-02-29T06:00:00Z", "2028-03-29T06:00:00Z"},
		"across the new year":  {monthly(6, 31, "UTC"), "2026-01-01T00:00:00Z", "2025-12-31T06:00:00Z", "2026-01-31T06:00:00Z"},
		"every hour":           {Schedule{Kind: Hourly, Timezone: "UTC"}, "2026-03-10T15:20:30Z", "2026-03-10T15:00:00Z", "2026-03-10T16:00:00Z"},
		"on the hour":          {Schedule{Kind: Hourly, Timezone: "UTC"}, "2026-03-10T15:00:00Z", "2026-03-10T15:00:00Z", "2026-03-10T16:00:00Z"},
		"half an hour away":    {Schedule{Kind: Hourly, Timezone: "Asia/Kolkata"}, "2026-03-10T15:20:00Z", "2026-03-10T14:30:00Z", "2026-03-10T15:30:00Z"},
		"while clocks go back": {Schedule{Kind: Hourly, Timezone: "America/New_York"}, "2026-11-01T06:10:00Z", "2026-11-01T06:00:00Z", "2026-11-01T07:00:00Z"},
		"every five minutes":   {Schedule{Kind: Minutes, Every: 5, Timezone: "UTC"}, "2026-03-10T15:23:30Z", "2026-03-10T15:20:00Z", "2026-03-10T15:25:00Z"},
		"every minute":         {Schedule{Kind: Minutes, Every: 1, Timezone: "Asia/Kolkata"}, "2026-03-10T15:23:30Z", "2026-03-10T15:23:00Z", "2026-03-10T15:24:00Z"},
		"on workdays":          {expression("30 8 * * 1-5", "UTC"), "2026-03-07T12:00:00Z", "2026-03-06T08:30:00Z", "2026-03-09T08:30:00Z"},
		"twice a day":          {expression("0 9,18 * * *", "America/Sao_Paulo"), "2026-03-10T15:00:00Z", "2026-03-10T12:00:00Z", "2026-03-10T21:00:00Z"},
		"every ten minutes":    {expression("*/10 * * * *", "UTC"), "2026-03-10T23:55:00Z", "2026-03-10T23:50:00Z", "2026-03-11T00:00:00Z"},
		"at this minute":       {expression("0 9 * * *", "UTC"), "2026-03-10T09:00:00Z", "2026-03-10T09:00:00Z", "2026-03-11T09:00:00Z"},
		"a day of either":      {expression("0 0 13 * 5", "UTC"), "2026-03-10T00:00:00Z", "2026-03-06T00:00:00Z", "2026-03-13T00:00:00Z"},
		"Sunday is 7 too":      {expression("0 0 * * 7", "UTC"), "2026-03-10T00:00:00Z", "2026-03-08T00:00:00Z", "2026-03-15T00:00:00Z"},
		"in leap years":        {expression("0 0 29 2 *", "UTC"), "2096-03-01T00:00:00Z", "2096-02-29T00:00:00Z", "2104-02-29T00:00:00Z"},
		"an hour with no cron": {expression("30 2 * * *", "America/New_York"), "2026-03-08T12:00:00Z", "2026-03-08T07:00:00Z", "2026-03-09T06:30:00Z"},
		"a name nobody offers": {daily(9, "Asia/Calcutta"), "2026-03-10T15:00:00Z", "2026-03-10T03:30:00Z", "2026-03-11T03:30:00Z"},
	} {
		last, err := c.schedule.Last(at(c.now))
		next, other := c.schedule.Next(at(c.now))
		if err != nil || other != nil || !last.Equal(at(c.last)) || !next.Equal(at(c.next)) {
			t.Errorf("%s: got %v and %v %v", name, last, next, errors.Join(err, other))
		}
	}
}

// Every hour of a year, in the zones where the clocks do the strangest things,
// each occurrence is due once.
func TestEveryOccurrenceIsDueOnce(t *testing.T) {
	for _, s := range []Schedule{
		daily(2, "America/New_York"), daily(1, "America/New_York"), daily(2, "Australia/Lord_Howe"),
		daily(0, "Africa/Cairo"), daily(23, "Asia/Kolkata"),
		expression("30 1 * * *", "America/New_York"), expression("15 2 * * 0-6", "Australia/Lord_Howe"),
	} {
		happened, since := 0, at("2026-01-01T12:00:00Z")
		for now := since; now.Before(at("2027-01-01T12:00:00Z")); now = now.Add(time.Hour) {
			due, err := s.Due(since, now)
			if err != nil {
				t.Fatal(err)
			}
			if due {
				since = now
				happened++
			}
		}
		if happened != 365 {
			t.Errorf("at %d in %s it was due %d times", s.Hour, s.Timezone, happened)
		}
	}
}

func TestDue(t *testing.T) {
	s := daily(9, "UTC")
	for _, c := range []struct {
		since, now string
		want       bool
	}{
		{"2026-03-09T09:00:10Z", "2026-03-10T09:05:00Z", true},
		{"2026-03-10T09:00:10Z", "2026-03-10T09:15:00Z", false},
		{"2026-03-10T09:00:10Z", "2026-03-11T08:59:00Z", false},
		{"2026-03-01T09:00:00Z", "2026-03-10T17:42:00Z", true},  // stopped for days
		{"2026-03-10T17:42:00Z", "2026-03-10T17:43:00Z", false}, // and it is not sent for each
		{"2026-03-10T15:00:00Z", "2026-03-10T15:15:00Z", false}, // made after the hour
	} {
		if due, err := s.Due(at(c.since), at(c.now)); due != c.want || err != nil {
			t.Errorf("since %s, at %s: got %v %v", c.since, c.now, due, err)
		}
	}
}

func TestCheck(t *testing.T) {
	sunday, eighth, none := time.Sunday, time.Weekday(8), 0
	for field, wrong := range map[string][]Schedule{
		"kind":  {{Timezone: "UTC"}, {Kind: "yearly", Timezone: "UTC"}},
		"every": {{Kind: Minutes, Timezone: "UTC"}, {Kind: Minutes, Every: 7, Timezone: "UTC"}, {Kind: Minutes, Every: 60, Timezone: "UTC"}},
		"cron": {
			expression("", "UTC"), expression("* * * *", "UTC"), expression("60 * * * *", "UTC"), expression("* 24 * * *", "UTC"),
			expression("* * 0 * *", "UTC"), expression("* * 31 2,4 *", "UTC"), expression("5-1 * * * *", "UTC"), expression("*/0 * * * *", "UTC"),
			expression("*/99999999999999999999 * * * *", "UTC"), expression("a * * * *", "UTC"), expression(", * * * *", "UTC"), expression("-1 * * * *", "UTC"),
		},
		"hour":     {daily(24, "UTC"), daily(-1, "UTC")},
		"weekday":  {{Kind: Weekly, Timezone: "UTC"}, {Kind: Weekly, Weekday: &eighth, Timezone: "UTC"}},
		"monthday": {{Kind: Monthly, Timezone: "UTC"}, {Kind: Monthly, Monthday: &none, Timezone: "UTC"}, monthly(1, 32, "UTC")},
		// PHP went on in UTC, at an hour that nobody asked for.
		"timezone": {daily(9, ""), daily(9, "Local"), daily(9, "Mars/Olympus_Mons"), daily(9, "../etc/passwd")},
	} {
		for _, s := range wrong {
			var invalid *Invalid
			if err := s.Check(); !errors.As(err, &invalid) || invalid.Field != field {
				t.Errorf("%+v: got %v", s, err)
			}
			if due, err := s.Due(time.Time{}, at("2026-03-10T15:00:00Z")); due || err == nil {
				t.Errorf("%+v is due", s)
			}
		}
	}

	s := monthly(9, 31, "UTC")
	s.Weekday = &sunday
	if err := s.Check(); err != nil || s.Weekday != nil || *s.Monthday != 31 {
		t.Errorf("got %+v %v", s, err)
	}
}

func TestParse(t *testing.T) {
	for text, want := range map[string]string{
		`{"kind":"daily","hour":4}`: `{"kind":"daily","hour":4,"weekday":null,"monthday":null,"timezone":"UTC"}`,
		`{"kind":"daily","hour":4,"weekday":9,"monthday":0,"timezone":null}`:      `{"kind":"daily","hour":4,"weekday":null,"monthday":null,"timezone":"UTC"}`,
		`{"kind":"weekly","hour":0,"weekday":0,"timezone":"America/Sao_Paulo"}`:   `{"kind":"weekly","hour":0,"weekday":0,"monthday":null,"timezone":"America/Sao_Paulo"}`,
		`{"kind":"monthly","hour":23,"monthday":31,"weekday":1,"timezone":"UTC"}`: `{"kind":"monthly","hour":23,"weekday":null,"monthday":31,"timezone":"UTC"}`,
		`null`:                        "schedule",
		`[]`:                          "schedule",
		`{}`:                          "schedule",
		`{"kind":7,"hour":1}`:         "schedule.kind",
		`{"kind":"daily"}`:            "schedule.hour",
		`{"kind":"daily","hour":"4"}`: "schedule.hour",
		`{"kind":"daily","hour":4.5}`: "schedule.hour",
		`{"kind":"daily","hour":256}`: "schedule.hour",
		`{"kind":"weekly","hour":4}`:  "schedule.weekday",
		`{"kind":"monthly","hour":4}`: "schedule.monthday",
		`{"kind":"daily","hour":4,"timezone":""}`: "schedule.timezone",
		`{"kind":"daily","hour":4,"timezone":3}`:  "schedule.timezone",
	} {
		value, err := ordered.Decode([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		read, err := Parse(value)
		written, _ := json.Marshal(read)
		got := string(written)
		if invalid, ok := errors.AsType[*Invalid](err); ok {
			got = invalid.In("schedule")
		}
		if got != want {
			t.Errorf("%s gave %s, %v", text, got, err)
		}
	}
}
