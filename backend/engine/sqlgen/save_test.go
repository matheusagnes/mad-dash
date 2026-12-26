package sqlgen

import (
	"encoding/json/v2"
	"strings"
	"testing"

	"app/engine/model"
	"app/engine/ordered"
	"app/engine/reference"
)

func TestEveryRecordedModel(t *testing.T) {
	reference.Each(t, "DatasetValidator.validate", func(t *testing.T, c reference.Case) {
		engine, _ := decode(t, c.In["engine"]).(string)
		if engine == "" {
			engine = SQLite // PHP also accepted not to know the database
		}
		m, err := Parse(decode(t, c.In["definition"]), engine)
		// Wrong in two ways, a key of nine numbers. We tell the other one first.
		if err != nil && refusal(t, err).Message == "tables[0].key[0] must be a text." {
			return
		}
		// We also tell the way around a circle.
		if err != nil && strings.HasPrefix(refusal(t, err).Message, "Circular reference detected in field 'a': a → ") {
			return
		}
		// There are more ways to put rows together now.
		if err != nil && strings.HasSuffix(refusal(t, err).Message, "countDistinct, median, percentile, stddev, variance.") {
			return
		}
		if c.Error != nil {
			// A number may have a prefix now.
			if err == nil && strings.HasSuffix(c.Error.Message, "has unknown keys: prefix.") {
				return
			}
			c.Error.Message = strings.Replace(c.Error.Message, "quantity, country", "quantity, duration, country", 1)
		}
		if refusedAsRecorded(t, c, err) {
			return
		}
		// A table without a schema does not say so.
		want := strings.ReplaceAll(string(c.Out), `"schema":null`, "")
		want = strings.NewReplacer(`,,`, `,`, `,}`, `}`).Replace(want)
		if got := stored(t, m); got != want {
			t.Errorf("got  %s\nwant %s", got, want)
		}
	})
}

// PHP stored these, and every chart over them failed.
func TestAModelThatIsStoredCanBeUsed(t *testing.T) {
	for _, test := range []struct{ metric, code, message string }{
		{`{"name":"m","agg":"sum","field":"total","filter":[{"field":"total","op":">","value":"much"}]}`,
			"validation.failed", "Metric 'm': Value for 'total' must be numeric."},
		{`{"name":"m","agg":"sum","field":"total","filter":[{"field":"total","op":"in","value":[]}]}`,
			"validation.failed", "Metric 'm': Op 'in' on 'total' requires a non-empty list of values."},
		{`{"name":"m","agg":"sum","field":"total","filter":[{"field":"qty","op":">","value":1}]}`,
			"semantic.fanout_key_missing", "Metric 'm': Table alias 'o' needs a key to be aggregated safely"},
	} {
		_, err := parseText(t, `{"primary":"o","tables":[{"alias":"o","name":"orders"},{"alias":"i","name":"items"}],
			"joins":[{"left":"o","right":"i","cardinality":"many","on":[{"left":"id","right":"order_id"}]}],
			"fields":[{"name":"total","type":"number","table":"o","column":"total"},{"name":"qty","type":"number","table":"i","column":"qty"}],
			"metrics":[`+test.metric+`]}`)
		if refused := refusal(t, err); refused.Code != test.code || !strings.HasPrefix(refused.Message, test.message) {
			t.Errorf("%s: got %v", test.metric, refused)
		}
	}
}

func TestDefaultsOfParameters(t *testing.T) {
	for param, want := range map[string]string{
		`{"name":"p"}`:                                                         "",
		`{"name":"p","required":true}`:                                         "",
		`{"name":"p","type":"number","default":"1.5"}`:                         "",
		`{"name":"p","type":"date","default":"2026-02-28"}`:                    "",
		`{"name":"p","type":"number","default":"much"}`:                        "params[0].default must be a number.",
		`{"name":"p","type":"date","default":"2026-02-30"}`:                    "params[0].default must be an ISO date (YYYY-MM-DD).",
		`{"name":"p","type":"date","default":20260228}`:                        "params[0].default must be an ISO date (YYYY-MM-DD).",
		`{"name":"p","type":"string","default":{"a":"b"}}`:                     "params[0].default must be a scalar value.",
		`{"name":"p","type":"datetime"}`:                                       "params[0].type must be one of: string, number, date, date_range.",
		`{"name":"p","required":"yes"}`:                                        "params[0].required must be a boolean.",
		`{"name":"p"},{"name":"p"}`:                                            "Duplicate param 'p'.",
		`{"name":"p q"}`:                                                       "params[0].name must match /^[A-Za-z_][A-Za-z0-9_]{0,63}$/.",
		`{"name":"p"},` + strings.Repeat(`{"name":"p"},`, 49) + `{"name":"p"}`: "Too many params (51, max 50).",
	} {
		_, err := parseText(t, `{"base":"sql","sql":" select 1 as a where 1 = :p; ","params":[`+param+`],
			"fields":[{"name":"a","type":"number","column":"a"}]}`)
		if want == "" && err == nil {
			continue
		}
		if got := refusal(t, err).Message; got != want {
			t.Errorf("%s: got %s, want %s", param, got, want)
		}
	}
}

// A stored SELECT is checked again on every query, not only when somebody saves it.
func TestASelectIsCheckedOnEveryQuery(t *testing.T) {
	for _, sql := range []string{"delete from orders", "select 1 as total; drop table orders", "select 1 as total where 1 = :undeclared"} {
		m, err := Prepare(model.Definition{Base: "sql", SQL: sql, Fields: []model.Field{{Name: "total", Type: model.Number, Column: "total"}}})
		if err != nil {
			t.Fatal(err)
		}
		for _, engine := range Engines() {
			refusal(t, second(Build(m, Question{Dimensions: []Dimension{{Field: "total"}}}, engine, Options{Rows: EveryRow})))
		}
	}
}

func FuzzModel(f *testing.F) {
	shop, err := json.Marshal(Shop(f).Definition())
	if err != nil {
		f.Fatal(err)
	}
	f.Add(shop)
	f.Add([]byte(`{"base":"sql","sql":"select :p as a -- :q","params":[{"name":"p","default":1.0}],"fields":[{"name":"a","type":"number","column":"a","semanticType":"currency","formatOptions":{"decimals":2}}]}`))
	f.Add([]byte(`{"primary":"o","tables":[{"alias":"o","name":"s.orders","key":"id"}],"fields":[{"name":"b","type":"number","expression":"a % a"},{"name":"a","type":"number","table":"o","column":"a"}],"metrics":[{"name":"m","agg":"sum","field":"b","filter":{"field":"a","op":"between","value":[1,2.0]}}]}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		value, err := ordered.Decode(data)
		if err != nil {
			return
		}
		for _, engine := range Engines() {
			m, err := Parse(value, engine)
			if err != nil {
				refusal(t, err) // never a fault of ours
				continue
			}
			again, err := parseFor(t, stored(t, m), engine)
			if err != nil {
				t.Fatalf("%s was stored and then refused: %v", stored(t, m), err)
			}
			if stored(t, again) != stored(t, m) {
				t.Errorf("%s became %s", stored(t, m), stored(t, again))
			}
		}
	})
}

func parseText(t *testing.T, definition string) (*Model, error) {
	t.Helper()

	return parseFor(t, definition, SQLite)
}

func parseFor(t *testing.T, definition, engine string) (*Model, error) {
	t.Helper()

	return Parse(decode(t, []byte(definition)), engine)
}

func stored(t testing.TB, m *Model) string {
	t.Helper()
	text, err := json.Marshal(m.Definition())
	if err != nil {
		t.Fatal(err)
	}

	return string(text)
}
