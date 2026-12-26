package sqltext

import (
	"encoding/json/v2"
	"errors"
	"regexp"
	"slices"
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
		// PHP put every statement inside another one, where MariaDB forgets its order.
		want := strings.Replace(strings.TrimPrefix(text(t, c.Out), "SELECT * FROM ("), "\n) AS __md LIMIT ", "\nLIMIT ", 1)
		if inner, _, _ := strings.Cut(want, "\nLIMIT "); strings.HasSuffix(inner, "LIMIT 15") {
			want = inner // a lower limit of its own
		}
		if got, err := Limited(sql, "", limit); err != nil || got != want {
			t.Errorf("%q:\n got %q\nwant %q (%v)", sql, got, want, err)
		}
	})
}

func TestWhereTheLimitGoes(t *testing.T) {
	const around = "SELECT * FROM (%s\n) AS __md LIMIT 4"
	for _, c := range []struct{ engines, sql, want string }{
		{"mysql pgsql sqlite clickhouse bigquery snowflake", "SELECT 1 -- a", "SELECT 1 -- a\nLIMIT 4"},
		{"mysql pgsql", "SELECT ';'; -- ;", "SELECT ';'\nLIMIT 4"},
		{"mysql", "SELECT 1; # ;", "SELECT 1\nLIMIT 4"},
		{"sqlsrv", "WITH a AS (SELECT 1 AS b) SELECT b FROM a ORDER BY b;", "SET ROWCOUNT 4;\nWITH a AS (SELECT 1 AS b) SELECT b FROM a ORDER BY b"},
		{"mysql pgsql sqlite", "SELECT 1 UNION SELECT 2", "SELECT 1 UNION SELECT 2\nLIMIT 4"},
		{"clickhouse", "SELECT 1 UNION ALL SELECT 2 LIMIT 9", around},
		{"mysql pgsql", "SELECT * FROM (SELECT 1 LIMIT 9) x", "SELECT * FROM (SELECT 1 LIMIT 9) x\nLIMIT 4"},
		{"mysql pgsql", "SELECT sum(a) OVER w FROM t WINDOW w AS (ORDER BY b)", "SELECT sum(a) OVER w FROM t WINDOW w AS (ORDER BY b)\nLIMIT 4"},

		// A column is not a clause.
		{"mysql sqlite", "SELECT a AS `limit`, t.limit FROM t", "SELECT a AS `limit`, t.limit FROM t\nLIMIT 4"},
		{"mysql clickhouse sqlite", "SELECT offset, offset + 1 FROM t ORDER BY offset", "SELECT offset, offset + 1 FROM t ORDER BY offset\nLIMIT 4"},
		{"mysql", "SELECT a FROM t USE INDEX FOR ORDER BY (i)", "SELECT a FROM t USE INDEX FOR ORDER BY (i)\nLIMIT 4"},
		{"bigquery", "SELECT a FROM t FOR SYSTEM_TIME AS OF x, UNNEST(b) WITH OFFSET", "SELECT a FROM t FOR SYSTEM_TIME AS OF x, UNNEST(b) WITH OFFSET\nLIMIT 4"},
		{"clickhouse", "SELECT a FROM t WHERE settings = 1", "SELECT a FROM t WHERE settings = 1\nLIMIT 4"},

		// Its own limit counts when it is the lower one.
		{"mysql pgsql sqlite clickhouse", "SELECT 1 LIMIT 4", "SELECT 1 LIMIT 4"},
		{"mysql pgsql sqlite clickhouse", "SELECT 1 LIMIT 5;", "SELECT 1 LIMIT 4"},
		{"mysql pgsql sqlite clickhouse", "SELECT 1 LIMIT 99999999999999999999 OFFSET 7 -- a", "SELECT 1 LIMIT 4 OFFSET 7 -- a"},
		{"mysql sqlite clickhouse", "SELECT 1 LIMIT 7, 100", "SELECT 1 LIMIT 7, 4"},
		{"pgsql", "SELECT 1 OFFSET 7 LIMIT 100", "SELECT 1 OFFSET 7 LIMIT 4"},
		{"pgsql", "SELECT 1 OFFSET 7", "SELECT 1 OFFSET 7\nLIMIT 4"},
		{"mysql pgsql sqlite clickhouse", "SELECT 1 LIMIT ?", around},
		{"mysql pgsql sqlite clickhouse", "SELECT 1 LIMIT (2 + 3)", around},
		{"pgsql clickhouse", "SELECT 1 LIMIT 5 WITH TIES", around},
		{"clickhouse", "SELECT 1 AS a LIMIT 1 BY a", around},
		{"clickhouse snowflake", "SELECT 1 OFFSET 7", around},
		{"clickhouse snowflake", "SELECT TOP 9 a FROM t", around},
		{"pgsql mysql", "SELECT 1 FETCH FIRST 9 ROWS ONLY", around},

		// These come after it.
		{"pgsql mysql", "SELECT 1 FROM t FOR SHARE", "SELECT 1 FROM t \nLIMIT 4\nFOR SHARE"},
		{"mysql", "SELECT 1 FROM t LIMIT 9 LOCK IN SHARE MODE", "SELECT 1 FROM t LIMIT 4 LOCK IN SHARE MODE"},
		{"mysql", "SELECT 1 FROM t -- a\nLOCK IN SHARE MODE", "SELECT 1 FROM t -- a\n\nLIMIT 4\nLOCK IN SHARE MODE"},
		{"clickhouse", "SELECT 1 SETTINGS max_threads = 1", "SELECT 1 \nLIMIT 4\nSETTINGS max_threads = 1"},
	} {
		want := strings.Replace(c.want, "%s", strings.TrimSuffix(c.sql, ";"), 1)
		for engine := range strings.FieldsSeq(c.engines) {
			if got, err := Limited(c.sql, engine, 3); err != nil || got != want {
				t.Errorf("%s: %q:\n got %q\nwant %q (%v)", engine, c.sql, got, want, err)
			}
		}
	}
	if got, _ := Limited("SELECT 1", "pgsql", 0); got != "SELECT 1\nLIMIT 2" {
		t.Errorf("no limit gave %q", got)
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
			before, err := Split(strings.TrimSpace(sql), engine)
			if err != nil {
				t.Fatal(err)
			}
			after, err := Split(limited, engine)
			if err != nil {
				t.Fatalf("%s: %q cannot be read once limited: %v", engine, sql, err)
			}
			if !slices.Equal(quoted(before), quoted(after)) {
				t.Fatalf("%s: %q does not carry the same as %q", engine, limited, sql)
			}
			if bare, from, rows := RowsAsked(limited); engine == "sybase" {
				if from != 0 || rows < 0 || rows > 11 || strings.TrimSpace(bare) == "" {
					t.Fatalf("%s: %q asks for %d rows after %d", engine, limited, rows, from)
				}

				continue
			}
			if number := regexp.MustCompile(`\b(11|[0-9])\b`); !number.MatchString(code(after)) {
				t.Fatalf("%s: the limit is not code in %q", engine, limited)
			}
		}
	})
}

func quoted(pieces []Piece) []Piece {
	return slices.DeleteFunc(slices.Clone(pieces), func(piece Piece) bool { return piece.Kind != Quoted })
}

func TestTheRowsOfANoteAreNeverMore(t *testing.T) {
	for _, c := range []struct {
		sql              string
		from, rows       int
		wantFrom, wanted int
	}{
		{"SELECT 1", 5, 10, 5, 10},
		{"/*md:rows 0 3*/\nSELECT 1", 0, 10, 0, 3},
		{"/*md:rows 2 8*/\nSELECT 1", 5, 10, 7, 3},
		{"/*md:rows 0 1*/\nSELECT 1", 5, 10, 5, 0},
		{"/*md:rows 0 0*/\nSELECT 1", 0, 10, 0, 0},
		{"/*md:rows -9 9*/\nSELECT 1", 0, 10, 0, 10},
		{"/*md:rows 0 99999999999*/\nSELECT 1", 0, 10, 0, 10},
	} {
		if _, from, rows := RowsAsked(AskRows(c.sql, c.from, c.rows)); from != c.wantFrom || rows != c.wanted {
			t.Errorf("%q from %d for %d asks for %d after %d", c.sql, c.from, c.rows, rows, from)
		}
	}
	if sql, _, rows := RowsAsked("SELECT 1"); sql != "SELECT 1" || rows != -1 {
		t.Errorf("%q wants %d", sql, rows)
	}
}
