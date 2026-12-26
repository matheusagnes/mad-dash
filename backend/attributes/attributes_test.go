package attributes

import (
	"math"
	"reflect"
	"strings"
	"testing"
)

func TestWhatADirectorySends(t *testing.T) {
	long := strings.Repeat("a", LongestText+1)
	for _, c := range []struct {
		sent any
		want []string
	}{
		{"south", []string{"south"}},
		{" south ", []string{"south"}},
		{"", []string{}},
		{nil, []string{}},
		{int64(42), []string{"42"}},
		{4711.0, []string{"4711"}},
		{math.Pow(2, 60), []string{}},
		{true, []string{"true"}},
		{[]any{"south", int64(7), "south", long, "a\x00b", []any{"deep"}, map[string]any{"value": "x"}}, []string{"south", "7"}},
		{map[string]any{"value": "south"}, []string{}},
	} {
		if got := Text(c.sent); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%v: got %q, not %q", c.sent, got, c.want)
		}
	}
}

func TestTheNamesOfASetting(t *testing.T) {
	names, err := Names(" seller_code = employeeNumber ; region;")
	if want := map[string]string{"seller_code": "employeeNumber", "region": "region"}; err != nil || !reflect.DeepEqual(names, want) {
		t.Errorf("got %v, %v", names, err)
	}
	for _, wrong := range []string{"Region", "1st=x", "region=", "=region", "region=a;region=b", "a b=c", strings.Repeat("a", 65)} {
		if names, err := Names(wrong); err == nil {
			t.Errorf("%s is %v", wrong, names)
		}
	}
}
