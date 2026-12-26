package target

import (
	"testing"
	"time"
)

func TestDaysOfASpreadsheet(t *testing.T) {
	for _, c := range []struct {
		text       string
		monthFirst bool
		want       string
	}{
		{"2026", false, "2026-01-01"},
		{" 2026-12 ", false, "2026-12-01"},
		{"12/2026", true, "2026-12-01"},
		{"2026-12-31", false, "2026-12-31"},
		{"2026-12-31 00:00:00", false, "2026-12-31"},
		{"31/12/2026", false, "2026-12-31"},
		{"12/31/2026", true, "2026-12-31"},
		{"05/06/2026", false, "2026-06-05"},
		{"05/06/2026", true, "2026-05-06"},
		{"31/12/2026", true, ""},
		{"2026-02-30", false, ""},
		{"2026-00", false, ""},
		{"dezembro", false, ""},
		{"", false, ""},
	} {
		at, ok := Day(c.text, c.monthFirst)
		if ok != (c.want != "") || ok && at.Format(time.DateOnly) != c.want {
			t.Errorf("%q: got %s %v, want %q", c.text, at, ok, c.want)
		}
	}
}

func TestNumbersOfASpreadsheet(t *testing.T) {
	for _, c := range []struct {
		text, mark string
		want       float64
		ok         bool
	}{
		{"1.234", ",", 1234, true},
		{"1.234", ".", 1.234, true},
		{"1.234,56", ",", 1234.56, true},
		{"R$ 1.234.567,8", ",", 1234567.8, true},
		{"1,234.5", ".", 1234.5, true},
		{"-12,5", ",", -12.5, true},
		{"1200", ",", 1200, true},
		{"0", ".", 0, true},
		{"1234.56", ",", 0, false}, // the point is where no thousands are
		{"1.23,4", ",", 0, false},
		{"12,34,567", ".", 0, false},
		{"1e5", ".", 0, false},
		{"100000000000000", ".", 0, false},
		{"", ".", 0, false},
		{"n/a", ",", 0, false},
	} {
		if got, ok := Number(c.text, c.mark); ok != c.ok || got != c.want && c.ok {
			t.Errorf("%q with %q: got %v %v, want %v", c.text, c.mark, got, ok, c.want)
		}
	}
}
