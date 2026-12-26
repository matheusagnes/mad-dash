package transport

import (
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"app/engine/failure"
)

func TestAnOldFirebirdRefusesWhatItDoesNotHave(t *testing.T) {
	old := &firebirdServer{version: "2.5.9", old: true}
	for query, want := range map[string]bool{
		"select row_number() over (order by a) from t":      false,
		"select stddev_samp(a) from t":                      false,
		`select "over" (a), 'over (', over from t -- over(`: true,
		"select count(*), sum(a) from t group by b":         true,
	} {
		err := old.supports(query)
		refused, _ := errors.AsType[*failure.Error](err)
		if want != (err == nil) || !want && refused.Code != failure.EngineTooOld {
			t.Errorf("%s: %v", query, err)
		}
	}
}

// create makes an empty database with a character set of its own.
func create(t *testing.T, source Source, charset string) Source {
	t.Helper()
	source.Database = path.Join(path.Dir(source.Database), strings.ToLower(charset)+strconv.FormatInt(time.Now().UnixNano(), 36)+".fdb")
	address := url.URL{
		Scheme: "firebird", User: url.UserPassword(source.Username, source.Password), Host: source.address(3050),
		Path: "/" + strings.TrimPrefix(source.Database, "/"), RawQuery: "charset=" + charset,
	}
	db, err := sql.Open("firebirdsql_createdb", address.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Ping(); err != nil {
		t.Fatal(err)
	}

	return source
}

func TestTheTextsOfOldPrograms(t *testing.T) {
	tried := false
	for name, server := range servers(t) {
		if server.Engine != Firebird {
			continue
		}
		tried = true
		for _, charset := range []string{"WIN1252", "NONE", "UTF8"} {
			t.Run(name+" "+charset, func(t *testing.T) {
				source, pools := create(t, server, charset), open(t, quick)
				writer := source
				if charset != "UTF8" {
					writer.Charset = "WIN1252" // as a program of Windows does
				}
				run(t, pools, writer, "CREATE TABLE people (name VARCHAR(20), loose VARCHAR(20) CHARACTER SET NONE, note BLOB SUB_TYPE TEXT)")
				run(t, pools, writer, "INSERT INTO people VALUES (?, ?, ?)", "João", "João", "São Paulo")
				run(t, pools, writer, "INSERT INTO people VALUES (?, ?, ?)", "Ana", "Ana", nil)

				for _, chosen := range []string{"", writer.Charset} {
					source.Charset, source.ReadOnly = chosen, true
					got := run(t, pools, source, `SELECT name, loose, note, 'é' AS "ação" FROM people WHERE name = ? AND loose = ?`, "João", "João")
					if want := [][]any{{"João", "João", "São Paulo", "é"}}; !reflect.DeepEqual(got.Rows, want) || got.Columns[3].Name != "ação" {
						t.Errorf("with %q it answered %v of %v", chosen, got.Rows, got.Columns)
					}
				}
			})
		}
	}
	if !tried {
		t.Skip("needs MD_TEST_FIREBIRD")
	}
}

func TestTheCharacterSetIsAKnownOne(t *testing.T) {
	_, err := open(t, quick).Run(t.Context(), Source{Engine: Firebird, Host: "127.0.0.1", Port: 1, Charset: "NONE&role=x"}, "SELECT 1 FROM rdb$database")
	if _, entering := errors.AsType[*ConnectError](err); !entering {
		t.Errorf("got %v", err)
	}
}

func TestTheDriverHasNoFileOfAnotherLicense(t *testing.T) {
	modules, err := os.ReadFile("../../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(modules), "\nreplace github.com/nakagami/firebirdsql => ./third_party/firebirdsql\n") {
		t.Error("the driver of Firebird is not our copy, and the original has files that the AGPL does not allow")
	}
	files, err := filepath.Glob("../../third_party/firebirdsql/*.go")
	if err != nil || len(files) < 40 {
		t.Fatal(len(files), err)
	}
	for _, file := range files {
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if words := strings.ToLower(strings.Join(strings.Fields(string(text)), " ")); strings.Contains(words, "public license") {
			t.Errorf("%s is under another license", file)
		}
	}
}
