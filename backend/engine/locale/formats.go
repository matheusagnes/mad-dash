package locale

import (
	"maps"
	"strings"

	"app/engine/model"
	"app/engine/period"
)

// Formats is what an organization chose about how its dates and numbers are written, whatever
// the language of who reads. What is empty follows the language.
type Formats struct {
	// FirstWeekday is the day that weeks begin on, from 0 for Sunday to 6 for Saturday. Nil is
	// for Monday.
	FirstWeekday *int   `json:"firstWeekday,omitzero"`
	Dates        string `json:"dates,omitzero"`
	Numbers      string `json:"numbers,omitzero"`
}

// The names of what may be chosen. frontend/src/shared/formats.ts has the same.
var (
	DateFormats   = []string{"dmy", "mdy", "ymd", "dmy-dots"}
	NumberFormats = []string{"point", "comma", "space"} // by what is between the thousands
)

var (
	// The day, the month of a year and the day of a month.
	dateLayouts = map[string][3]string{
		"dmy": {"02/01/2006", "01/2006", "02/01"}, "mdy": {"01/02/2006", "01/2006", "01/02"},
		"ymd": {"2006-01-02", "2006-01", "01-02"}, "dmy-dots": {"02.01.2006", "01.2006", "02.01"},
	}
	// What is before the decimals, and between the thousands.
	separators = map[string][2]string{"point": {",", "."}, "comma": {".", ","}, "space": {",", "\u00a0"}}
)

// Week is where the weeks begin.
func (f Formats) Week() period.Week {
	if f.FirstWeekday == nil {
		return 0
	}

	return period.Week((*f.FirstWeekday + 6) % 7)
}

// With writes as an organization chose, with the words of the language.
func (l Locale) With(f Formats) Locale {
	if marks, ok := separators[f.Numbers]; ok {
		l.decimal, l.thousand, l.alone = marks[0], marks[1], false
	}
	if layouts, ok := dateLayouts[f.Dates]; ok {
		clock := " 15:04"
		if strings.HasSuffix(l.moment, "PM") {
			clock = " 3:04 PM"
		}
		l.day, l.month, l.moment = layouts[0], layouts[1], layouts[0]+clock
		l.styles = maps.Clone(l.styles)
		named, _, _ := strings.Cut(l.styles["weekday"], " ")
		l.styles["short"], l.styles[model.DateStyle("weekday")] = layouts[0], named+" "+layouts[2]
	}

	return l
}
