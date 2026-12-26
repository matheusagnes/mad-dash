package sqlgen

import "testing"

func TestAStepIsANumberThatPeopleCountWith(t *testing.T) {
	for _, c := range []struct{ low, high, want float64 }{
		{0, 100, 10}, {0, 101, 20}, {3, 187, 20}, {0, 21, 2.5}, {-50, 450, 50}, {0, 1, 0.1}, {0.1, 0.4, 0.05},
		{0, 0.03, 0.005}, {1e6, 9e6, 1e6}, {7, 7, 1}, {9, 1, 1},
	} {
		if got := StepFor(c.low, c.high); got != c.want {
			t.Errorf("from %v to %v: got %v, want %v", c.low, c.high, got, c.want)
		}
	}
}
