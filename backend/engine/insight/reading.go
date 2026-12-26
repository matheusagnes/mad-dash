package insight

import (
	"math"
	"slices"

	"app/engine/block"
)

// Series is one of a chart for somebody who cannot see the chart, with the arithmetic done.
type Series struct {
	Metric string  `json:"metric"`
	Points []Point `json:"points"`
	// Hidden counts the points that did not fit, which are in the totals all the same, and
	// Missing the ones without a number.
	Hidden  int      `json:"hidden,omitzero"`
	Missing int      `json:"missing,omitzero"`
	Sum     *float64 `json:"sum"`
	Mean    *float64 `json:"mean"`
	First   *float64 `json:"first"`
	Last    *float64 `json:"last"`
	Change
}

type Point struct {
	At    string   `json:"at,omitzero"`
	Value *float64 `json:"value"`
}

// Change is nil where there is nothing to compare, which is not the same as no change.
type Change struct {
	Change  *float64 `json:"change"`
	Percent *float64 `json:"changePct"`
}

func ChangeOf(from, to *float64) Change {
	if from == nil || to == nil {
		return Change{}
	}
	change := Change{Change: there(*to - *from)}
	if *from != 0 {
		change.Percent = there(math.Round((*to-*from)/math.Abs(*from)*10000) / 100)
	}

	return change
}

func there(value float64) *float64 {
	if !isThere(value) {
		return nil
	}

	return &value
}

// Read gives the first series of a chart, and says if there are others. Of a long one it
// keeps the end when it follows time, and the start when it does not.
func Read(b block.Block, series, points int) (readings []Series, more bool) {
	all := slices.DeleteFunc(seriesOf(b), isBlank)
	readings = []Series{}
	for _, s := range all[:min(len(all), series)] {
		reading := Series{Metric: s.name, Points: []Point{}, Hidden: max(0, len(s.values)-points)}
		sum, count := 0.0, 0
		for _, value := range s.values {
			if isThere(value) {
				sum, count = sum+value, count+1
			}
		}
		reading.Missing = len(s.values) - count
		if count > 0 {
			reading.Mean = there(sum / float64(count))
			if s.adds() {
				reading.Sum = there(sum)
			}
		}
		from := 0
		if s.ordered {
			from = reading.Hidden
			reading.First, reading.Last = there(s.values[0]), there(s.values[len(s.values)-1])
			reading.Change = ChangeOf(reading.First, reading.Last)
		}
		for i := from; i < min(len(s.values), from+points); i++ {
			point := Point{Value: there(s.values[i])}
			if s.labels != nil {
				point.At = s.labels[i]
			}
			reading.Points = append(reading.Points, point)
		}
		readings = append(readings, reading)
	}

	return readings, len(all) > series
}

func isBlank(s series) bool { return len(s.values) == 0 }
