package timezone

import (
	"testing"
	"time"
)

func TestStart(t *testing.T) {
	for _, test := range []struct{ zone, clock, want string }{
		{"UTC", "2025-01-31 00:00:00", "2025-01-31 00:00:00"},
		{"America/Sao_Paulo", "2025-01-31 00:00:00", "2025-01-31 03:00:00"},
		{"Asia/Kolkata", "2025-01-31 12:30:00", "2025-01-31 07:00:00"},
		{"Pacific/Kiritimati", "2025-01-31 00:00:00", "2025-01-30 10:00:00"},

		// The clocks went from 23:59 to 01:00: that day begins at one.
		{"America/Sao_Paulo", "2018-11-04 00:00:00", "2018-11-04 03:00:00"},
		{"America/Sao_Paulo", "2018-11-05 00:00:00", "2018-11-05 02:00:00"},
		// At midnight they went back to 23:00, so the day before had 25 hours.
		{"America/Sao_Paulo", "2018-02-17 00:00:00", "2018-02-17 02:00:00"},
		{"America/Sao_Paulo", "2018-02-18 00:00:00", "2018-02-18 03:00:00"},
		{"Europe/Lisbon", "2025-03-30 00:00:00", "2025-03-30 00:00:00"},
		{"Europe/Lisbon", "2025-03-31 00:00:00", "2025-03-30 23:00:00"},
		{"Europe/Lisbon", "2025-10-26 00:00:00", "2025-10-25 23:00:00"},
		{"Europe/Lisbon", "2025-10-27 00:00:00", "2025-10-27 00:00:00"},
		// Midnight came twice. The day has both.
		{"America/Havana", "2025-11-02 00:00:00", "2025-11-02 04:00:00"},
		// One minute after midnight they went back to 23:01 of the day before.
		{"America/St_Johns", "2010-11-07 00:00:00", "2010-11-07 03:30:00"},
		// The island jumped over the 30th: it has no moment.
		{"Pacific/Apia", "2011-12-30 00:00:00", "2011-12-30 10:00:00"},
		{"Pacific/Apia", "2011-12-31 00:00:00", "2011-12-30 10:00:00"},
	} {
		clock, err := time.Parse(time.DateTime, test.clock)
		if err != nil {
			t.Fatal(err)
		}
		got, err := Start(test.zone, clock)
		if err != nil || got.Format(time.DateTime) != test.want {
			t.Errorf("%s %s: got %s (%v), want %s", test.zone, test.clock, got.Format(time.DateTime), err, test.want)
		}
	}
	if _, err := Start("Mars/Base", time.Now()); err == nil {
		t.Error("an unknown zone was accepted")
	}
}

// In every zone, the hours between two starts are the ones that show that day. Only the
// days near a change of clocks can be wrong.
func TestDaysHaveNoGaps(t *testing.T) {
	first := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, zone := range Identifiers() {
		location, err := time.LoadLocation(zone)
		if err != nil {
			t.Fatal(err)
		}
		for day := range 365 {
			_, earlier := first.AddDate(0, 0, day-2).In(location).Zone()
			_, later := first.AddDate(0, 0, day+2).In(location).Zone()
			if earlier == later {
				continue // nothing happens near
			}
			from, _ := Start(zone, first.AddDate(0, 0, day))
			to, _ := Start(zone, first.AddDate(0, 0, day+1))
			want := first.AddDate(0, 0, day).Format(time.DateOnly)
			begin, last := from.In(location).Format(time.DateOnly), to.Add(-time.Second).In(location).Format(time.DateOnly)
			before := from.Add(-time.Second).In(location).Format(time.DateOnly)
			if begin != want || last != want || before >= want {
				t.Fatalf("%s: %s goes from %s to %s", zone, want, from, to)
			}
		}
	}
}
