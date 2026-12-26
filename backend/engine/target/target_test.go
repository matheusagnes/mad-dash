package target

import (
	"math"
	"testing"
	"time"
)

func on(day string) time.Time {
	at, err := time.Parse(time.DateOnly, day)
	if err != nil {
		panic(err)
	}

	return at
}

func TestThePaceOfAMonth(t *testing.T) {
	month := Of("month", on("2026-06-15"))
	got := Look(Reach, 60, 100, month, on("2026-06-15"), true)
	if *got.Expected != 50 || *got.Projection != 120 || got.State != OnPace {
		t.Errorf("%+v: expected %v, projection %v", got, *got.Expected, *got.Projection)
	}
}

func TestStates(t *testing.T) {
	for _, c := range []struct {
		kind   Kind
		value  float64
		today  string
		adds   bool
		want   State
		paced  bool // whether something is expected by now
		reason string
	}{
		{Reach, 100, "2026-06-02", true, Reached, true, "before the end"},
		{Reach, 50, "2026-06-15", true, OnPace, true, "exactly at the pace"},
		{Reach, 47, "2026-06-15", true, OnPace, true, "the 14 days before are done"},
		{Reach, 46, "2026-06-15", true, Behind, true, ""},
		{Reach, 0, "2026-06-01", true, OnPace, true, "the first day has just begun"},
		{Reach, 50, "2026-06-16", true, OnPace, true, "nothing yet today"},
		{Reach, 99, "2026-06-30", true, OnPace, true, "the last day is not over"},
		{Reach, 99, "2026-07-01", true, Missed, false, ""},
		{Reach, 100, "2026-07-01", true, Reached, false, ""},
		{Reach, 0, "2026-05-31", true, NotStarted, false, ""},
		{Reach, 90, "2026-06-01", false, Behind, false, "an average has no pace"},
		{Limit, 40, "2026-06-15", true, Within, true, ""},
		{Limit, 50, "2026-06-15", true, Within, true, "it ends exactly at the limit"},
		{Limit, 51, "2026-06-15", true, AtRisk, true, ""},
		{Limit, 40, "2026-06-02", true, Within, true, "two days say little"},
		{Limit, 40, "2026-06-03", true, AtRisk, true, ""},
		{Limit, 100, "2026-06-30", true, Within, true, "a limit may be used up"},
		{Limit, 101, "2026-06-15", true, Exceeded, true, ""},
		{Limit, 99, "2026-07-05", true, Within, false, ""},
		{Limit, 99, "2026-06-02", false, Within, false, ""},
		{Minimum, 100, "2026-06-02", true, Above, false, ""},
		{Minimum, 99, "2026-06-02", true, Below, false, ""},
	} {
		got := Look(c.kind, c.value, 100, Of("month", on("2026-06-10")), on(c.today), c.adds)
		if got.State != c.want || (got.Expected != nil) != c.paced {
			t.Errorf("%s of %v on %s: got %+v, want %s %s", c.kind, c.value, c.today, got, c.want, c.reason)
		}
	}
}

func TestAProjectionWaitsForSomeDays(t *testing.T) {
	for unit, days := range map[string]map[string]bool{
		"day":   {"2026-01-01": false},
		"month": {"2026-01-02": false, "2026-01-03": true, "2026-02-01": false},
		"year":  {"2026-02-05": false, "2026-02-06": true},
	} {
		for day, want := range days {
			got := Look(Limit, 1, 1000, Of(unit, on("2026-01-01")), on(day), true)
			if (got.Projection != nil) != want {
				t.Errorf("the %s on %s: got %+v", unit, day, got)
			}
		}
	}
}

func TestTheTargetOfAPeriod(t *testing.T) {
	values := Values{}
	for month := range 12 {
		values.Set("month", on("2026-01-20").AddDate(0, month, 0), 10)
		values.Set("month", on("2025-01-20").AddDate(0, month, 0), 10)
	}
	values.Set("year", on("2025-07-07"), 200)
	values.Set("month", on("2027-01-01"), 10)
	for day := range 7 {
		values.Set("day", on("2028-02-28").AddDate(0, 0, day), 1.5)
	}
	for _, c := range []struct {
		unit, start string
		adds        bool
		want        float64
		ok          bool
	}{
		{"month", "2026-03-01", false, 10, true},
		{"month", "2028-01-01", true, 0, false},
		{"quarter", "2026-04-01", true, 30, true},
		{"quarter", "2026-04-01", false, 0, false}, // three averages are not the one of a quarter
		{"year", "2026-01-01", true, 120, true},
		{"year", "2025-01-01", true, 200, true}, // the one that somebody wrote
		{"year", "2027-01-01", true, 0, false},  // only January is there
		{"quarter", "2025-01-01", true, 30, true},
		{"week", "2028-02-28", true, 10.5, true},
		{"week", "2028-03-06", true, 0, false},
		{"day", "2026-03-01", true, 0, false},
		{"hour", "2026-03-01", true, 0, false},
	} {
		got, ok := values.For(c.unit, on(c.start), c.adds)
		if ok != c.ok || math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%s of %s: got %v %v, want %v", c.unit, c.start, got, ok, c.want)
		}
	}
}
