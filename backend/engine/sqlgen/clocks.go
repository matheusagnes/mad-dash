package sqlgen

import (
	"strconv"
	"strings"
	"time"
)

// clockYears is how far back and ahead the changes of the clocks are written, because a
// moment may also be when something is due. The ones outside of it have the offset of its ends.
const clockYears = 10

// changesOfClocks moves a moment in UTC to the clocks of a zone, for a database that knows no
// zones: Firebird before version 4.
func changesOfClocks(moment fragment, zone string, now time.Time) (fragment, error) {
	place, err := time.LoadLocation(zone)
	if err != nil {
		return fragment{}, err
	}
	minutes := func(at time.Time) string {
		_, offset := at.In(place).Zone()

		return strconv.Itoa(offset / 60)
	}
	var changes strings.Builder
	at, last := now.UTC().AddDate(-clockYears, 0, 0), now.UTC().AddDate(clockYears, 0, 0)
	for {
		_, next := at.In(place).ZoneBounds()
		if next.IsZero() || next.After(last) {
			break
		}
		changes.WriteString(" when {0} < timestamp '" + next.UTC().Format(time.DateTime) + "' then " + minutes(at))
		at = next
	}
	offset := minutes(at)
	if changes.Len() > 0 {
		offset = "case" + changes.String() + " else " + offset + " end"
	}

	return format("dateadd(minute, "+offset+", cast({0} as timestamp))", moment), nil
}
