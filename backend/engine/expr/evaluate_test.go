package expr

import (
	"strings"
	"testing"
)

func TestEvaluate(t *testing.T) {
	numbers := map[string]float64{"a": 10, "b": 4, "zero": 0}
	for source, want := range map[string]any{
		"a + b * 2":                                  18.0,
		"-(a - b) / 2.0":                             -3.0,
		"a % b":                                      2.0,
		"a / zero":                                   nil,
		"zero / zero":                                nil,
		"a + missing":                                nil,
		"coalesce(missing, 0) + coalesce(a, 0)":      10.0,
		"coalesce(missing, missing)":                 nil,
		"nullif(zero, 0)":                            nil,
		"a / nullif(b, 5)":                           2.5,
		"round(a / 3, 2)":                            3.33,
		"round(2.5)":                                 3.0,
		"floor(-2.5) + ceil(2.1) + abs(-1)":          1.0,
		"case when a > b then 1 else 2 end":          1.0,
		"case when missing > b then 1 end":           nil,
		"case when missing > b then 1 else 2 end":    2.0,
		"case when missing > 1 or a = 10 then 1 end": 1.0,
		"case when missing > 1 and a = 10 then 1 else 0 end":     0.0,
		"case when not (a <> 10) and a in (1, 10) then 7 end":    7.0,
		"case when a not in (1, null) then 1 else 0 end":         0.0,
		"case when missing is null and b is not null then 1 end": 1.0,
	} {
		node, err := ParseMetric(source)
		if err != nil {
			t.Fatal(source, err)
		}
		got := Evaluate(node, func(name string) *float64 {
			if number, ok := numbers[name]; ok {
				return &number
			}

			return nil
		})
		if want == nil != (got == nil) || got != nil && *got != want {
			t.Errorf("%s gives %v, and not %v", strings.TrimSpace(source), got, want)
		}
	}
}
