package models

import (
	"testing"
	"time"

	"go.laravel.com/db"
)

func TestTheHoursOfAnOrganization(t *testing.T) {
	zone := "America/Sao_Paulo"
	hours := db.NewJSON([]Hours{{Days: []int{1, 2, 3, 4, 5}, From: "08:00", To: "18:00"}, {Days: []int{5}, From: "22:00", To: "02:30"}})
	organization := &Organization{Timezone: &zone, OpenHours: &hours}
	for at, open := range map[string]bool{
		"2026-12-28T10:59:59Z": false, // Monday 07:59 there
		"2026-12-28T11:00:00Z": true,
		"2026-12-28T20:59:59Z": true,
		"2026-12-28T21:00:00Z": false,
		"2026-12-27T14:00:00Z": false, // Sunday
		"2026-12-26T01:00:00Z": true,  // still Friday 22:00
		"2026-12-26T05:29:00Z": true,  // Saturday, and the night of Friday
		"2026-12-26T05:30:00Z": false,
		"2026-12-25T04:00:00Z": false, // Friday, and the night of Thursday
	} {
		moment, err := time.Parse(time.RFC3339, at)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := organization.OpenAt(moment); err != nil || got != open {
			t.Errorf("%s: %v, %v", at, got, err)
		}
	}
	if open, err := (&Organization{}).OpenAt(time.Now()); !open || err != nil {
		t.Error("closed without hours")
	}
	for _, text := range []string{"", "8:00", "24:00", "08:60", "08:00:00", "noon"} {
		if _, ok := Clock(text); ok {
			t.Errorf("%q is an hour", text)
		}
	}
}
