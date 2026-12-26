package ordered

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"testing"

	"app/engine/reference"
)

func TestTheCanonicalForm(t *testing.T) {
	for in, want := range map[string]string{
		`{}`:                        `[]`,
		`{"a":{}}`:                  `{"a":[]}`,
		`{"0":1,"1":2}`:             `[1,2]`,
		`{"1":1,"0":2}`:             `{"0":2,"1":1}`,
		`{"a":1,"a":2,"b":0}`:       `{"a":2,"b":0}`,
		`-0`:                        `0`,
		`-0.0`:                      `0`,
		`1.0`:                       `1`,
		`1.25e25`:                   `1.25e+25`,
		`0.0001`:                    `0.0001`,
		`9007199254740993`:          `9007199254740993`,
		`9223372036854775807`:       `9223372036854775807`,
		`9223372036854775808`:       `9223372036854776000`,
		`"\u2028/\u007f\u0001\n\/"`: "\"\u2028/\u007f\\u0001\\n/\"",
		`{"b":1,"10":2,"9":3,"a":4,"B":{"d":5,"c":6}}`: `{"10":2,"9":3,"B":{"c":6,"d":5},"a":4,"b":1}`,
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

// PHP wrote large numbers and sorted some keys in other ways, so its text is put in the form
// of here first: what matters is that nothing is lost or added.
func TestCanonicalFormOfEveryRecordedValue(t *testing.T) {
	reference.Each(t, "Json.canonical", func(t *testing.T, c reference.Case) {
		var recorded string
		if err := json.Unmarshal(c.Out, &recorded); err != nil {
			t.Fatal(err)
		}
		want := jsontext.Value(recorded)
		if err := want.Canonicalize(jsontext.CanonicalizeRawInts(false)); err != nil {
			t.Fatal(err)
		}
		value, err := Decode(c.In["value"])
		if err != nil {
			t.Fatal(err)
		}
		if got, err := Canonical(value); string(got) != string(want) {
			t.Errorf("got  %s\nwant %s\n(%v)", got, want, err)
		}
	})
}

func TestTheHashOfWhatIsTheSame(t *testing.T) {
	hash := func(text string) string {
		value, err := Decode([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		hash, err := Hash(value)
		if err != nil {
			t.Fatal(err)
		}

		return hash
	}
	if one := hash(`{"a": 1.0, "b": [1, 2]}`); len(one) != 40 || one != hash(`{"b":[1,2],"a":1}`) || one == hash(`{"b":[2,1],"a":1}`) {
		t.Error("the order of keys changes a hash, or the one of a list does not")
	}
}
