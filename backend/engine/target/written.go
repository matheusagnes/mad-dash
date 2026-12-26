package target

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Most is what the column of a number has room for.
const Most = 1e14

var (
	iso     = regexp.MustCompile(`^(\d{4})(?:-(\d{1,2})(?:-(\d{1,2})(?:[T ].*)?)?)?$`)
	slashed = regexp.MustCompile(`^(?:(\d{1,2})[/.-])?(\d{1,2})[/.-](\d{4})$`)
	digits  = regexp.MustCompile(`^-?\d+(?:\.\d+)?$`)
)

// Day reads a period as people write it in a spreadsheet: 2026, 2026-12, 12/2026, 2026-12-31 or
// 31/12/2026. MonthFirst is for who writes 12/31/2026.
func Day(text string, monthFirst bool) (time.Time, bool) {
	text = strings.TrimSpace(text)
	year, month, day := "", "1", "1"
	if match := iso.FindStringSubmatch(text); match != nil {
		year = match[1]
		if match[2] != "" {
			month = match[2]
		}
		if match[3] != "" {
			day = match[3]
		}
	} else if match := slashed.FindStringSubmatch(text); match != nil {
		month, year = match[2], match[3]
		if match[1] != "" {
			day = match[1]
			if monthFirst {
				month, day = day, month
			}
		}
	} else {
		return time.Time{}, false
	}
	at, err := time.Parse("2006-1-2", year+"-"+strings.TrimLeft(month, "0")+"-"+strings.TrimLeft(day, "0"))

	return at, err == nil && at.Year() > 0
}

// Number reads one with the mark that separates the cents where it was written: a comma or a
// point. The other one separates the thousands, and has to be where they are.
func Number(text, mark string) (float64, bool) {
	text = strings.NewReplacer("\u00a0", "", " ", "", "R$", "", "$", "", "€", "").Replace(text)
	other := ","
	if mark == "," {
		other = "."
	}
	whole, cents, hasCents := strings.Cut(text, mark)
	groups := strings.Split(whole, other)
	for i, group := range groups[1:] {
		if len(group) != 3 || i == 0 && (groups[0] == "" || len(strings.TrimPrefix(groups[0], "-")) > 3) {
			return 0, false
		}
	}
	text = strings.Join(groups, "")
	if hasCents {
		text += "." + cents
	}
	if !digits.MatchString(text) {
		return 0, false
	}
	number, err := strconv.ParseFloat(text, 64)

	return number, err == nil && math.Abs(number) < Most
}
