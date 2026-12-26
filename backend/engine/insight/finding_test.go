package insight

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"app/engine/block"
	"app/engine/model"
	"app/engine/widget"
)

func split(text string) []string { return strings.Fields(text) }

var nan = math.NaN()

var limits = Limits{Change: 0.25, Deviation: 3.5, History: 6, Findings: 8}

// days gives one label for each value, from a day on.
func days(from string, values ...float64) series {
	s := series{name: "n", values: values, ordered: true}
	for i := range values {
		s.labels = append(s.labels, on(from).AddDate(0, 0, i).Format(time.DateOnly))
	}

	return s
}

func numbered(values ...float64) series {
	s := series{name: "n", values: values, ordered: true}
	for i := range values {
		s.labels = append(s.labels, strconv.Itoa(i+1))
	}

	return s
}

func kinds(found []Finding) string {
	var names []string
	for _, f := range found {
		names = append(names, string(f.Kind))
	}

	return strings.Join(names, " ")
}

func repeat(value float64, times int) []float64 { return slices.Repeat([]float64{value}, times) }

// weekends has a lower value on Saturdays and Sundays. It starts on a Monday and ends on a
// Sunday.
func weekends(weeks int, last float64) series {
	values := slices.Repeat([]float64{100, 100, 100, 100, 100, 20, 20}, weeks)
	values[len(values)-1] = last

	return days("2026-07-06", values...)
}

func TestInspect(t *testing.T) {
	steady := []float64{100}
	for range 11 {
		steady = append(steady, steady[len(steady)-1]*1.08)
	}
	hole := days("2026-07-01", 100, 100, 100, 100, 100)
	hole.labels = split("2026-07-01 2026-07-02 2026-07-03 2026-07-06 2026-07-07")
	backwards := days("2026-07-01", 100, 100, 100, 300)
	slices.Reverse(backwards.labels)
	slices.Reverse(backwards.values)
	countries := numbered(100, 50)
	countries.ordered, countries.labels = false, split("BR DE")
	twice := days("2026-07-01", 100, 10)
	twice.labels[1] = twice.labels[0]

	for name, c := range map[string]struct {
		series series
		want   string
	}{
		"flat":              {numbered(repeat(100, 10)...), ""},
		"steady growth":     {numbered(steady...), ""},
		"a peak":            {numbered(100, 102, 98, 101, 99, 100, 103, 500), "pop zscore"},
		"two points":        {numbered(100, 500), "pop"},
		"one point":         {numbered(42), ""},
		"none":              {numbered(), ""},
		"flat until now":    {numbered(append(repeat(50, 7), 90)...), "pop zscore"},
		"from zero":         {numbered(0, 500), ""},
		"zero until now":    {numbered(append(repeat(0, 7), 90)...), "zscore"},
		"a usual Sunday":    {weekends(4, 20), ""},
		"a bad Sunday":      {weekends(4, 2), "pop seasonal"},
		"days without data": {hole, "gap"},
		"the newest first":  {backwards, "pop"},
		// PHP compared one country with the one above it.
		"countries": {countries, ""},
		// PHP compared the last two rows, that are of the same day.
		"two rows for each day": {twice, ""},
		// PHP told it for the first number that was not the same as always.
		"almost the same as always": {numbered(append(repeat(100, 7), 101)...), ""},
		"missing at the end":        {days("2026-07-01", 100, 100, 100, nan), ""},
	} {
		if got := kinds(limits.inspect(c.series, on("2026-12-31"))); got != c.want {
			t.Errorf("%s: got %q", name, got)
		}
	}
}

func TestFindingsHaveTheirNumbers(t *testing.T) {
	found := limits.inspect(numbered(100, 102, 98, 101, 99, 100, 103, 500), on("2026-12-31"))
	if f := found[0]; f.Direction != "up" || f.At != "8" || f.Value != 500 || *f.Baseline != 103 || *f.Delta != 397 || *f.DeltaPct != 385.44 || f.ComparedTo != "7" {
		t.Errorf("got %+v", f)
	}
	if f := found[1]; *f.Baseline != 100 || f.Observations != 7 {
		t.Errorf("got %+v", f)
	}

	found = limits.inspect(weekends(4, 2), on("2026-12-31"))
	if f := found[1]; f.ComparedTo != "Sunday" || f.Observations != 3 || *f.Baseline != 20 || f.Direction != "down" || !f.Seasonal {
		t.Errorf("got %+v", f)
	}

	// Yesterday was already terrible, and it is the week before that counts.
	bad := days("2026-07-06", append(repeat(100, 14), 10, 40)...)
	if f := limits.inspect(bad, on("2026-12-31"))[0]; !f.Seasonal || f.ComparedTo != "2026-07-14" || *f.Baseline != 100 {
		t.Errorf("got %+v", f)
	}
	// PHP counted seven rows back, whatever their days were.
	bad.labels, bad.values = slices.Delete(bad.labels, 10, 11), slices.Delete(bad.values, 10, 11)
	bad.values[6] = 1
	bad.labels, bad.values = append(bad.labels, "2026-07-22"), append(bad.values, 100)
	if found := limits.inspect(bad, on("2026-12-31")); found[0].Kind == Moved && found[0].ComparedTo != "2026-07-15" {
		t.Errorf("got %+v", found[0])
	}
}

func TestWhatIsNotOverIsNotADrop(t *testing.T) {
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Fatal(err)
	}
	s := days("2026-07-01", 100, 100, 100, 5)
	months := series{name: "n", labels: split("2026-04-01 2026-05-01 2026-06-01 2026-07-01"), values: []float64{100, 100, 100, 5}}
	for _, c := range []struct {
		series series
		now    time.Time
		want   string
	}{
		{s, time.Date(2026, 7, 4, 23, 0, 0, 0, time.UTC), ""},
		{s, time.Date(2026, 7, 5, 0, 0, 0, 0, time.UTC), "pop"},
		{s, time.Date(2026, 7, 4, 23, 0, 0, 0, time.UTC).In(tokyo), "pop"},
		{months, on("2026-07-31"), ""},
		{months, on("2026-08-01"), "pop"},
	} {
		if got := kinds(limits.inspect(c.series, c.now)); got != c.want {
			t.Errorf("at %v: got %q", c.now, got)
		}
	}
}

func TestGaps(t *testing.T) {
	// Nobody works on weekends there, so only the Tuesday is missing.
	var work series
	for day := on("2026-07-06"); day.Before(on("2026-07-25")); day = day.AddDate(0, 0, 1) {
		if day.Weekday() != time.Saturday && day.Weekday() != time.Sunday && day != on("2026-07-14") {
			work.labels, work.values = append(work.labels, day.Format(time.DateOnly)), append(work.values, 100)
		}
	}
	found := limits.inspect(work, on("2026-12-31"))
	if len(found) != 1 || found[0].MissingCount != 1 || found[0].Missing[0] != "2026-07-14" || found[0].Baseline != nil || found[0].Direction != "flat" {
		t.Errorf("got %+v", found)
	}

	// PHP stopped counting at fifty, and gave the oldest ones as the most recent.
	long := days("2026-01-01", repeat(100, 200)...)
	long.labels, long.values = slices.Delete(long.labels, 20, 90), slices.Delete(long.values, 20, 90)
	if f := limits.inspect(long, on("2026-12-31"))[0]; f.MissingCount != 70 || len(f.Missing) != 10 || f.Missing[9] != "2026-03-31" {
		t.Errorf("got %+v", f)
	}
}

func dashboard(t *testing.T) []Widget {
	calm := draw(t, widget.Line, []block.Column{date("day"), number("a")}, rows{{"2026-07-01", int64(10)}, {"2026-07-02", int64(10)}, {"2026-07-03", int64(10)}})
	jump := draw(t, widget.Line, []block.Column{date("day"), number("b")}, rows{{"2026-07-01", int64(1)}, {"2026-07-02", int64(1)}, {"2026-07-03", int64(900)}})

	return []Widget{{"w1", "Calm", calm}, {"w2", "Jump", jump}}
}

func TestFind(t *testing.T) {
	alerts := []Alert{
		{"w1", Rule{"a", Max, Above, 5}},
		{"w1", Rule{"a", Max, Above, 50}},
		{"w1", Rule{"gone", Max, Above, 5}},
		{"w3", Rule{"a", Max, Above, 5}},
	}
	widgets := dashboard(t)
	found := Find(widgets, alerts, on("2026-08-01"), limits)
	// The movement is of 899 times, and PHP put it before what somebody asked for.
	if kinds(found) != "threshold pop" || found[0].Widget != "Calm" || found[1].WidgetULID != "w2" {
		t.Fatalf("got %+v", found)
	}
	if f := found[0]; f.Value != 10 || *f.Baseline != 5 || *f.DeltaPct != 100 || f.ComparedTo != "gt" || f.Aggregation != Max {
		t.Errorf("got %+v", f)
	}
	if n := Inspected(widgets); n != 2 {
		t.Errorf("%d series", n)
	}

	// The end of it may have been left out.
	widgets[1].Truncated = true
	if found := Find(widgets, nil, on("2026-08-01"), limits); len(found) != 0 {
		t.Errorf("got %+v", found)
	}
}

func TestExplainWithAFilter(t *testing.T) {
	columns := []block.Column{date("day"), number("n")}
	widgets := []Widget{{"w", "Sales", draw(t, widget.Line, columns, rows{{"2026-07-01", int64(400)}, {"2026-07-02", int64(400)}, {"2026-07-03", int64(200)}})}}
	regions := map[string]rows{
		"north": {{"2026-07-01", int64(100)}, {"2026-07-02", int64(100)}, {"2026-07-03", int64(100)}},
		"south": {{"2026-07-01", int64(100)}, {"2026-07-02", int64(105)}, {"2026-07-03", int64(5)}},
		// It sold nothing on the last day. PHP compared its second day with its first.
		"east": {{"2026-07-01", int64(90)}, {"2026-07-02", int64(90)}},
	}
	filters := []Filter{{"one", "", []string{"x"}}, {"region", "Region", []string{"north", "south", "broken", "east", "west"}}}
	asked := 0
	ask := func(_ context.Context, ulid, filter, value string) (Answer, error) {
		asked++
		if ulid != "w" || filter != "region" {
			t.Errorf("asked for %s of %s", filter, ulid)
		}
		if value == "broken" {
			return Answer{}, errors.New("broken")
		}

		return draw(t, widget.Line, columns, regions[value]), nil
	}

	found := Find(widgets, nil, on("2026-08-01"), limits)
	drills := Explain(t.Context(), append(found, found...), widgets, filters, ask, Budget{4, time.Minute})
	if asked != 4 || len(drills) != 1 {
		t.Fatalf("asked %d times for %+v", asked, drills)
	}
	d := drills[0]
	if d.Dimension != "Region" || d.Leader != "south" || len(d.Segments) != 3 || d.At != "2026-07-03" {
		t.Fatalf("got %+v", d)
	}
	// It is 50 of the 200 that all regions lost. PHP divided by what the ones it asked
	// for did.
	if s := d.Segments[0]; *s.Delta != -100 || *s.Share != 50 {
		t.Errorf("got %+v", s)
	}
	if s := d.Segments[1]; s.Label != "east" || s.Current != nil || *s.Baseline != 90 || s.Delta != nil || s.Share != nil {
		t.Errorf("got %+v", s)
	}
	if s := d.Segments[2]; *s.Delta != 0 || *s.Share != 0 {
		t.Errorf("got %+v", s)
	}

	for name, budget := range map[string]Budget{"no questions": {0, time.Minute}, "no time": {4, 0}} {
		if drills := Explain(t.Context(), found, widgets, filters, ask, budget); len(drills) != 0 {
			t.Errorf("%s: got %+v", name, drills)
		}
	}
	if drills := Explain(t.Context(), found, widgets, filters[:1], ask, Budget{4, time.Minute}); len(drills) != 0 {
		t.Errorf("one value explains %+v", drills)
	}
}

func TestExplainWithTheOtherSeries(t *testing.T) {
	ask := func(context.Context, string, string, string) (Answer, error) {
		return Answer{}, errors.New("nothing was to be asked")
	}
	line := func(columns ...block.Column) []Widget {
		answer := draw(t, widget.Line, append([]block.Column{date("day")}, columns...),
			rows{{"2026-07-01", int64(100), int64(100)}, {"2026-07-02", int64(100), int64(100)}, {"2026-07-03", int64(5), int64(90)}})

		return []Widget{{"w", "Sales", answer}}
	}
	widgets := line(money("south"), money("north"))
	drills := Explain(t.Context(), Find(widgets, nil, on("2026-08-01"), limits), widgets, nil, ask, Budget{4, time.Minute})
	if len(drills) != 1 || drills[0].Source != "series" || drills[0].Leader != "south" || *drills[0].Segments[1].Delta != -10 || drills[0].Segments[0].Share != nil {
		t.Errorf("got %+v", drills)
	}
	// PHP added the money and the orders to say which part of the drop each one was.
	widgets = line(money("revenue"), number("orders"))
	if drills := Explain(t.Context(), Find(widgets, nil, on("2026-08-01"), limits), widgets, nil, ask, Budget{4, time.Minute}); len(drills) != 0 {
		t.Errorf("got %+v", drills)
	}
}

func TestHeadlines(t *testing.T) {
	rate := block.Column{Name: "rate", Type: "number", Format: &model.Format{Kind: "percent"}}
	sales := rows{{"2026-07-01", int64(10), 0.5}, {"2026-07-02", int64(20), 0.7}}
	truncated := draw(t, widget.Line, []block.Column{date("day"), number("n")}, sales)
	truncated.Truncated = true
	widgets := []Widget{
		{"1", "Sales", draw(t, widget.Table, []block.Column{date("day"), money("revenue"), rate}, sales)},
		{"2", "Codes", draw(t, widget.Table, []block.Column{date("day"), number("id"), rate}, sales)},
		{"3", "Part", truncated},
		{"4", "Now", draw(t, widget.Trend, []block.Column{date("day"), number("n")}, sales)},
		{"5", "Regions", draw(t, widget.Bar, []block.Column{text("region"), number("n")}, rows{{"north", int64(1)}, {"south", int64(2)}})},
		{"6", "Empty", draw(t, widget.KPIs, []block.Column{number("a")}, rows{{nil}})},
		{"7", "Total", draw(t, widget.KPIs, []block.Column{number("Total")}, rows{{int64(0)}})},
	}
	var got []string
	for _, h := range Headlines(widgets, 9) {
		got = append(got, fmt.Sprintf("%s/%s=%v %v", h.Widget, h.Metric, h.Value, h.Summed))
	}
	want := []string{"Sales/revenue=30 true", "Now/=20 false", "Regions/north=1 false", "Regions/south=2 false", "Total/=0 false"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
	if got := Headlines(widgets, 2); len(got) != 2 {
		t.Errorf("got %+v", got)
	}
}
