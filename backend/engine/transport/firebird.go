package transport

import (
	"cmp"
	"context"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/nakagami/firebirdsql"
	"golang.org/x/text/encoding/charmap"

	"app/engine/failure"
	"app/engine/params"
	"app/engine/sqltext"
)

const (
	unicodeCharset = "UTF8"
	windowsCharset = "WIN1252"
)

// firebirdDeadlock is how it refuses the second of two changes to its own tables.
const firebirdDeadlock = 335544451 // isc_update_conflict

// FirebirdCharsets are the ones that a source can say its texts are in.
var FirebirdCharsets = []string{unicodeCharset, windowsCharset, "ISO8859_1"}

// firebird only knows how to talk to a server after asking which one it is.
type firebird struct {
	charset string // empty until the server is asked
	open    func(charset string) (*standard, error)

	mu    sync.Mutex
	known *firebirdServer
}

type firebirdServer struct {
	*standard
	version string
	// old: before version 3 there are no windows, booleans nor statistics.
	old bool
}

func openFirebird(source Source, settings Settings) (engine, error) {
	// It is a path in the server or an alias of one, and after C: a colon is of another server.
	path := strings.TrimPrefix(source.Database, "/")
	if strings.Contains(path[min(2, len(path)):], ":") || strings.HasPrefix(path, "/") {
		return nil, &ConnectError{errors.New("the database is not a path in the server")}
	}
	if source.Charset != "" && !slices.Contains(FirebirdCharsets, source.Charset) {
		return nil, &ConnectError{errors.New("the character set is not a known one")}
	}

	return &firebird{charset: source.Charset, open: func(charset string) (*standard, error) {
		address := url.URL{
			Scheme: "firebird", User: url.UserPassword(source.Username, source.Password), Host: source.address(3050), Path: "/" + path,
			RawQuery: url.Values{"charset": {charset}, "timezone": {"UTC"}, "role": {source.Role}}.Encode(),
		}
		connector, err := firebirdsql.NewConnector(address.String(), firebirdsql.WithDialer(firebirdsql.DialFunc(settings.Dial)))
		if err != nil {
			// The message of the driver may repeat the address, password included.
			return nil, errors.New("transport: the address of the Firebird server is not valid")
		}

		opened := openStandard(connector, settings, nil)
		opened.kinds = map[string]string{
			"TEXT": "CHAR", "VARYING": "VARCHAR", "SHORT": "SMALLINT", "LONG": "INTEGER", "INT64": "BIGINT", "DOUBLE": "DOUBLE PRECISION",
			"TIMESTAMP WITH TIMEZONE": "TIMESTAMP WITH TIME ZONE", "TIME WITH TIMEZONE": "TIME WITH TIME ZONE",
		}
		opened.value = firebirdValue
		if source.ReadOnly {
			opened.undo, opened.transaction.ReadOnly = true, true
		} else {
			opened.commits = true
			opened.early = func(err error) bool {
				refused, ok := errors.AsType[*firebirdsql.FbError](err)

				return ok && slices.Contains(refused.GDSCodes, firebirdDeadlock)
			}
		}

		return opened, nil
	}}, nil
}

// server asks which version it is and what its texts are in, and talks to it in the same. A
// database without a character set has the bytes that the programs of Windows wrote.
func (f *firebird) server(ctx context.Context) (*firebirdServer, error) {
	f.mu.Lock()
	known := f.known
	f.mu.Unlock()
	if known != nil {
		return known, nil
	}

	first, err := f.open(cmp.Or(f.charset, unicodeCharset))
	if err != nil {
		return nil, err
	}
	found, err := first.run(ctx, `SELECT rdb$get_context('SYSTEM', 'ENGINE_VERSION'), TRIM(rdb$character_set_name) FROM rdb$database`, nil, 0, nil)
	if err != nil {
		first.close()

		return nil, err
	}
	version, _ := found.Rows[0][0].(string)
	major, _, _ := strings.Cut(version, ".")
	number, _ := strconv.Atoi(major)
	server := &firebirdServer{first, version, number < 3}
	if written, _ := found.Rows[0][1].(string); f.charset == "" {
		// Columns without a character set have bytes of the same programs as the rest, and are
		// only compared with a text in those bytes.
		charset := unicodeCharset
		switch {
		case slices.Contains([]string{"", "NONE", "ASCII", "OCTETS"}, written):
			charset = windowsCharset
		case slices.Contains(FirebirdCharsets, written):
			charset = written
		}
		if charset != unicodeCharset {
			first.close()
			if server.standard, err = f.open(charset); err != nil {
				return nil, err
			}
		}
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	if f.known != nil { // somebody asked at the same time
		server.standard.close()

		return f.known, nil
	}
	f.known = server

	return server, nil
}

func (f *firebird) run(ctx context.Context, query string, args []any, rows int, to *sink) (*Result, error) {
	server, err := f.server(ctx)
	if err != nil {
		return nil, err
	}
	if server.old {
		if err := server.supports(query); err != nil {
			return nil, err
		}
		args = slices.Clone(args)
		for i, arg := range args {
			if truth, ok := arg.(bool); ok {
				args[i] = int64(0)
				if truth {
					args[i] = int64(1)
				}
			}
		}
	}
	if query, err = params.Firebird(query, args); err != nil {
		return nil, err
	}

	return server.standard.run(ctx, query, args, rows, to)
}

var firebirdNews = []string{
	"over", "stddev_samp", "stddev_pop", "var_samp", "var_pop", "corr", "covar_samp", "covar_pop",
}

// calls tells whether a query has one of these words with a parenthesis after it.
func calls(query, engine string, words ...string) (bool, error) {
	tokens, err := sqltext.Dialects(engine)[0].Tokens(query)
	if err != nil {
		return false, err
	}
	for i := range len(tokens) - 1 {
		if word := tokens[i]; word.Kind == sqltext.Word && tokens[i+1].Is("(") && slices.Contains(words, word.Lower) {
			return true, nil
		}
	}

	return false, nil
}

// supports refuses what an old server would only call a syntax error.
func (s *firebirdServer) supports(query string) error {
	new, err := calls(query, Firebird, firebirdNews...)
	if new {
		return failure.New(failure.EngineTooOld,
			"This calculation needs Firebird 3 or later, and the server has version "+s.version+".",
			failure.Details("engine", Firebird, "version", s.version, "needs", "3.0"))
	}

	return err
}

func (f *firebird) version(ctx context.Context) (string, error) {
	server, err := f.server(ctx)
	if err != nil {
		return "", err
	}
	// The one of a connection that is lost by now does not say that the server is there.
	_, err = server.standard.run(ctx, "SELECT 1 FROM rdb$database", nil, 0, nil)

	return server.version, err
}

func (f *firebird) close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.known != nil {
		f.known.standard.close()
	}
}

// firebirdValue reads a column without a character set in a database that has one: the server
// does not change its bytes, which are the ones of Windows when they are not Unicode.
func firebirdValue(kind string, value any) any {
	if text, ok := value.(string); ok && !utf8.ValidString(text) {
		if read, err := charmap.Windows1252.NewDecoder().String(text); err == nil {
			return read
		}
	}

	return plain(kind, value)
}
