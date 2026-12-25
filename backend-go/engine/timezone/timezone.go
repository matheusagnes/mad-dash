// Package timezone knows the time zones an organization can choose.
package timezone

import (
	_ "embed"
	"fmt"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // A server without a zone database must not count days in UTC.
)

// The names PHP lists, those most used in our markets first.
//
//go:embed identifiers.txt
var list string

var identifiers = strings.Fields(list)

// Names from the Unicode CLDR, as IANA=Windows. Zones Windows split in 2026 keep the
// name they had before: a server without that update refuses the new one.
//
//go:embed windows.txt
var windowsList string

var windows = func() map[string]string {
	names := map[string]string{}
	for line := range strings.Lines(windowsList) {
		zone, name, _ := strings.Cut(strings.TrimSpace(line), "=")
		names[zone] = name
	}

	return names
}()

func Identifiers() []string { return slices.Clone(identifiers) }

func Valid(name string) bool { return slices.Contains(identifiers, name) }

// Windows is the name SQL Server knows the zone by. One zone has none.
func Windows(name string) (string, bool) {
	name, ok := windows[name]

	return name, ok
}

// Offset is the distance from UTC in the zone at a moment, as +HH:MM.
func Offset(name string, at time.Time) (string, error) {
	location, err := time.LoadLocation(name)
	if err != nil {
		return "", fmt.Errorf("timezone: %w", err)
	}

	return at.In(location).Format("-07:00"), nil
}
