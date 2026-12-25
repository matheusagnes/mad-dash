package sqltext

import (
	"encoding/json/v2"
	"errors"
	"strings"
	"testing"

	"app/engine/failure"
	"app/engine/reference"
)

func text(t *testing.T, data []byte) string {
	t.Helper()
	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		t.Fatal(err)
	}

	return text
}

// code writes a space in the place of what is not code.
func code(pieces []Piece) string {
	var code strings.Builder
	for _, piece := range pieces {
		if piece.Kind == Code {
			code.WriteString(piece.Text)
		} else {
			code.WriteByte(' ')
		}
	}

	return code.String()
}

// Where a text is not read as recorded, and why.
var changed = map[reading]string{
	{"snowflake", "put file:///tmp/x @stage"}:                "two slashes open a comment in Snowflake",
	{"snowflake", "select `delete`, `create` from `orders`"}: "Snowflake has no names in backticks",
}

type reading struct{ engine, sql string }

func TestEveryRecordedText(t *testing.T) {
	reference.Each(t, "SqlGuard.strip", func(t *testing.T, c reference.Case) {
		sql, engine := text(t, c.In["sql"]), text(t, c.In["engine"])
		pieces, err := Split(sql, engine)
		if c.Error != nil {
			refused, ok := errors.AsType[*failure.Error](err)
			if !ok || refused.Message != c.Error.Message {
				t.Errorf("%q: got %v, want %s", sql, err, c.Error.Message)
			}
			return
		}
		if got, want := code(pieces), text(t, c.Out); err != nil || got != want && changed[reading{engine, sql}] == "" {
			t.Errorf("%q on %q:\n got %q\nwant %q (%v)", sql, engine, got, want, err)
		}
	})
}

func TestEveryRecordedLimit(t *testing.T) {
	reference.Each(t, "ResultLimiter.stripTrailingSemicolon", func(t *testing.T, c reference.Case) {
		sql := text(t, c.In["sql"])
		if got, err := TrimSemicolon(sql, ""); err != nil || got != text(t, c.Out) {
			t.Errorf("%q:\n got %q\nwant %s (%v)", sql, got, c.Out, err)
		}
	})
	reference.Each(t, "ResultLimiter.wrap", func(t *testing.T, c reference.Case) {
		sql := text(t, c.In["sql"])
		var limit int
		if err := json.Unmarshal(c.In["limit"], &limit); err != nil {
			t.Fatal(err)
		}
		if got, err := Limited(sql, "", limit); err != nil || got != text(t, c.Out) {
			t.Errorf("%q:\n got %q\nwant %s (%v)", sql, got, c.Out, err)
		}
	})
}

func TestLimitedKeepsTheLimitOutsideOfTheStatement(t *testing.T) {
	for _, c := range []struct{ engine, sql, want string }{
		{"pgsql", "SELECT 1 --a", "SELECT * FROM (SELECT 1 --a\n) AS __md LIMIT 2"},
		{"pgsql", "SELECT ';'; --;", "SELECT * FROM (SELECT ';'\n) AS __md LIMIT 2"},
		{"pgsql", "SELECT 1 AS \";\"", "SELECT * FROM (SELECT 1 AS \";\"\n) AS __md LIMIT 2"},
		{"mysql", "SELECT 1; # ;", "SELECT * FROM (SELECT 1\n) AS __md LIMIT 2"},
		{"sqlsrv", "SELECT 1", "SELECT TOP (2) * FROM (SELECT 1\n) AS __md"},
	} {
		if got, err := Limited(c.sql, c.engine, 0); err != nil || got != c.want {
			t.Errorf("%s: %q:\n got %q\nwant %q (%v)", c.engine, c.sql, got, c.want, err)
		}
	}
	if _, err := Limited("SELECT '", "pgsql", 1); err == nil {
		t.Error("an open string was accepted")
	}
}

// What each database executes, checked with the databases themselves for MySQL,
// PostgreSQL and SQLite, and with their documentation for the others.
func TestEachDatabaseReadsInItsOwnWay(t *testing.T) {
	for _, c := range []struct{ engines, sql, code string }{
		{"mysql bigquery clickhouse snowflake", `a 'b\'c' d`, `a   d`},
		{"pgsql sqlite sqlsrv", `a 'b\' c`, `a   c`},
		{"pgsql", `a E'b\'c' d`, `a E  d`},
		{"pgsql", "a E'b' -- c\n 'd\\'e' f", "a E   \n   f"},
		{"pgsql", `a E'b' "c\" d`, `a E    d`},
		{"pgsql", `a 1e'b\'c' d`, `a 1e  d`},
		{"pgsql", `date'b\' c`, `date  c`},
		{"mysql pgsql sqlite sqlsrv clickhouse snowflake", `a 'b''c' d`, `a   d`},
		{"mysql sqlite clickhouse bigquery", "a `b'c` d", "a   d"},
		{"pgsql sqlsrv snowflake", "a ` b", "a ` b"},
		{"bigquery", `a '''b'c''' d """e"f""" g`, `a   d   g`},
		{"bigquery", `a '' b`, `a   b`},
		{"mysql bigquery clickhouse", "a # b\nc", "a  \nc"},
		{"pgsql", "a # b", "a # b"},
		{"snowflake", "a // b\nc", "a  \nc"},
		{"pgsql sqlite sqlsrv clickhouse bigquery snowflake", "a --b\nc", "a  \nc"},
		{"mysql", "a --1\nc", "a --1\nc"},
		{"mysql", "a --\x01b\nc", "a  \nc"},
		{"mysql pgsql", "a -- b\r\nc /* d */ e", "a  \nc   e"},
		{"sqlite", "a [b]] c", "a  ] c"},
		{"sqlsrv", "a [b]]c] d", "a   d"},
		{"mysql pgsql", "a[1]", "a[1]"},
		{"pgsql", "a $$b$$ c $x$d$$e$x$ f", "a   c   f"},
		{"pgsql", "a$$ b$x$ $1 $2", "a$$ b$x$ $1 $2"},
		{"pgsql", "é$$ b", "é$$ b"},
		{"pgsql", "a $é$b$é$ c", "a   c"},
		{"snowflake", "a $$b$$ $c $d$ e", "a   $c $d$ e"},
		{"mysql", "a$b $c $d", "a$b $c $d"},
		{"bigquery sqlsrv sqlite", "a $b $c$", "a $b $c$"},
		{"clickhouse", "a $ b", "a $ b"},
		{"sqlite", ":a(b,c) @d::e(1) $f x::int", ":a(b,c) @d::e(1) $f x::int"},
	} {
		for engine := range strings.FieldsSeq(c.engines) {
			pieces, err := Split(c.sql, engine)
			if got := code(pieces); err != nil || got != c.code {
				t.Errorf("%s reads %q as %q, want %q (%v)", engine, c.sql, got, c.code, err)
			}
		}
	}
}

func TestRefusedTexts(t *testing.T) {
	for _, c := range []struct{ engines, sql, reason string }{
		{"mysql pgsql bigquery", "a 'b", "unterminated_literal"},
		{"bigquery", "a '''b''", "unterminated_literal"},
		{"mysql", `a 'b\`, "unterminated_literal"},
		{"sqlite sqlsrv", "a [b", "unterminated_literal"},
		{"pgsql snowflake", "a $$b", "unterminated_literal"},
		{"pgsql", "a /* b", "unterminated_comment"},
		{"pgsql mysql sqlite", "a /*! b */", "versioned_comment"},
		{"pgsql mysql", "a /*M! b */", "versioned_comment"},
		{"pgsql mysql sqlsrv", "a /* b /* c */ d */", "ambiguous_comment"},
		{"pgsql mysql", "a /* b /*/ c */", "ambiguous_comment"},
		{"pgsql mysql", "a -- b\rc", "ambiguous_comment"},
		{"mysql clickhouse", "a $$b$$", "ambiguous_literal"},
		{"clickhouse", "a b$c$", "ambiguous_literal"},
		{"clickhouse", "a ‘b’", "ambiguous_literal"},
		{"sqlite", "a $b(')", "ambiguous_literal"},
		{"pgsql", "a \x00", "invalid_text"},
		{"pgsql", "a \xff", "invalid_text"},
	} {
		for engine := range strings.FieldsSeq(c.engines) {
			_, err := Split(c.sql, engine)
			refused, ok := errors.AsType[*failure.Error](err)
			if !ok {
				t.Errorf("%s accepted %q (%v)", engine, c.sql, err)
				continue
			}
			if reason, _ := refused.Details.Get("reason"); reason != c.reason || refused.Code != failure.SQLForbidden {
				t.Errorf("%s refused %q with %v, want %s", engine, c.sql, reason, c.reason)
			}
		}
	}
}

func FuzzSplit(f *testing.F) {
	for _, seed := range []string{
		`SELECT 'a''b', "c", [d] FROM t; -- e`, "E'\\'' $x$ y $x$ /* z */", "'''a''' # b\n//c", "$a(b)::c --\x01",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, sql string) {
		for engine := range dialects {
			for _, dialect := range Dialects(engine) {
				pieces, err := dialect.Split(sql)
				if err != nil {
					continue
				}
				var whole strings.Builder
				for i, piece := range pieces {
					if piece.Text == "" || i > 0 && piece.Kind == Code && pieces[i-1].Kind == Code {
						t.Fatalf("%s: %q has a piece too many: %v", engine, sql, pieces)
					}
					whole.WriteString(piece.Text)
				}
				if whole.String() != sql {
					t.Fatalf("%s: %q became %q", engine, sql, whole.String())
				}
			}

			limited, err := Limited(sql, engine, 10)
			if err != nil {
				continue
			}
			pieces, err := Split(limited, engine)
			if err != nil {
				t.Fatalf("%s: %q cannot be read once limited: %v", engine, sql, err)
			}
			last := pieces[len(pieces)-1]
			if last.Kind != Code || !strings.Contains(last.Text, "\n) AS __md") {
				t.Fatalf("%s: the limit is not code in %q", engine, limited)
			}
		}
	})
}
