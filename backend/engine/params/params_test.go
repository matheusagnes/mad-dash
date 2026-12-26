package params

import (
	"database/sql"
	"encoding/json/v2"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"app/engine/failure"
	"app/engine/ordered"
	"app/engine/reference"
	"app/engine/sqltext"
)

func text(t *testing.T, c reference.Case, name string) string {
	t.Helper()
	var text string
	if err := json.Unmarshal(c.In[name], &text); err != nil {
		t.Fatal(err)
	}

	return text
}

func decode(t *testing.T, data []byte) any {
	t.Helper()
	value, err := ordered.Decode(data)
	if err != nil {
		t.Fatal(err)
	}

	return value
}

func equal(t *testing.T, sql string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%q:\n got %#v\nwant %#v", sql, got, want)
	}
}

func TestEveryRecordedBinding(t *testing.T) {
	reference.Each(t, "NamedParamBinder.bind", func(t *testing.T, c reference.Case) {
		sql := text(t, c, "sql")
		bound, bindings, err := Bind(sql, text(t, c, "engine"), maps.Collect(ordered.Entries(decode(t, c.In["values"]))))
		if err != nil {
			t.Fatal(err)
		}
		equal(t, sql, []any{bound, bindings}, decode(t, c.Out))
	})
	reference.Each(t, "NamedParamBinder.placeholders", func(t *testing.T, c reference.Case) {
		sql := text(t, c, "sql")
		names, err := Placeholders(sql, text(t, c, "engine"))
		if err != nil {
			t.Fatal(err)
		}
		want := []string{}
		if err := json.Unmarshal(c.Out, &want); err != nil {
			t.Fatal(err)
		}
		equal(t, sql, names, want)
	})
}

func TestEveryRecordedClickHouseStatement(t *testing.T) {
	reference.Each(t, "NamedParamBinder.toClickHouse", func(t *testing.T, c reference.Case) {
		query := text(t, c, "sql")
		var positional []any
		named := map[string]any{}
		for key, value := range ordered.Entries(decode(t, c.In["params"])) {
			if key >= "0" && key <= "9" {
				positional = append(positional, value)
			} else {
				named[key] = value
			}
		}
		native, args, err := ClickHouse(query, positional, named)
		if err != nil {
			t.Fatal(err)
		}
		want := decode(t, c.Out).([]any)
		equal(t, query, native, want[0])
		values := map[string]any{}
		for _, arg := range args {
			values[arg.(sql.NamedArg).Name] = arg.(sql.NamedArg).Value
		}
		equal(t, query, values, maps.Collect(ordered.Entries(want[1])))
	})
	for i, function := range []string{"NamedParamBinder.clickHouseType", "NamedParamBinder.clickHouseValue"} {
		reference.Each(t, function, func(t *testing.T, c reference.Case) {
			value := decode(t, c.In["value"])
			kind, encoded, err := clickHouseValue(value)
			if err != nil {
				t.Fatal(err)
			}
			equal(t, string(c.In["value"]), []any{kind, encoded}[i], decode(t, c.Out))
		})
	}
}

func TestClickHouseReadsBackTheTextThatWasSent(t *testing.T) {
	_, args, err := ClickHouse("SELECT :b, ?, ?, ?, :b", []any{"C:\\new\tfile\n", `\N`, false}, map[string]any{"b": 1.5})
	want := []any{sql.Named("b", "1.5"), sql.Named("md_p0", `C:\\new\tfile\n`), sql.Named("md_p1", `\\N`), sql.Named("md_p2", "0")}
	if err != nil || !reflect.DeepEqual(args, want) {
		t.Errorf("got %v, want %v (%v)", args, want, err)
	}
	if _, _, err := ClickHouse("SELECT ?", []any{[]any{1}}, nil); err == nil {
		t.Error("a list was accepted")
	}
	for _, values := range [][]any{nil, {1, 2}} {
		if _, _, err := ClickHouse("SELECT ?", values, nil); err == nil {
			t.Errorf("%d values were accepted for one marker", len(values))
		}
	}
	if _, _, err := ClickHouse("SELECT 'a", nil, nil); err == nil {
		t.Error("an open string was accepted")
	}
}

func TestNames(t *testing.T) {
	for _, c := range []struct{ engine, sql, want string }{
		{"pgsql", "SELECT a::int, b[1:n], c[:lo] FROM t WHERE d=:d::date", "SELECT a::int, b[1:n], c[?] FROM t WHERE d=?::date"},
		{"snowflake", `SELECT "src":city, f(x):y, z:w FROM t WHERE a = :a`, `SELECT "src":city, f(x):y, z:w FROM t WHERE a = ?`},
		{"pgsql", "SELECT $x$:a$x$, E'\\':b' -- :c\n, :d", "SELECT $x$:a$x$, E'\\':b' -- :c\n, ?"},
		{"pgsql", "SELECT a??:b??|c", "SELECT a?? ? ??|c"},
		{"sqlite", "SELECT :a1, :_b, : c, :1", "SELECT ?, ?, : c, :1"},
	} {
		if got, _, err := Bind(c.sql, c.engine, nil); err != nil || got != c.want {
			t.Errorf("%s: %q:\n got %q\nwant %q (%v)", c.engine, c.sql, got, c.want, err)
		}
	}
}

func TestANameThatIsPartOfWhatFollowsIsRefused(t *testing.T) {
	for _, sql := range []string{"SELECT :a$$ x $$", "SELECT :e'a'", "SELECT :aé", "SELECT :a:b"} {
		if bound, _, err := Bind(sql, "pgsql", nil); err == nil {
			t.Errorf("%q was bound as %q", sql, bound)
		}
	}
}

func TestNativeMarkers(t *testing.T) {
	for _, c := range []struct {
		engine, sql string
		arguments   int
		want        string
	}{
		{"pgsql", "a = ? AND b IN (?,?)", 3, "a = $1 AND b IN ($2,$3)"},
		{"pgsql", `? '?' "?" $$?$$ $x$?$x$ /*?*/ ? --?`, 2, `$1 '?' "?" $$?$$ $x$?$x$ /*?*/ $2 --?`},
		{"pgsql", "a ?? ? AND a ??| ? AND a ??& ?", 3, "a ? $1 AND a ?| $2 AND a ?& $3"},
		{"pgsql", "LIMIT?OFFSET?", 2, "LIMIT $1 OFFSET $2"},
		{"pgsql", "$?1", 1, "$ $1 1"},
		{"oracle", `"?" = ? AND b = ?`, 2, `"?" = :1 AND b = :2`},
		{"spark", `a = ? AND "it's ?" = ?`, 2, `a = :md_p1 AND "it's ?" = :md_p2`},
		{"sqlsrv", "[?] = ? AND @? = ?", 3, "[?] = @p1 AND @ @p2 = @p3"},
		{"mysql", "a = ? AND b = '?' # ?\n AND c = ?", 2, "a = ? AND b = '?' # ?\n AND c = ?"},
		{"sqlite", "a = ?5", 1, "a = ? 5"},
	} {
		if got, err := Native(c.sql, c.engine, c.arguments); err != nil || got != c.want {
			t.Errorf("%s: %q:\n got %q\nwant %q (%v)", c.engine, c.sql, got, c.want, err)
		}
		if _, err := Native(c.sql, c.engine, c.arguments+1); err == nil {
			t.Errorf("%s: %q accepted one value too many", c.engine, c.sql)
		}
	}
	if _, err := Native("a = ?", "clickhouse", 1); err == nil {
		t.Error("ClickHouse has no plain markers")
	}
	if _, err := Native("'", "pgsql", 0); err == nil {
		t.Error("an open string was accepted")
	}
}

var engines = []string{"mysql", "pgsql", "sqlite", "sqlsrv", "bigquery", "snowflake", "oracle", "spark"}

func FuzzEveryNameBecomesOneMarker(f *testing.F) {
	for _, seed := range []string{
		"SELECT :a, ':b', \":c\" FROM t -- :d\nWHERE x::int = :a", "$$:a$$ :b $x$ :c $x$", "a??|:b", "[:a] :b", "$:a$", "?:a?:b",
	} {
		for engine := range engines {
			f.Add(seed, engine)
		}
	}
	f.Fuzz(func(t *testing.T, sql string, n int) {
		engine := engines[uint(n)%uint(len(engines))]
		bound, bindings, err := Bind(sql, engine, nil)
		if err != nil {
			return
		}
		names, err := Placeholders(sql, engine)
		if err != nil || len(names) > len(bindings) || len(names) == 0 != (len(bindings) == 0) {
			t.Fatalf("%q: %d names, %d bindings (%v)", sql, len(names), len(bindings), err)
		}
		if again, _, err := Bind(bound, engine, nil); err != nil || again != bound {
			t.Fatalf("%q still has names in %q (%v)", sql, bound, err)
		}
		pieces, err := sqltext.Split(sql, engine)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(code(pieces), "?") {
			return
		}

		native, err := Native(bound, engine, len(bindings))
		if err != nil {
			t.Fatalf("%q, bound as %q: %v", sql, bound, err)
		}
		for _, text := range []string{bound, native} {
			rewritten, err := sqltext.Split(text, engine)
			if err != nil {
				t.Fatalf("%q cannot be read as %q: %v", sql, text, err)
			}
			if !slices.Equal(carried(pieces), carried(rewritten)) {
				t.Fatalf("%q does not carry the same as %q", sql, text)
			}
		}
	})
}

func FuzzClickHouse(f *testing.F) {
	f.Add("SELECT ?, :a, '?' FROM t -- ?", "x\\\t")
	f.Fuzz(func(t *testing.T, query, value string) {
		native, args, err := ClickHouse(query, []any{value}, map[string]any{"a": value})
		if err != nil {
			return
		}
		for _, arg := range args {
			named := arg.(sql.NamedArg)
			if !strings.Contains(native, "{"+named.Name+":") || strings.ContainsAny(named.Value.(string), "\t\n\x00") {
				t.Fatalf("%q: %q with %v", query, native, args)
			}
		}
	})
}

func code(pieces []sqltext.Piece) string {
	var code strings.Builder
	for _, piece := range pieces {
		if piece.Kind == sqltext.Code {
			code.WriteString(piece.Text)
		}
	}

	return code.String()
}

func carried(pieces []sqltext.Piece) []sqltext.Piece {
	return slices.DeleteFunc(slices.Clone(pieces), func(piece sqltext.Piece) bool { return piece.Kind == sqltext.Code })
}

func TestTheMarkersOfFirebird(t *testing.T) {
	got, err := Firebird("select ? from t where a = ? and b in (?, ?) and c = '?' and d = ?", []any{nil, "ação", int64(1), 1.5, true})
	want := "select cast(? as varchar(1)) from t where a = cast(? as varchar(4)) and b in (cast(? as bigint), cast(? as double precision)) and c = '?' and d = cast(? as boolean)"
	if got != want || err != nil {
		t.Errorf("got %s, %v\nwant %s", got, err, want)
	}
	if _, err := Firebird("select ?", nil); err == nil {
		t.Error("a marker without a value was accepted")
	}
	if _, err := Firebird("select ?", []any{strings.Repeat("ã", 8191)}); err != nil {
		t.Error(err)
	}
	_, err = Firebird("select ?", []any{strings.Repeat("ã", 8192)})
	if refused, ok := errors.AsType[*failure.Error](err); !ok || refused.Code != failure.InvalidParams {
		t.Errorf("a text that does not fit gave %v", err)
	}
}
