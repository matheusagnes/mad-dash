package timezone

import (
	"testing"
	"time"
)

func TestEveryZoneCanBeUsed(t *testing.T) {
	for _, name := range Identifiers() {
		if _, err := Offset(name, time.Now()); err != nil {
			t.Error(err)
		}
		if _, ok := Windows(name); !ok && name != "Antarctica/Troll" {
			t.Errorf("%s has no Windows name", name)
		}
	}
	for name := range windows {
		if !Valid(name) {
			t.Errorf("%s is not a zone one can choose", name)
		}
	}
}

func TestOffsetFollowsTheDate(t *testing.T) {
	for _, test := range []struct{ zone, day, want string }{
		{"America/Sao_Paulo", "2025-01-01", "-03:00"},
		{"America/Sao_Paulo", "2018-01-01", "-02:00"},
		{"Asia/Kolkata", "2025-01-01", "+05:30"},
		{"UTC", "2025-01-01", "+00:00"},
	} {
		day, _ := time.Parse(time.DateOnly, test.day)
		if got, err := Offset(test.zone, day); got != test.want || err != nil {
			t.Errorf("%s on %s: got %s, want %s (%v)", test.zone, test.day, got, test.want, err)
		}
	}
}

func TestOnlyListedNamesAreValid(t *testing.T) {
	for _, name := range []string{"", "Local", "utc", "America/Sao_Paulo'", "+03:00"} {
		if Valid(name) {
			t.Errorf("%q is accepted", name)
		}
	}
}
