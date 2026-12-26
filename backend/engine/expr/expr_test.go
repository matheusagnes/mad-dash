package expr

import (
	"encoding/json/v2"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"app/engine/failure"
	"app/engine/ordered"
	"app/engine/reference"
)

func TestParseEveryRecordedExpression(t *testing.T) {
	reference.Each(t, "ExpressionParser.parse", func(t *testing.T, c reference.Case) {
		var source string
		if err := json.Unmarshal(c.In["expression"], &source); err != nil {
			t.Fatal(err)
		}
		node, err := Parse(source)

		if c.Error != nil {
			var refused *failure.Error
			if !errors.As(err, &refused) {
				t.Fatalf("%q: got %v, want %q", source, err, c.Error.Message)
			}
			refused.Details = failure.Details("line", first(refused.Details.Get("line")), "col", first(refused.Details.Get("col")), "token", first(refused.Details.Get("token")))
			details, _ := json.Marshal(refused.Details)
			// There are more units now.
			refused.Message = strings.Replace(refused.Message, ", second, week, weekday.", ", second.", 1)
			if refused.Code != c.Error.Code || refused.Status != c.Error.Status ||
				refused.Message != c.Error.Message || string(details) != string(c.Error.Details) {
				t.Errorf("%q: got %v %s, want %v", source, refused, details, c.Error)
			}

			return
		}
		if err != nil {
			t.Fatalf("%q: %v", source, err)
		}
		want, err := ordered.Decode(c.Out)
		if err != nil {
			t.Fatal(err)
		}
		if got := recorded(node); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %v, want %v", source, got, want)
		}
	})
}

// recorded writes a tree in the form of the recording.
func recorded(node Node) any {
	out := &ordered.Map{}
	set := func(kind string, pairs ...any) *ordered.Map {
		out.Set("$node", kind)
		out.Set("line", int64(node.At().Line))
		out.Set("col", int64(node.At().Col))
		for i := 0; i < len(pairs); i += 2 {
			out.Set(pairs[i].(string), pairs[i+1])
		}

		return out
	}
	list := func(nodes []Node) []any {
		items := []any{}
		for _, node := range nodes {
			items = append(items, recorded(node))
		}

		return items
	}

	switch node := node.(type) {
	case nil:
		return nil
	case *Number:
		return set("NumberLit", "value", node.Value)
	case *Text:
		return set("StringLit", "value", node.Value)
	case *Bool:
		return set("BoolLit", "value", node.Value)
	case *Null:
		return set("NullLit")
	case *Field:
		return set("FieldRef", "name", node.Name)
	case *Unary:
		return set("UnaryOp", "op", node.Op, "operand", recorded(node.Operand))
	case *Binary:
		return set("BinaryOp", "op", node.Op, "left", recorded(node.Left), "right", recorded(node.Right))
	case *IsNull:
		return set("IsNullOp", "expr", recorded(node.Operand), "negated", node.Negated)
	case *In:
		return set("InListOp", "expr", recorded(node.Operand), "items", list(node.Items), "negated", node.Negated)
	case *Like:
		return set("LikeMatch", "expr", recorded(node.Operand), "pattern", recorded(node.Pattern), "negated", node.Negated)
	case *Case:
		whens := []any{}
		for _, when := range node.Whens {
			whens = append(whens, []any{recorded(when.Condition), recorded(when.Result)})
		}

		return set("CaseExpr", "whens", whens, "else", recorded(node.Else))
	case *Cast:
		return set("CastExpr", "expr", recorded(node.Operand), "type", node.Type)
	case *Extract:
		return set("ExtractExpr", "unit", node.Unit, "expr", recorded(node.Operand))
	case *DateDiff:
		return set("DateDiffExpr", "unit", node.Unit, "a", recorded(node.End), "b", recorded(node.Start))
	case *Call:
		return set("FuncCall", "name", node.Name, "args", list(node.Args))
	}
	panic("a node without a recorded form")
}

func TestWhatTheRecordingDoesNotCover(t *testing.T) {
	for source, want := range map[string]string{
		"a like":                       "Unexpected end of expression.",
		"a not like )":                 "Unexpected token ')'.",
		"a is 1":                       "Expected 'null', found '1'.",
		"a in 1":                       "Expected '(', found '1'.",
		"a in (1":                      "Expected ')', found end of expression.",
		"a in (*":                      "Unexpected token '*'.",
		"a = ":                         "Unexpected end of expression.",
		"- ":                           "Unexpected end of expression.",
		"not":                          "Unexpected end of expression.",
		"( )":                          "Unexpected token ')'.",
		"case when":                    "Unexpected end of expression.",
		"case when a else":             "Expected 'then', found 'else'.",
		"case when a then":             "Unexpected end of expression.",
		"case when a then b else":      "Unexpected end of expression.",
		"cast(":                        "Unexpected end of expression.",
		"cast(a number)":               "Expected 'as', found 'number'.",
		"cast(a as date":               "Expected ')', found end of expression.",
		"extract(year a)":              "Expected ',', found 'a'.",
		"extract(year, )":              "Unexpected token ')'.",
		"extract(year, a, b)":          "Expected ')', found ','.",
		"date_diff(day a)":             "Expected ',', found 'a'.",
		"date_diff(day, )":             "Unexpected token ')'.",
		"date_diff(day, a)":            "Expected ',', found ')'.",
		"date_diff(day, a, )":          "Unexpected token ')'.",
		"date_diff(day, a, b, c)":      "Expected ')', found ','.",
		"date_add(hour, 1, a)":         "date_add unit must be one of: day, week, month, quarter, year.",
		"date_add(day, 1)":             "Expected ',', found ')'.",
		"date_trunc(week)":             "Expected ',', found ')'.",
		"today(a)":                     "Function 'today' expects exactly 0 argument(s), got 1.",
		"sqrt()":                       "Function 'sqrt' expects exactly 1 argument(s), got 0.",
		"greatest(a)":                  "Function 'greatest' expects between 2 and 8 argument(s), got 1.",
		"median(a)":                    "Aggregate function 'median' is not allowed in expressions; define a metric with this aggregation instead.",
		"lower(":                       "Unexpected end of expression.",
		"1.":                           "Malformed number.",
		"1.a":                          "Malformed number.",
		"1" + strings.Repeat("0", 309): "Number is too large.",
		"'a\nb'":                       "Unterminated string literal.",
		"a ! b":                        "Unexpected character '!'.",
		"a -- b\x00":                   "Unexpected character '\x00'.",
		"/* a */":                      "Unexpected token '/'.",
		"ação":                         "Unexpected character 'ç'.",
		"a\xff":                        "Unexpected character '\ufffd'.",
		strings.Repeat("é", 2001):      "Expression is too long (2001 chars, max 2000).",
		strings.Repeat("not ", 12):     "Expression is too deeply nested (max depth 12).",
		strings.Repeat("-", 13) + "1":  "Expression is too deeply nested (max depth 12).",
	} {
		_, err := Parse(source)
		var refused *failure.Error
		if !errors.As(err, &refused) || refused.Message != want {
			t.Errorf("%q: got %v, want %q", source, err, want)
		}
	}
}

func TestPositionsCountCharactersNotBytes(t *testing.T) {
	_, err := Parse("a = 'São' ;")
	var refused *failure.Error
	if !errors.As(err, &refused) {
		t.Fatal(err)
	}
	if col, _ := refused.Details.Get("col"); col != 11 {
		t.Errorf("got column %v, want 11", col)
	}
	_, err = Parse("'São' = a or\n  dateadd(a) = 1")
	if !errors.As(err, &refused) || refused.Message != "Unknown function 'dateadd'." {
		t.Fatal(err)
	}
	line, _ := refused.Details.Get("line")
	if col, _ := refused.Details.Get("col"); line != 2 || col != 3 {
		t.Errorf("an unknown function at line %v, column %v, want 2 and 3", line, col)
	}
}

func TestNumberLargerThanAnInteger(t *testing.T) {
	node, err := Parse("99999999999999999999")
	if err != nil || node.(*Number).Value != 1e20 {
		t.Errorf("got %v, %v", node, err)
	}
}

func TestFieldsOfAnExpression(t *testing.T) {
	node, err := Parse(`case when a in (b, 1) and not c like d then cast(e as text) else -f end
		+ extract(day, g) + date_diff(day, h, i) + round(j, 2) + case when k is null then a end`)
	if err != nil {
		t.Fatal(err)
	}
	if got := Fields(node); !slices.Equal(got, strings.Split("abcdefghijk", "")) {
		t.Errorf("got %v", got)
	}
}

func FuzzParse(f *testing.F) {
	for _, source := range []string{
		"round(total / nullif(items, 0), 2)", "case when a in (1, 'x''y') then b else null end",
		"not a not like '%' or b is not null", "date_diff(day, a, cast(b as date))", "((((((((((((1))))))))))))", "'é\x00\xff",
		"sum(cast(a as number)) / count(*)", "max(date_trunc(month, a))", "99999999999999999999999 * 1e3 - 0.0000001",
		"total(sum(case when a in (-1, 9223372036854775808) then 1 end)) / nullif(count_distinct(b), 0)",
	} {
		f.Add(source)
	}
	f.Fuzz(func(t *testing.T, source string) {
		for _, kind := range []Kind{OfMetric, OfSummary} {
			if _, err := ParseAs(source, kind); err == nil {
				sameWhenWritten(t, source, kind)
			}
		}
		node, err := Parse(source)
		if err != nil {
			var refused *failure.Error
			if !errors.As(err, &refused) || refused.Details.Len() < 4 {
				t.Fatalf("%q: %#v", source, err)
			}

			return
		}
		if len(Fields(node)) > maxNodes {
			t.Fatalf("%q has too many nodes", source)
		}
		sameWhenWritten(t, source, OfField)
	})
}

func first(value any, _ bool) any { return value }

// sameWhenWritten checks that an expression reads the same after it is written again, and that
// writing it once more changes nothing.
func sameWhenWritten(t *testing.T, source string, kind Kind) string {
	t.Helper()
	node, err := ParseAs(source, kind)
	if err != nil {
		t.Fatalf("%q: %v", source, err)
	}
	out := Format(source, kind)
	again, err := ParseAs(out, kind)
	if err != nil {
		t.Fatalf("%q became %q: %v", source, out, err)
	}
	if !reflect.DeepEqual(unplaced(node), unplaced(again)) {
		t.Fatalf("%q became %q, which is another", source, out)
	}
	if twice := Format(out, kind); twice != out {
		t.Fatalf("%q became %q, and then %q", source, out, twice)
	}

	return out
}

// unplaced describes a tree without where each part was.
func unplaced(node Node) any {
	value := reflect.ValueOf(node).Elem()
	parts := []any{value.Type().Name()}
	for i := range value.NumField() {
		switch name := value.Type().Field(i).Name; name {
		case "Pos", "Operand", "Left", "Right", "Items", "Whens", "Else", "Pattern", "End", "Start", "Count", "Args":
		default:
			parts = append(parts, value.Field(i).Interface())
		}
	}
	for _, child := range Children(node) {
		parts = append(parts, unplaced(child))
	}

	return parts
}

func TestAnExpressionIsWrittenAgain(t *testing.T) {
	for source, want := range map[string]string{
		"a+b*c":                         "a + b * c",
		"(a+b)*c":                       "(a + b) * c",
		"a-(b-c)":                       "a - (b - c)",
		"(a-b)-c":                       "a - b - c",
		"((a))":                         "a",
		"-(a+1)":                        "-(a + 1)",
		"- -1":                          "- -1",
		"NOT(a=1 OR b)AND c!='it''s'":   "not (a = 1 or b) and c <> 'it''s'",
		"(a=b)=c":                       "(a = b) = c",
		"Round( a/b , 2 )":              "round(a / b, 2)",
		"1.50+2.0+99999999999999999999": "1.5 + 2.0 + 100000000000000000000.0",
		"a not in(1,2)and b is  not null or c like 'x%'": "a not in (1, 2) and b is not null or c like 'x%'",
		"date_diff(DAY,today(),date_add(week,-1,d))":     "date_diff(day, today(), date_add(week, -1, d))",
		"case when a>0 then 1 else 2 end":                "case when a > 0 then 1 else 2 end",
		"case when total > 1000 then 'a large order' when total > 100 then 'a common order' else 'a small order' end": "case\n" +
			"  when total > 1000 then 'a large order'\n  when total > 100 then 'a common order'\n  else 'a small order'\nend",
	} {
		if got := sameWhenWritten(t, source, OfField); got != want {
			t.Errorf("%q: got\n%s\nwant\n%s", source, got, want)
		}
	}
	if got := sameWhenWritten(t, "SUM( a )/count()+Count(*)-total(avg(b*2))+revenue", OfSummary); got != "sum(a) / count(*) + count(*) - total(avg(b * 2)) + revenue" {
		t.Error(got)
	}
	if got := Format("a +", OfField); got != "a +" {
		t.Errorf("what cannot be read became %q", got)
	}
}

func TestOnlyAMetricOfAQuestionSummarizes(t *testing.T) {
	for _, source := range []string{"sum(a)", "count(*)", "count_distinct(a)"} {
		if _, err := Parse(source); err == nil {
			t.Errorf("a field takes %s", source)
		}
		if _, err := ParseMetric(source); err == nil {
			t.Errorf("a metric of a model takes %s", source)
		}
	}
	for source, reason := range map[string]string{
		"sum(sum(a))": "aggregate", "sum()": "token", "sum(*)": "token", "sum(a, b)": "expected", "string_agg(a)": "aggregate",
		"lower(sum(a))": "needs_number", "case when sum(a) then 1 end": "needs_condition", "sum(total(a))": "aggregate",
	} {
		_, err := ParseSummary(source)
		var refused *failure.Error
		if !errors.As(err, &refused) || first(refused.Details.Get("reason")) != reason {
			t.Errorf("%s: %v, want %s", source, err, reason)
		}
	}
	node, err := ParseSummary("round(sum(case when lower(a) = 'x' then b end) / nullif(count(*), 0), 2)")
	if err != nil || len(Aggregates(node)) != 2 {
		t.Error(node, err)
	}
}

func TestTheTypeOfAnExpression(t *testing.T) {
	types := map[string]string{"n": "number", "s": "string", "d": "date"}
	for source, want := range map[string]string{
		"n + 1": "number", "-n": "number", "n > 1 and s = 'x'": "boolean", "not true": "boolean", "s": "string", "x": "",
		"concat(s, 'a')": "string", "cast(n as text)": "string", "cast(s as date)": "date", "date_add(day, n, d)": "date",
		"coalesce(null, d)": "date", "case when true then null else s end": "string", "greatest(d, today())": "date", "length(s)": "number",
		"s in ('a')": "boolean", "s like 'a'": "boolean", "s is null": "boolean", "extract(month, d)": "number", "null": "",
	} {
		node, err := Parse(source)
		if err != nil {
			t.Fatal(err)
		}
		if got := TypeOf(node, func(name string) string { return types[name] }); got != want {
			t.Errorf("%s: %q, want %q", source, got, want)
		}
	}
	for source, want := range map[string]string{"max(d)": "date", "min(n)": "number", "avg(n)": "number", "count(d)": "number", "max(date_trunc(month, d))": "date"} {
		node, err := ParseSummary(source)
		if err != nil {
			t.Fatal(err)
		}
		if got := TypeOf(node, func(name string) string { return types[name] }); got != want {
			t.Errorf("%s: %q, want %q", source, got, want)
		}
	}
}
