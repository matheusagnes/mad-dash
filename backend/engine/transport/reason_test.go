package transport

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestWhyAQueryFailed(t *testing.T) {
	each(t, func(t *testing.T, source Source) {
		settings := quick
		settings.Statement = 300 * time.Millisecond
		pools, slowly := open(t, quick), open(t, settings)
		name := table(t, pools, source, "id INTEGER")
		source.ReadOnly = true
		insert := PermissionDenied
		if source.Engine == SQLServer {
			insert = "" // it is undone, not refused
		}
		missing := Reason("")
		if source.Engine == Oracle {
			missing = PermissionDenied // it does not say which of the two it is
		}
		wrong := "SELECT id FROM FROM " + name
		if source.Engine == Spark {
			wrong = "SELECT id FROM " + name + " GROUP id" // the other one gives the name "FROM" to the column
		}
		for query, want := range map[string]Reason{
			"SELECT totl FROM " + name:              UnknownColumn,
			wrong:                                   SyntaxError,
			"INSERT INTO " + name + " VALUES (1)":   insert,
			"SELECT id FROM there_is_no_such_table": missing,
			"SELECT id FROM " + name:                "",
		} {
			_, err := pools.Run(t.Context(), source, query)
			if got := ReasonOf(err); got != want {
				t.Errorf("%s: %v is %q, want %q", query, err, got, want)
			}
			if refused := (*ServerError)(nil); errors.As(err, &refused) && source.Engine == ClickHouse && !strings.HasPrefix(refused.Message, "Code: ") {
				t.Errorf("the message is %s", refused.Message)
			}
		}
		if _, err := slowly.Run(t.Context(), source, slow[source.Engine]); ReasonOf(err) != TimedOut {
			t.Errorf("%v is %q", err, ReasonOf(err))
		}
	})
}

func TestWhyASourceCannotBeEntered(t *testing.T) {
	silent, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	settings := quick
	settings.Connect = 300 * time.Millisecond
	each(t, func(t *testing.T, source Source) {
		settings := settings
		if source.Engine == Oracle || source.Engine == Spark || source.Engine == Vertica || source.Engine == Sybase { // they take their time
			settings.Connect = 3 * time.Second
		}
		pools := open(t, settings)
		changes := map[Reason]func(*Source){
			AuthFailed:        func(s *Source) { s.Password = "wrong" },
			UnknownDatabase:   func(s *Source) { s.Database = "there_is_none" },
			ConnectionRefused: func(s *Source) { s.Port = 1 },
			HostUnresolved:    func(s *Source) { s.Host = "nowhere.invalid" },
			ConnectTimedOut:   func(s *Source) { s.Port = silent.Addr().(*net.TCPAddr).Port },
		}
		switch source.Engine {
		case SQLite:
			changes = map[Reason]func(*Source){UnknownDatabase: func(s *Source) { s.Database += "/none" }}
		case ClickHouse:
			// It answers when it is asked, and not when somebody enters.
			delete(changes, ConnectTimedOut)
		case MongoDB:
			// A database without collections is only found when somebody connects it.
			delete(changes, UnknownDatabase)
		case Spark: // it takes any password here
			delete(changes, AuthFailed)
		case Trino, Druid:
			// Nor does it look for the catalog in a query without tables, or take a password here.
			delete(changes, ConnectTimedOut)
			delete(changes, UnknownDatabase)
			delete(changes, AuthFailed)
		}
		for want, change := range changes {
			changed := source
			change(&changed)
			_, err := pools.Run(t.Context(), changed, one(source.Engine))
			if got := ReasonOf(err); got != want {
				t.Errorf("%v is %q, want %q", err, got, want)
			}
		}
	})
}

func TestAServerWithoutATrustedCertificate(t *testing.T) {
	server := httptest.NewUnstartedServer(http.NotFoundHandler())
	server.Config.ErrorLog = nil
	server.TLS = &tls.Config{}
	server.StartTLS()
	defer server.Close()
	host, port, _ := net.SplitHostPort(server.Listener.Addr().String())
	number, _ := strconv.Atoi(port)
	_, err := open(t, quick).Run(t.Context(), Source{Engine: ClickHouse, Host: host, Port: number}, "SELECT 1")
	if ReasonOf(err) != Untrusted {
		t.Errorf("%v is %q", err, ReasonOf(err))
	}
}

func TestReasonsWithoutAServer(t *testing.T) {
	for want, errs := range map[Reason][]error{
		UnknownColumn: {
			&ServerError{BigQuery, 400, "invalidQuery", "Unrecognized name: totl at [1:8]"},
			&ServerError{Snowflake, 422, "000904", "SQL compilation error: invalid identifier 'TOTL'"},
			&ServerError{Druid, 400, "INVALID_INPUT", "Column 'totl' not found in any table"},
		},
		SyntaxError: {
			&ServerError{BigQuery, 400, "invalidQuery", "Syntax error: Unexpected keyword FROM at [1:8]"},
			&ServerError{Snowflake, 422, "001003", "SQL compilation error"},
			&ServerError{Druid, 400, "INVALID_INPUT", "Received an unexpected token [FROM] (line [1], column [16]), acceptable options: []"},
		},
		CostLimit: {&ServerError{BigQuery, 400, "bytesBilledLimitExceeded", "Query exceeded limit for bytes billed"}},
		PermissionDenied: {
			&ServerError{BigQuery, 403, "accessDenied", "Access Denied"},
			&ServerError{Snowflake, 422, "003001", "Insufficient privileges"},
		},
		UnknownDatabase: {&ServerError{BigQuery, 404, "notFound", "Not found: Dataset a:b was not found in location US"}},
		AuthFailed: {
			&ConnectError{&ServerError{BigQuery, 400, "invalid_grant", "Invalid JWT Signature."}},
			&ConnectError{&ServerError{Snowflake, 401, "390144", "JWT token is invalid."}},
		},
		TimedOut: {fmt.Errorf("%w: %w", ErrTimeout, &ServerError{Snowflake, 408, "000630", "Statement reached its timeout"})},
		"":       {nil, errors.New("something"), &ConnectError{errors.New("something")}, context.Canceled, &ServerError{BigQuery, 500, "backendError", strings.Repeat("x", 9)}},
	} {
		for _, err := range errs {
			if got := ReasonOf(err); got != want {
				t.Errorf("%v is %q, want %q", err, got, want)
			}
		}
	}
}
