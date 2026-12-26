package sqlgen

import (
	"strconv"
	"strings"
	"time"
)

// clockYears is how far back and ahead the changes of the clocks are written, because a
// moment may also be when something is due. The ones outside of it have the offset of its ends.
const clockYears = 10

// changesOfClocks moves a moment in UTC to the clocks of a zone, for a database that has no
// zones, as Firebird before version 4, or has the ones of when it was installed: an Oracle 11
// does not know that Brazil has no summer time since 2019. moved adds the minutes {1} to {0}, and written is
// how a moment is in the SQL.
func changesOfClocks(moment fragment, moved, written, zone string, now time.Time) (fragment, error) {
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
		changes.WriteString(" when {0} < " + strings.Replace(written, "?", next.UTC().Format(time.DateTime), 1) + " then " + minutes(at))
		at = next
	}
	offset := minutes(at)
	if changes.Len() > 0 {
		offset = "case" + changes.String() + " else " + offset + " end"
	}

	return format(moved, moment, format(offset, moment)), nil
}
