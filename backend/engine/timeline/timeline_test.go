package timeline_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"app/engine/block"
	"app/engine/timeline"
)

var days = []string{"2026-08-12", "2026-08-13", "2026-08-14", "2026-08-15"}

func line(labels ...string) *block.Line { return &block.Line{XLabels: labels} }

func moment(t testing.TB, text string) time.Time {
	t.Helper()
	at, err := time.Parse(time.DateTime, text)
	if err != nil {
		t.Fatal(err)
	}

	return at
}

func zone(t testing.TB, name string) *time.Location {
	t.Helper()
	location, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}

	return location
}

// places are the positions of the events, in UTC, on the axis.
func places(t testing.TB, b block.Block, location *time.Location, events ...string) []int {
	t.Helper()
	axis := timeline.AxisOf(b)
	if axis == nil {
		t.Fatal("there is no time axis")
	}
	var given []timeline.Event
	for _, at := range events {
		given = append(given, timeline.Event{At: moment(t, at)})
	}
	var found []int
	for _, event := range axis.Mark(b, given, location, 60).(*block.Line).Events {
		found = append(found, event.X)
	}

	return found
}

func TestWhereAnEventFalls(t *testing.T) {
	saoPaulo := zone(t, "America/Sao_Paulo")
	for name, c := range map[string]struct {
		labels []string
		zone   *time.Location
		at     string
		want   []int
	}{
		"inside a day":                    {days, time.UTC, "2026-08-14 10:00:00", []int{2}},
		"when a day starts":               {days, time.UTC, "2026-08-14 00:00:00", []int{2}},
		"right before":                    {days, time.UTC, "2026-08-13 23:59:59", []int{1}},
		"before the chart":                {days, time.UTC, "2026-08-11 23:59:59", nil},
		"the end of the last day":         {days, time.UTC, "2026-08-15 23:59:59", []int{3}},
		"after the chart":                 {days, time.UTC, "2026-08-16 00:00:00", nil},
		"the day before in the zone":      {days, saoPaulo, "2026-08-14 02:00:00", []int{1}},
		"a month":                         {[]string{"2026-01-01", "2026-02-01", "2026-03-01"}, time.UTC, "2026-02-17 12:00:00", []int{1}},
		"the last day of a longer month":  {[]string{"2026-01-01", "2026-02-01", "2026-03-01"}, time.UTC, "2026-03-31 12:00:00", []int{2}},
		"after a shorter month":           {[]string{"2026-01", "2026-02"}, time.UTC, "2026-03-01 00:00:00", nil},
		"years":                           {[]string{"2023", "2024"}, time.UTC, "2024-12-31 12:00:00", []int{1}},
		"hours":                           {[]string{"2026-08-14 09:00", "2026-08-14 10:00"}, time.UTC, "2026-08-14 10:59:00", []int{1}},
		"hours of the zone":               {[]string{"2026-08-14T09:00:00", "2026-08-14T10:00:00"}, saoPaulo, "2026-08-14 12:30:00", []int{0}},
		"a day whose midnight is missing": {[]string{"2018-11-03", "2018-11-04"}, saoPaulo, "2018-11-04 02:30:00", []int{0}},
		"with a note after the date":      {[]string{"2026-08-13", "2026-08-14 (partial)"}, time.UTC, "2026-08-14 10:00:00", []int{1}},
	} {
		if got := places(t, line(c.labels...), c.zone, c.at); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestAWholeDayIsTheSameInEveryZone(t *testing.T) {
	for _, name := range []string{"UTC", "Pacific/Kiritimati", "Pacific/Pago_Pago", "America/Sao_Paulo"} {
		at, allDay, ok := timeline.ParseDate("2026-08-14", zone(t, name))
		if !ok || !allDay {
			t.Fatal("not a day")
		}
		// It goes before what happened later on that day, wherever that is.
		later, _, _ := timeline.ParseDate("2026-08-14T00:30", zone(t, name))
		marked := timeline.AxisOf(line(days...)).Mark(line(days...), []timeline.Event{
			{At: later, Event: block.Event{Title: "later"}}, {At: at, Event: block.Event{Title: "day", AllDay: true}},
		}, zone(t, name), 1).(*block.Line)
		if len(marked.Events) != 1 || marked.Events[0].Title != "day" || marked.Events[0].X != 2 || marked.Events[0].Date != "2026-08-14T00:00:00" {
			t.Errorf("%s: %+v", name, marked.Events)
		}
	}
}

func TestChartsWithoutATimeAxis(t *testing.T) {
	for name, b := range map[string]block.Block{
		"names":            line("BR", "DE"),
		"by value":         line("2026-08-14", "2026-08-12"),
		"the same day":     line("2026-08-14", "2026-08-14"),
		"numbers":          line("1000", "2000", "3000"),
		"one point":        line("2026-08-14"),
		"one is no date":   line("2026-08-13", "2026-08-14", "Total"),
		"no such day":      line("2026-02-28", "2026-02-31"),
		"quarters":         line("2026-Q1", "2026-Q2"),
		"another number":   line("2026", "20261"),
		"bars lying down":  &block.Bars{Categories: days, Horizontal: true},
		"a bar lying down": &block.Bar{Data: []block.Item{{Label: days[0]}, {Label: days[1]}}, Horizontal: true},
		"a pie":            &block.Donut{Data: []block.Item{{Label: days[0]}, {Label: days[1]}}},
	} {
		if timeline.AxisOf(b) != nil {
			t.Errorf("%s has a time axis", name)
		}
	}
}

func TestMarkingABlock(t *testing.T) {
	events := []timeline.Event{
		{At: moment(t, "2026-08-14 12:00:00"), Event: block.Event{Title: "third"}},
		{At: moment(t, "2026-08-13 12:00:00"), Event: block.Event{Title: "first"}},
		{At: moment(t, "2026-08-13 15:00:00"), Event: block.Event{Title: "second"}},
	}
	for _, b := range []block.Block{
		line(days...), &block.Trend{XLabels: days}, &block.Combo{Categories: days}, &block.Bars{Categories: days},
		&block.Bar{Data: []block.Item{{Label: days[0]}, {Label: days[1]}, {Label: days[2]}, {Label: days[3]}}},
	} {
		marks := func(b block.Block) block.Marks {
			return reflect.ValueOf(b).Elem().FieldByName("Marks").Interface().(block.Marks)
		}
		got := marks(timeline.AxisOf(b).Mark(b, events, zone(t, "America/Sao_Paulo"), 2))
		if got.EventsDropped != 1 || len(got.Events) != 2 || got.Events[0].Title != "first" || got.Events[1].Title != "second" {
			t.Errorf("%T: %+v", b, got)
		} else if got.Events[0].Date != "2026-08-13T09:00:00" || got.Events[0].X != 1 {
			t.Errorf("%T: %+v", b, got.Events[0])
		}
		if len(marks(b).Events) != 0 {
			t.Errorf("%T: the block that is kept changed", b)
		}
	}
	// Every event the axis can show is between the dates that are asked for.
	from, to := timeline.AxisOf(line(days...)).Between()
	for name, at := range map[string]string{"Pacific/Kiritimati": "2026-08-11 10:00:00", "Pacific/Pago_Pago": "2026-08-16 10:59:59"} {
		if places(t, line(days...), zone(t, name), at) == nil || moment(t, at).Before(from) || moment(t, at).After(to) {
			t.Errorf("%s at %s is left out", at, name)
		}
	}
}

func TestDatesPeopleWrite(t *testing.T) {
	for text, want := range map[string]struct {
		at     string
		allDay bool
	}{
		"2026-08-14":                {"2026-08-14 00:00:00", true},
		"2026-08-14T09:30":          {"2026-08-14 12:30:00", false},
		"2026-08-14 09:30:15":       {"2026-08-14 12:30:15", false},
		"2026-02-14T12:00:00.000Z":  {"2026-02-14 12:00:00", false},
		"2026-02-14t12:00z":         {"2026-02-14 12:00:00", false},
		"2026-02-15T08:30:00+09:00": {"2026-02-14 23:30:00", false},
		"2026-02-14 09:00:00-0300":  {"2026-02-14 12:00:00", false},
		"2018-11-04":                {"2018-11-04 00:00:00", true}, // a day whose midnight is missing in the zone
	} {
		at, allDay, ok := timeline.ParseDate(text, zone(t, "America/Sao_Paulo"))
		if !ok || at.Format(time.DateTime) != want.at || allDay != want.allDay {
			t.Errorf("%s: %s, %t, %t", text, at, allDay, ok)
		}
	}
	for _, text := range []string{"", "yesterday", "2026-02-31", "14/08/2026", "2026-08-13-oops", "0001-01-01", "9999-12-31T23:59", "2026-08-14T25:00", "2026"} {
		if at, _, ok := timeline.ParseDate(text, time.UTC); ok {
			t.Errorf("%q was read as %s", text, at)
		}
	}
}

func TestReadingASpreadsheet(t *testing.T) {
	rows, skipped, err := timeline.ReadCSV("\ufeffData;Título;descricao\r\n14/08/2026; v4.2 ;\"new\r\ncheckout\"\r\n\r\nsoon;v4.3\r\n2026-09-01;\r\n2026-09-02 10:00;Say \"hi\"\r\n;;\r\n", time.UTC, 4)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Title != "v4.2" || rows[0].Description != "new\ncheckout" || !rows[0].AllDay || rows[0].At != moment(t, "2026-08-14 00:00:00") ||
		rows[1].Title != `Say "hi"` || rows[1].AllDay {
		t.Errorf("read %+v", rows)
	}
	// The second row takes two lines, and one is blank.
	if want := []timeline.Skipped{{Line: 5, Reason: "date_invalid"}, {Line: 6, Reason: "title_missing"}}; !slices.Equal(skipped, want) {
		t.Errorf("skipped %+v", skipped)
	}
	long, _, err := timeline.ReadCSV("date,title\n2026-08-14,"+strings.Repeat("é", 300), time.UTC, 1)
	if err != nil || len([]rune(long[0].Title)) != 255 {
		t.Errorf("a long title: %v, %v", long, err)
	}

	for reason, text := range map[string]string{
		"empty": " \n", "missing_columns": "date,when\n1,2", "too_many_rows": "date,title\n" + strings.Repeat("2026-08-14,x\n", 5),
	} {
		_, _, err := timeline.ReadCSV(text, time.UTC, 4)
		if refusal, ok := errors.AsType[*timeline.Refusal](err); !ok || refusal.Reason != reason {
			t.Errorf("%s: %v", reason, err)
		}
	}
}
