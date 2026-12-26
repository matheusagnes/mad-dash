package insight

import (
	"testing"

	"app/engine/block"
)

func TestPick(t *testing.T) {
	bars := &block.Bars{Categories: []string{"south", "north"}, Series: []block.ValueSeries{
		{Name: "revenue", Values: []float64{30, 5}, Missing: []int{0}}, {Name: "orders", Values: []float64{2, 1}},
	}}
	one := &block.Bar{Data: []block.Item{{Label: "south", Value: 30}, {Label: "north", Value: 5}}}
	line := &block.Line{XLabels: []string{"2026-12-01", "2027-01-01"}, Series: []block.PointSeries{{Name: "revenue", Points: []float64{7, 9}}}}
	card := &block.Gauge{Value: 91}
	for name, test := range map[string]struct {
		block         block.Block
		metric, point string
		want          Number
		reason        string
	}{
		"the first one":               {bars, "", "north", Number{Name: "revenue", Value: 5}, ""},
		"by its name":                 {bars, "orders", "south", Number{Name: "orders", Value: 2}, ""},
		"a name that is not there":    {bars, "secret", "south", Number{}, MetricUnavailable},
		"nobody said which bar":       {bars, "", "", Number{}, PointUnavailable},
		"a bar that is not there":     {bars, "", "west", Number{}, PointUnavailable},
		"a bar without a number":      {bars, "", "south", Number{}, NumberUnavailable},
		"the only series has no name": {one, "", "north", Number{Value: 5}, ""},
		"the last point of a line":    {line, "", "", Number{Name: "revenue", Value: 9}, ""},
		"another point of it":         {line, "", "2026-12-01", Number{Name: "revenue", Value: 7}, ""},
		"a card is one number":        {card, "", "", Number{Value: 91}, ""},
		"a block that has no number":  {&block.Sankey{}, "", "", Number{}, NumberUnavailable},
	} {
		got, err := Pick(Answer{Block: test.block}, test.metric, test.point)
		if got != test.want || Reason(err) != test.reason || (err != nil) != (test.reason != "") {
			t.Errorf("%s: got %+v and %v", name, got, err)
		}
	}
}
