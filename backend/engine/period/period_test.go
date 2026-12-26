package period

import (
	_ "embed"
	"encoding/json/v2"
	"testing"
	"time"
	_ "time/tzdata"
)

//go:embed testdata/cases.json
var recorded []byte

// The studio reads the same cases, so that it shows the days that the server asks for.
func TestCasesSharedWithTheStudio(t *testing.T) {
	var cases struct {
		Days [][4]string `json:"days"`
		// The first is the day that weeks begin on, from 0 for Sunday.
		Weeks []struct {
			From  int    `json:"from"`
			Text  string `json:"text"`
			Today string `json:"today"`
			First string `json:"first"`
			Last  string `json:"last"`
		} `json:"weeks"`
		Refused     []string     `json:"refused"`
		Ranges      [][3]*string `json:"ranges"`
		RangesToday string       `json:"rangesToday"`
	}
	if err := json.Unmarshal(recorded, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases.Days {
		today := day(t, c[1])
		if first, last := First(c[0], today), Last(c[0], today); first != c[2] || last != c[3] {
			t.Errorf("%s on %s: got %s to %s, want %s to %s", c[0], c[1], first, last, c[2], c[3])
		}
	}
	for _, c := range cases.Weeks {
		today := day(t, c.Today)
		today.Week = Week((c.From + 6) % 7)
		if first, last := First(c.Text, today), Last(c.Text, today); first != c.First || last != c.Last {
			t.Errorf("%s on %s, with weeks from %d: got %s to %s, want %s to %s", c.Text, c.Today, c.From, first, last, c.First, c.Last)
		}
	}
	for _, text := range cases.Refused {
		if _, ok := Parse(text); ok {
			t.Errorf("%q is a period", text)
		}
	}
	for _, c := range cases.Ranges {
		from, to, ok := Range(*c[0], day(t, cases.RangesToday))
		if ok != (c[1] != nil) || ok && (from != *c[1] || to != *c[2]) {
			t.Errorf("%q: got %q to %q (%v)", *c[0], from, to, ok)
		}
	}
}

func TestTodayIsTheOneOfTheZone(t *testing.T) {
	for _, c := range []struct{ now, zone, want string }{
		{"2026-01-01T02:59:59Z", "America/Sao_Paulo", "2025-12-31"},
		{"2026-01-01T03:00:00Z", "America/Sao_Paulo", "2026-01-01"},
		{"2026-01-01T02:59:59Z", "UTC", "2026-01-01"},
		{"2025-12-31T10:00:00Z", "Pacific/Kiritimati", "2026-01-01"},
		// That day began at one in the morning, and the one before had 24 hours.
		{"2018-11-04T02:59:59Z", "America/Sao_Paulo", "2018-11-03"},
		{"2018-11-04T03:00:00Z", "America/Sao_Paulo", "2018-11-04"},
		// The clocks went back at midnight, so the same day went on for one more hour.
		{"2018-02-18T02:59:59Z", "America/Sao_Paulo", "2018-02-17"},
		{"2018-02-18T03:00:00Z", "America/Sao_Paulo", "2018-02-18"},
		{"2025-03-30T23:00:00Z", "Europe/Lisbon", "2025-03-31"},
	} {
		zone, err := time.LoadLocation(c.zone)
		if err != nil {
			t.Fatal(err)
		}
		now, err := time.Parse(time.RFC3339, c.now)
		if err != nil {
			t.Fatal(err)
		}
		if got := Today(now, zone); got.Format(time.DateOnly) != c.want || got.Location() != time.UTC || got.Hour() != 0 {
			t.Errorf("%s in %s is %s, want %s", c.now, c.zone, got, c.want)
		}
	}
}

// Periods of one kind follow each other: nothing is left out or counted twice.
func TestPeriodsMeet(t *testing.T) {
	for today := day(t, "2023-12-01"); today.Year() < 2025; today.Time = today.AddDate(0, 0, 1) {
		today.Week = (today.Week + 3) % 7 // each day with weeks of its own
		for _, unit := range []string{"week", "month", "quarter", "year"} {
			_, before := days(t, "last-1-"+unit, today)
			first, last := days(t, "this-"+unit, today)
			after, _ := days(t, "next-1-"+unit, today)
			from, until := days(t, unit+"-to-date", today)
			if !before.AddDate(0, 0, 1).Equal(first) || !last.AddDate(0, 0, 1).Equal(after) || today.Before(first) || today.After(last) ||
				!from.Equal(first) || !until.Equal(today.Time) {
				t.Fatalf("%s on %s: %s, %s to %s, %s", unit, today, before, first, last, after)
			}
		}
	}
}

func days(t *testing.T, text string, today Day) (time.Time, time.Time) {
	t.Helper()
	p, ok := Parse(text)
	if !ok {
		t.Fatalf("%q is no period", text)
	}

	return p.Days(today)
}

func day(t *testing.T, text string) Day {
	t.Helper()
	day, err := time.Parse(time.DateOnly, text)
	if err != nil {
		t.Fatal(err)
	}

	return Day{Time: day}
}
