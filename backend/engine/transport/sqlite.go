package transport

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

func openSQLite(source Source, settings Settings) (engine, error) {
	// A file that does not exist is an error, not a new database. One that is being
	// written with a journal cannot be opened with mode=ro, so the rules below are what
	// keeps it as it is.
	options := url.Values{"mode": {"rw"}, "_pragma": {"busy_timeout(5000)"}}
	if source.ReadOnly {
		options.Add("_pragma", "query_only(1)")
	}
	file := url.URL{Scheme: "file", Opaque: (&url.URL{Path: source.Database}).EscapedPath(), RawQuery: options.Encode()}
	connector, err := sqlite.NewConnector(file.String())
	if err != nil {
		return nil, err
	}

	opened := openStandard(connector, settings, func(ctx context.Context, connection driver.Conn) (driver.Conn, error) {
		rules, ok := connection.(sqlite.AuthorizerRegisterer)
		if !ok {
			return nil, errors.New("the SQLite driver takes no rules")
		}

		if err := bound(ctx, connection, settings.Size); err != nil {
			return nil, err
		}

		return connection, rules.RegisterAuthorizer(sqliteRules(source.ReadOnly))
	})
	// It reads about them again when one changes, and then the limit is there.
	opened.db.SetConnMaxLifetime(time.Minute)
	opened.versionQuery = "SELECT sqlite_version()"
	opened.value = sqliteValue

	return opened, nil
}

func sqliteValue(kind string, value any) any {
	// The driver turns text into moments by the type of the column. A date with no
	// time in it was written without one.
	if at, ok := value.(time.Time); ok && kind == "DATE" && !at.Equal(at.Truncate(24*time.Hour)) {
		kind = "DATETIME"
	}

	return plain(kind, value)
}

// bound sets the limits through database/sql, the only way that the driver offers.
func bound(ctx context.Context, connection driver.Conn, size Size) error {
	db := sql.OpenDB(only{connection})
	defer db.Close()
	lent, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer lent.Close()
	// The limit of columns is also for the tables that SQLite has not read about yet, and one
	// wider than it would close the whole file. A file that cannot be read fails in the query.
	lent.ExecContext(ctx, "SELECT count(*) FROM sqlite_schema")
	for limit, most := range map[int]int{
		sqlite3.SQLITE_LIMIT_LENGTH:     size.Value,
		sqlite3.SQLITE_LIMIT_COLUMN:     size.Columns,
		sqlite3.SQLITE_LIMIT_SQL_LENGTH: 4 << 20,
	} {
		if most == 0 {
			continue
		}
		if _, err := sqlite.Limit(lent, limit, most); err != nil {
			return err
		}
	}

	return nil
}

// only lends a connection, and leaves it open.
type only struct{ driver.Conn }

func (o only) Connect(context.Context) (driver.Conn, error) { return o, nil }
func (o only) Driver() driver.Driver                        { return nil }
func (o only) Unwrap() driver.Conn                          { return o.Conn }
func (o only) Close() error                                 { return nil }

var sqliteReads = []sqlite.AuthorizerActionCode{sqlite.AuthSelect, sqlite.AuthRead, sqlite.AuthFunction, sqlite.AuthRecursive}

// Settings of the connection are changed with the same command that reads them.
var sqlitePragmas = []string{"table_info", "table_xinfo", "foreign_key_list", "index_list", "index_info"}

// sqliteRules keeps a query inside its file: ATTACH would open any other that this server
// can read.
func sqliteRules(readOnly bool) sqlite.AuthorizerFn {
	return func(action sqlite.AuthorizerActionCode, first, second, _, _ string) sqlite.AuthorizerReturnCode {
		switch {
		case action == sqlite.AuthFunction && strings.EqualFold(second, "load_extension"),
			action == sqlite.AuthAttach, action == sqlite.AuthDetach:
			return sqlite.AuthorizerDeny
		case action == sqlite.AuthPragma:
			if !slices.Contains(sqlitePragmas, strings.ToLower(first)) {
				return sqlite.AuthorizerDeny
			}
		case readOnly && !slices.Contains(sqliteReads, action):
			return sqlite.AuthorizerDeny
		}

		return sqlite.AuthorizerOK
	}
}
