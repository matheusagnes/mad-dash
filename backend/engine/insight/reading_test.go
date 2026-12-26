package insight

import (
	"testing"

	"app/engine/block"
)

func TestWhatIsMissingIsNotZeroInAReading(t *testing.T) {
	line := &block.Line{XLabels: []string{"jan", "feb", "mar", "apr"}, Series: []block.PointSeries{
		{Name: "revenue", Points: []float64{10, 0, 20, 30}, Missing: []int{1}},
		{Name: "late", Points: []float64{0, 1, 2, 3}, Missing: []int{0}},
		{Name: "third", Points: []float64{1, 1, 1, 1}},
	}}
	found, more := Read(line, 2, 2)
	if len(found) != 2 || !more {
		t.Fatalf("%d series, more %t", len(found), more)
	}
	revenue := found[0]
	if *revenue.Sum != 60 || *revenue.Mean != 20 || revenue.Missing != 1 || revenue.Hidden != 2 || *revenue.Percent != 200 {
		t.Errorf("%+v", revenue)
	}
	if len(revenue.Points) != 2 || revenue.Points[1].At != "apr" || *revenue.Points[1].Value != 30 {
		t.Errorf("the end of a long series is what matters: %+v", revenue.Points)
	}
	if late := found[1]; late.First != nil || late.Change.Change != nil {
		t.Errorf("it changed from a number that is not there: %+v", late)
	}
}

func TestPartsHaveNoFirstAndLast(t *testing.T) {
	bar := &block.Bar{Data: []block.Item{{Label: "south", Value: 30}, {Label: "north", Value: 5}}}
	found, _ := Read(bar, 1, 1)
	if whole := found[0]; whole.First != nil || whole.Change.Change != nil || whole.Points[0].At != "south" || *whole.Sum != 35 {
		t.Errorf("%+v", whole)
	}
}
