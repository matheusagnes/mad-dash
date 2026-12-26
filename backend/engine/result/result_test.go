package result

import (
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"math"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"app/engine/ordered"
	"app/engine/reference"
)

func decode(t *testing.T, data []byte) any {
	t.Helper()
	value, err := ordered.Decode(data)
	if err != nil {
		t.Fatal(err)
	}

	return value
}

func field(value any, name string) any {
	if object, ok := value.(*ordered.Map); ok {
		value, _ := object.Get(name)

		return value
	}

	return nil
}

func table(t *testing.T, value any) [][]any {
	t.Helper()
	rows := [][]any{}
	for _, row := range value.([]any) {
		cells := row.([]any)
		for i, cell := range cells {
			if encoded, ok := field(cell, "$base64").(string); ok {
				bytes, err := base64.StdEncoding.DecodeString(encoded)
				if err != nil {
					t.Fatal(err)
				}
				cells[i] = string(bytes)
			}
			if encoded, ok := field(cell, "base64").(string); ok {
				bytes, err := base64.StdEncoding.DecodeString(encoded)
				if err != nil {
					t.Fatal(err)
				}
				cells[i] = Binary(bytes)
			}
		}
		rows = append(rows, cells)
	}

	return rows
}

func column(rows [][]any, i int) [][]any {
	cells := make([][]any, len(rows))
	for j, row := range rows {
		cells[j] = []any{row[i]}
	}

	return cells
}

const (
	digitsAreText  = "a text of digits stays a text: the database had a number type to choose"
	firstRowIsNull = "PHP took the type from the first row, and called a column of numbers a text"
)

// Where the answer is not the recorded one, by the rows sent.
var changed = map[string]string{
	`[["10","x1"],["2.5","7"],[null,"y"]]`: digitsAreText,
	`[["2026-07",100],["2026-08","75"]]`:   digitsAreText,
	`[["2025-08-11",1,null],["2025-07-30",1,null],["2025-05-05",1,null],["2025-04-10",1,null],["2025-02-20",1,3.0],["2025-01-15",1,2.0]]`: firstRowIsNull,
	`[[null,null,42.0],["BR",200.5,200.5],["DE",null,99.9],["JP",300.75,300.75]]`:                                                         firstRowIsNull,
	`[[null,null,42],["BR",200.5,200.5],["DE",null,99.9],["JP",300.75,300.75]]`:                                                           firstRowIsNull,
	`[[null,"2025-07-01",null],["BR","2025-01-01",200.5],["DE","2025-04-01",null],["DE","2025-07-01",null],["JP","2025-04-01",300.75]]`:   firstRowIsNull,
	`[["2025-04-10",null],["2025-08-11",99.9]]`:                                                                                           firstRowIsNull,
}

func TestEveryRecordedResult(t *testing.T) {
	// The recording has the names of the PHP drivers.
	engines := map[string][2]string{
		"DOUBLE": {"sqlite"}, "INTEGER": {"sqlite"}, "STRING": {"sqlite"}, "NULL": {"sqlite"}, "": {"sqlite"},
		"LONGLONG": {"mysql", "BIGINT"}, "NEWDECIMAL": {"mysql", "DECIMAL"}, "DATETIME": {"mysql", "DATETIME"},
		"fixed": {"snowflake", "FIXED"}, "timestamp_ntz": {"snowflake", "TIMESTAMP_NTZ"}, "BOOLEAN": {"snowflake", "BOOLEAN"},
		"RECORD": {"bigquery", "RECORD"},
	}
	reference.Each(t, "ResultNormalizer.normalize", func(t *testing.T, c reference.Case) {
		if changed[string(c.In["rows"])] != "" {
			return
		}
		rows, out := table(t, decode(t, c.In["rows"])), decode(t, c.Out)
		wantRows := table(t, field(out, "rows"))
		meta := decode(t, c.In["meta"]).([]any)
		for i, want := range field(out, "columns").([]any) {
			var native, declared string
			if i < len(meta) {
				native, _ = field(meta[i], "native_type").(string)
				declared, _ = field(meta[i], "sqlite:decl_type").(string)
			}
			engine, known := engines[native]
			if !known {
				engine = [2]string{"pgsql", strings.ToUpper(native)}
			}
			if declared != "" {
				engine = [2]string{"sqlite", declared}
			}

			cells := column(rows, i)
			types := Normalize(engine[0], []string{engine[1]}, cells)
			if got, want := types[0], Type(field(want, "type").(string)); got != want {
				t.Errorf("column %d (%s): got %s, want %s\n%s", i, native, got, want, c.In["rows"])
			}
			if want := column(wantRows, i); !reflect.DeepEqual(cells, want) {
				t.Errorf("column %d (%s):\n got %#v\nwant %#v", i, native, cells, want)
			}
		}
	})
}

func TestEveryRecordedType(t *testing.T) {
	for function, engine := range map[string]string{
		"BigQueryTypeMap.normalize": "bigquery", "SnowflakeTypeMap.normalize": "snowflake", "ClickHouseTypeMap.normalize": "clickhouse",
	} {
		reference.Each(t, function, func(t *testing.T, c reference.Case) {
			var name, want string
			if err := json.Unmarshal(c.In["type"], &name); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(c.Out, &want); err != nil {
				t.Fatal(err)
			}
			if got := TypeOf(engine, name); string(got) != want {
				t.Errorf("%s: got %q, want %q", name, got, want)
			}
		})
	}
}

func TestEveryRecordedLimit(t *testing.T) {
	reference.Each(t, "ResultLimiter.truncate", func(t *testing.T, c reference.Case) {
		out := decode(t, c.Out)
		rows, truncated := Truncate(table(t, decode(t, c.In["rows"])), int(decode(t, c.In["limit"]).(int64)))
		if !reflect.DeepEqual(rows, table(t, field(out, "rows"))) || truncated != field(out, "truncated") {
			t.Errorf("got %d rows, %v", len(rows), truncated)
		}
	})
	reference.Each(t, "ResultLimiter.capCells", func(t *testing.T, c reference.Case) {
		out, rows := decode(t, c.Out), table(t, decode(t, c.In["rows"]))
		capped := CapCells(rows, int(decode(t, c.In["cellBytes"]).(int64)))
		if !reflect.DeepEqual(rows, table(t, field(out, "rows"))) || capped != field(out, "truncatedCells") {
			t.Errorf("got %v, %v", rows, capped)
		}
	})
}

func TestEveryRecordedMeaning(t *testing.T) {
	kinds := map[string]any{"": nil, "percent": "percent", "currency": "currency", "quantity": "number"}
	reference.Each(t, "SqlColumnFormats.decorate", func(t *testing.T, c reference.Case) {
		rows := table(t, decode(t, c.In["rows"]))
		columns := decode(t, c.In["columns"]).([]any)
		for i, want := range decode(t, c.Out).([]any) {
			if field(columns[i], "format") != nil {
				continue // chosen by somebody, so nobody asks
			}
			name := field(columns[i], "name").(string)
			got := kinds[Meaning(name, Type(field(columns[i], "type").(string)), rows, i)]
			if want := field(field(want, "format"), "kind"); got != want {
				t.Errorf("%s: got %v, want %v", name, got, want)
			}
		}
	})
}

func TestCells(t *testing.T) {
	for _, c := range []struct {
		engine, kind string
		values       []any
		t            Type
		want         []any
	}{
		{"pgsql", "NUMERIC", []any{"10.50", "007", "1e3", "-0", "1,5", "NaN", "123456789012345.6", "123456789012345", "1234567890123456", "1e999", "12345678901234567890"}, Number,
			[]any{10.5, "007", 1000.0, int64(0), "1,5", "NaN", "123456789012345.6", int64(123456789012345), "1234567890123456", "1e999", "12345678901234567890"}},
		{"pgsql", "INT8", []any{int64(9007199254740993), int64(-9007199254740993), int64(1)}, Number, []any{"9007199254740993", "-9007199254740993", int64(1)}},
		{"pgsql", "BYTEA", []any{`\x6f69`, `\xzz`, nil}, Bytes, []any{Binary("oi"), Binary(`\xzz`), nil}},
		{"pgsql", "_INT4", []any{"{1,2}"}, String, []any{"{1,2}"}},
		{"pgsql", "TEXT", []any{"12", "a\xff"}, String, []any{"12", Binary("a\xff")}},
		{"pgsql", "JSONB", []any{`{"a": 1}`}, JSON, []any{`{"a": 1}`}},
		{"mysql", "BIT", []any{"\x01", "\x00", nil}, Boolean, []any{true, false, nil}},
		{"mysql", "BIT", []any{"\x01", "\x01\x02", nil}, Number, []any{int64(1), int64(258), nil}},
		{"mysql", "BIT", []any{nil}, Boolean, []any{nil}},
		{"mysql", "BIT", []any{strings.Repeat("\xff", 8)}, Number, []any{"18446744073709551615"}},
		{"mysql", "UNSIGNED BIGINT", []any{"18446744073709551615", int64(3)}, Number, []any{"18446744073709551615", int64(3)}},
		{"mysql", "BLOB", []any{"text", "\x89PNG"}, String, []any{"text", Binary("\x89PNG")}},
		{"sqlsrv", "MONEY", []any{"12.5000"}, Number, []any{12.5}},
		{"sqlsrv", "BIT", []any{true}, Boolean, []any{true}},
		{"sqlsrv", "VARBINARY", []any{"a"}, Bytes, []any{Binary("a")}},
		{"sqlite", "BOOLEAN", []any{int64(1), int64(0), int64(2), "TRUE", "f", "maybe"}, Boolean, []any{true, false, int64(2), true, false, "maybe"}},
		{"sqlite", "", []any{nil, int64(1), 2.5}, Number, []any{nil, int64(1), 2.5}},
		{"sqlite", "", []any{"2024"}, String, []any{"2024"}},
		{"sqlite", "", []any{int64(1), "x"}, String, []any{int64(1), "x"}},
		{"sqlite", "", []any{true, nil}, Boolean, []any{true, nil}},
		{"clickhouse", "Nullable(UInt64)", []any{"12", "18446744073709551615"}, Number, []any{int64(12), "18446744073709551615"}},
	} {
		rows := make([][]any, len(c.values))
		for i, value := range c.values {
			rows[i] = []any{value}
		}
		want := make([][]any, len(c.want))
		for i, value := range c.want {
			want[i] = []any{value}
		}
		if types := Normalize(c.engine, []string{c.kind}, rows); types[0] != c.t || !reflect.DeepEqual(rows, want) {
			t.Errorf("%s %s:\n got %s %#v\nwant %s %#v", c.engine, c.kind, types[0], rows, c.t, want)
		}
	}
}

func TestTypes(t *testing.T) {
	for _, c := range []struct {
		engine, name string
		want         Type
	}{
		{"sqlite", "VARCHAR(80)", String}, {"sqlite", "decimal(10,2)", Number}, {"sqlite", "BLOB", Bytes}, {"sqlite", "DATETIME", Datetime},
		{"sqlite", "date", Date}, {"sqlite", "json", JSON}, {"sqlite", "color", String}, {"sqlite", "", ""},
		{"clickhouse", "LowCardinality(Nullable(DateTime64(3, 'UTC')))", Datetime}, {"clickhouse", "Date32", Date}, {"clickhouse", "IntervalDay", ""},
		{"clickhouse", "Decimal128(3)", Number}, {"clickhouse", "Enum16('a' = 1)", String}, {"clickhouse", "BFloat16", Number},
		{"bigquery", "ARRAY<STRUCT<a INT64>>", String}, {"snowflake", "number(38,0)", Number},
		{"sqlsrv", "DATETIMEOFFSET", Datetime}, {"mysql", "UNSIGNED INT", Number}, {"oracle", "NUMBER", Number}, {"db2", "NUMBER", ""},
		{"athena", "DECIMAL(10,2)", Number}, {"databricks", "STRUCT<A:INT>", JSON}, {"databricks", "TIMESTAMP_NTZ", Datetime}, {"spark", "INTERVAL_DAY_TIME", String},
	} {
		if got := TypeOf(c.engine, c.name); got != c.want {
			t.Errorf("%s %s: got %q, want %q", c.engine, c.name, got, c.want)
		}
	}
}

func TestBinaryMarker(t *testing.T) {
	got, err := json.Marshal([]any{Binary("\x89P"), "a"})
	if want := `[{"__binary":true,"base64":"iVA="},"a"]`; err != nil || string(got) != want {
		t.Errorf("got %s, want %s (%v)", got, want, err)
	}
	if err := (Binary{}).MarshalJSONTo(jsontext.NewEncoder(&strings.Builder{})); err != nil {
		t.Error(err)
	}
}

// Answers of App\Services\Widgets\SqlColumnFormats for the same names and numbers.
func TestMeaningOfNames(t *testing.T) {
	const none, some = "", "quantity"
	for _, c := range []struct {
		names                  string
		five, half, year, many string // for 5, 0.5, 2024 and 12000
	}{
		{"id user_id x_uuid ulid guid area_code cpf cnpj cep x_zip postal_x phone2 x_phone", none, none, none, none},
		{"year x_year ano x_mes weekday semestre x_hora periodo ano_mes year_month ano_semana", none, none, none, none},
		{"n orders plano x_cpf codes flat arrival", none, some, none, none},
		{"total valor preço avg_ticket mrr2 salario x_fee tax orçamento", "currency", "currency", none, "currency"},
		// Amounts of a year, and not the year.
		{"receita_ano_anterior total_ano_passado sales_year_ago", "currency", "currency", none, "currency"},
		{"ano_anterior year_to_date", none, some, none, none},
		{"value qty weight media score lat coffee", some, some, none, some},
	} {
		for name := range strings.FieldsSeq(c.names) {
			for value, want := range map[any]string{int64(5): c.five, 0.5: c.half, int64(2024): c.year, int64(12000): c.many} {
				if got := Meaning(name, Number, [][]any{{nil}, {value}}, 0); got != want {
					t.Errorf("%s with %v: got %q, want %q", name, value, got, want)
				}
			}
		}
	}
	for _, c := range []struct {
		name  string
		value any
		want  string
	}{{"conversion_rate", 0.5, "percent"}, {"conversion_rate", 45.5, some}, {"rate", int64(2024), none}, {"taxa", int64(5), some}, {"tax_rate", 0.5, "percent"}, {"total", "x", none}} {
		if got := Meaning(c.name, Number, [][]any{{c.value}}, 0); got != c.want {
			t.Errorf("%s with %v: got %q, want %q", c.name, c.value, got, c.want)
		}
	}
	if got := Meaning("total", String, [][]any{{int64(5)}}, 0); got != none {
		t.Errorf("a text is %q", got)
	}
}

func TestCapCellsCutsBetweenCharacters(t *testing.T) {
	rows := [][]any{{"aé", "é", Binary("\xff\xff\xff"), int64(12345)}}
	if !CapCells(rows, 2) {
		t.Error("nothing was cut")
	}
	if want := [][]any{{"a", "é", Binary("\xff\xff"), int64(12345)}}; !reflect.DeepEqual(rows, want) {
		t.Errorf("got %#v, want %#v", rows, want)
	}
}

func FuzzCells(f *testing.F) {
	for _, seed := range []string{"12", "007", "-1.50", "1e400", "12345678901234567890", "\xff", `\x00`, "t", "é"} {
		f.Add(seed, uint8(3))
	}
	f.Fuzz(func(t *testing.T, value string, size uint8) {
		for engine, kinds := range types {
			for kind := range kinds {
				rows := [][]any{{value}}
				Normalize(engine, []string{kind}, rows)
				switch got := rows[0][0].(type) {
				case int64:
					if got > maxInteger || got < -maxInteger {
						t.Fatalf("%s %s: %q loses digits in the studio", engine, kind, value)
					}
				case float64:
					if math.IsInf(got, 0) || math.IsNaN(got) {
						t.Fatalf("%s %s: %q cannot be written as JSON", engine, kind, value)
					}
				}
				CapCells(rows, int(size))
				if text, ok := rows[0][0].(string); ok && (!utf8.ValidString(text) || len(text) > max(1, int(size))) {
					t.Fatalf("%s %s: %q became %q", engine, kind, value, text)
				}
				if _, err := json.Marshal(rows); err != nil {
					t.Fatalf("%s %s: %q: %v", engine, kind, value, err)
				}
			}
		}
	})
}
