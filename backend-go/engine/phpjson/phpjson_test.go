package phpjson

import (
	"encoding/json/v2"
	"testing"

	"app/engine/reference"
)

// The right column is what App\Support\Json::canonical answered.
func TestCanonicalFormWhereTheLanguagesDiffer(t *testing.T) {
	for in, want := range map[string]string{
		`{}`:                        `[]`,
		`{"a":{}}`:                  `{"a":[]}`,
		`{"0":1,"1":2}`:             `[1,2]`,
		`{"1":1,"0":2}`:             `[2,1]`,
		`{"a":1,"a":2,"b":0}`:       `{"a":2,"b":0}`,
		`-0`:                        `0`,
		`-0.0`:                      `-0`,
		`1.0`:                       `1`,
		`1e25`:                      `1.0e+25`,
		`1.25e25`:                   `1.25e+25`,
		`1e16`:                      `10000000000000000`,
		`1e17`:                      `1.0e+17`,
		`0.0001`:                    `0.0001`,
		`0.00001`:                   `1.0e-5`,
		`9223372036854775807`:       `9223372036854775807`,
		`9223372036854775808`:       `9.223372036854776e+18`,
		`"\u2028/\u007f\u0001\n\/"`: "\"\\u2028/\u007f\\u0001\\n/\"",
		`{"b":1,"10":2,"9":3,"a":4,"-5":5,"05":6,"1.5":7,"":8}`: `{"":8,"-5":5,"1.5":7,"05":6,"9":3,"10":2,"a":4,"b":1}`,
	} {
		value, err := Decode([]byte(in))
		if err != nil {
			t.Errorf("%s: %v", in, err)
			continue
		}
		if got, err := Canonical(value); string(got) != want {
			t.Errorf("%s: got %s, want %s (%v)", in, got, want, err)
		}
	}
}

func TestInvalidJSONIsRefused(t *testing.T) {
	for _, in := range []string{``, `{`, `[1,]`, `{"a":1} 2`, "\"\xff\"", `"\ud800"`, `NaN`, `'a'`} {
		if value, err := Decode([]byte(in)); err == nil {
			t.Errorf("%q was read as %v", in, value)
		}
	}
}

func TestCanonicalFormOfEveryRecordedValue(t *testing.T) {
	reference.Each(t, "Json.canonical", func(t *testing.T, c reference.Case) { compare(t, c, Canonical) })
}

func TestHashOfEveryRecordedValue(t *testing.T) {
	reference.Each(t, "Json.hash", func(t *testing.T, c reference.Case) { compare(t, c, Hash) })
}

func compare[T string | []byte](t *testing.T, c reference.Case, function func(any) (T, error)) {
	t.Helper()
	var want string
	if err := json.Unmarshal(c.Out, &want); err != nil {
		t.Fatal(err)
	}
	value, err := Decode(c.In["value"])
	if err != nil {
		t.Fatal(err)
	}
	if got, err := function(value); string(got) != want {
		t.Errorf("got  %s\nwant %s\n(%v)", got, want, err)
	}
}
