package transport

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"
	mssql "github.com/microsoft/go-mssqldb"
	"github.com/nakagami/firebirdsql"

	"app/engine/failure"
)

// Reason is why something failed, in words that the studio knows and that say nothing of
// the server.
type Reason string

// Why a query failed.
const (
	TimedOut         Reason = "timeout"
	CostLimit        Reason = "cost_limit"
	UnknownColumn    Reason = "unknown_column"
	PermissionDenied Reason = "permission_denied" // to enter, too
	SyntaxError      Reason = "syntax_error"
	AnswerTooLarge   Reason = "answer_too_large"
	TooManyDocuments Reason = "too_many_documents"
)

// Why a source could not be entered.
const (
	AuthFailed        Reason = "auth_failed"
	TLSFailed         Reason = "tls_failed"
	TLSUnsupported    Reason = "tls_unsupported" // by the server
	Untrusted         Reason = "certificate_untrusted"
	OtherHost         Reason = "certificate_host"
	HostUnresolved    Reason = "host_unresolved"
	ConnectTimedOut   Reason = "timed_out"
	ConnectionRefused Reason = "connection_refused"
	UnknownDatabase   Reason = "unknown_database"
)

// ReasonOf is empty when nothing better than "it failed" can be said.
func ReasonOf(err error) Reason {
	if err == nil {
		return ""
	}
	entering := (*ConnectError)(nil)
	if errors.As(err, &entering) {
		return whyNotEntered(entering.Err)
	}
	if errors.Is(err, ErrTimeout) {
		return TimedOut
	}
	if errors.Is(err, ErrTooLarge) {
		return AnswerTooLarge
	}
	if errors.Is(err, ErrTooManyDocuments) {
		return TooManyDocuments
	}

	return known(err)
}

func whyNotEntered(err error) Reason {
	var (
		name      *net.DNSError
		untrusted *tls.CertificateVerificationError
		authority x509.UnknownAuthorityError
		host      x509.HostnameError
		record    tls.RecordHeaderError
		alert     *net.OpError
		timeout   net.Error
	)
	switch {
	case errors.As(err, &host):
		return OtherHost
	case errors.As(err, &untrusted), errors.As(err, &authority):
		return Untrusted
	}
	// After the certificates, whose errors may have the words that it looks for.
	if reason := known(err); reason != "" {
		return reason
	}
	switch {
	case errors.As(err, &name) && !name.IsTimeout:
		return HostUnresolved
	case errors.As(err, &record), errors.As(err, &alert) && alert.Op == "remote error": // of the other side of the TLS
		return TLSFailed
	case errors.Is(err, mysql.ErrNoTLS), strings.Contains(err.Error(), "server refused TLS connection"):
		return TLSUnsupported
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded),
		errors.Is(err, syscall.ETIMEDOUT), errors.As(err, &timeout) && timeout.Timeout():
		return ConnectTimedOut
	case errors.Is(err, syscall.ECONNREFUSED), errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return ConnectionRefused
	}

	return ""
}

// codes are how each database calls the reasons. Its messages change with the language of
// the server.
var codes = map[string]map[Reason][]string{
	Postgres: {
		UnknownColumn: {"42703"}, SyntaxError: {"42601"}, PermissionDenied: {"42501", "25006"},
		AuthFailed: {"28P01", "28000"}, UnknownDatabase: {"3D000"},
	},
	Trino: {
		UnknownColumn: {"COLUMN_NOT_FOUND"}, SyntaxError: {"SYNTAX_ERROR"}, PermissionDenied: {"PERMISSION_DENIED"},
		UnknownDatabase: {"CATALOG_NOT_FOUND", "MISSING_CATALOG_NAME"},
		AuthFailed:      {"401", "403"},
	},
	Druid: {AuthFailed: {"401", "403"}, PermissionDenied: {"FORBIDDEN"}},
	// Its SQLSTATEs are the ones of PostgreSQL.
	Vertica: {
		UnknownColumn: {"42703"}, SyntaxError: {"42601"}, PermissionDenied: {"42501", "25006"},
		AuthFailed: {"28P01", "28000"}, UnknownDatabase: {"3D000"},
	},
	Sybase: {
		UnknownColumn: {"207"}, SyntaxError: {"102", "156"}, PermissionDenied: {"229", "230", "262", "10330", "916"},
		AuthFailed: {"4002"}, UnknownDatabase: {"911"},
	},
	// The names of Trino, and the ones of what Amazon refuses before asking it.
	Athena: {
		UnknownColumn: {"COLUMN_NOT_FOUND"}, SyntaxError: {"SYNTAX_ERROR"}, PermissionDenied: {"PERMISSION_DENIED", "AccessDeniedException"},
		UnknownDatabase: {"SCHEMA_NOT_FOUND"}, CostLimit: {"BYTES_SCANNED_LIMIT"},
		AuthFailed: {
			"UnrecognizedClientException", "InvalidSignatureException", "InvalidClientTokenId", "ExpiredTokenException", "IncompleteSignatureException",
		},
	},
	Databricks: {
		UnknownColumn: {"UNRESOLVED_COLUMN"}, SyntaxError: {"PARSE_SYNTAX_ERROR"},
		PermissionDenied: {"INSUFFICIENT_PERMISSIONS", "PERMISSION_DENIED"},
		UnknownDatabase:  {"NO_SUCH_CATALOG_EXCEPTION", "CATALOG_NOT_FOUND", "SCHEMA_NOT_FOUND"},
		AuthFailed:       {"401", "invalid_client", "UNAUTHENTICATED"},
	},
	Spark: {
		UnknownColumn: {"UNRESOLVED_COLUMN"}, SyntaxError: {"PARSE_SYNTAX_ERROR"}, PermissionDenied: {"INSUFFICIENT_PERMISSIONS"},
		UnknownDatabase: {"SCHEMA_NOT_FOUND"}, AuthFailed: {"401"},
	},
	// What its tables answer has the words of SQLite.
	MongoDB: {
		PermissionDenied: {"Unauthorized"}, AuthFailed: {"AuthenticationFailed", "AtlasError"}, UnknownDatabase: {"NamespaceNotFound"},
	},
	MySQL: {
		UnknownColumn: {"1054"}, SyntaxError: {"1064"}, AuthFailed: {"1045", "1698"}, UnknownDatabase: {"1049"},
		PermissionDenied: {"1044", "1142", "1143", "1227", "1290", "1370", "1792"},
	},
	SQLServer: {
		UnknownColumn: {"207"}, SyntaxError: {"102", "156", "170"}, PermissionDenied: {"229", "230", "262", "297", "300", "916"},
		AuthFailed: {"18452", "18456"}, UnknownDatabase: {"911", "4060"},
	},
	ClickHouse: {
		UnknownColumn: {"16", "47"}, SyntaxError: {"46", "62"}, PermissionDenied: {"164", "497"},
		AuthFailed: {"192", "193", "194", "516"}, UnknownDatabase: {"81"},
	},
	Oracle: {
		UnknownColumn: {"904"}, SyntaxError: {"900", "903", "907", "911", "921", "923", "933", "936"}, PermissionDenied: {"942", "1031", "1456"},
		AuthFailed: {"1005", "1017", "28000", "28001"}, UnknownDatabase: {"12505", "12514"},
	},
	// Its SQLSTATE says one thing for a column that is not there and a mistake in the text.
	Firebird: {
		UnknownColumn: {"335544578"}, SyntaxError: {"335544634"}, PermissionDenied: {"335544352", "335544361"},
		AuthFailed: {"335544472"}, UnknownDatabase: {"335544344"},
	},
	BigQuery: {
		PermissionDenied: {"accessDenied"}, CostLimit: {"bytesBilledLimitExceeded"},
		AuthFailed: {"invalid_grant", "invalid_client", "authError"},
	},
	Snowflake: {
		UnknownColumn: {"000904"}, SyntaxError: {"001003"}, PermissionDenied: {"003001"},
		AuthFailed: {"390144", "390100", "394300", "394304"}, UnknownDatabase: {"390201"},
	},
}

func known(err error) Reason {
	var (
		postgres  *pgconn.PgError
		ofMySQL   *mysql.MySQLError
		sqlServer mssql.Error
		server    *ServerError
		firebird  *firebirdsql.FbError
	)
	if refused, ok := errors.AsType[*failure.Error](err); ok && refused.Code == failure.SQLForbidden {
		return PermissionDenied
	}
	switch {
	case errors.As(err, &postgres):
		if reason := named(Postgres, postgres.Code); reason != "" {
			return reason
		}
	case errors.As(err, &ofMySQL):
		return named(MySQL, strconv.Itoa(int(ofMySQL.Number)))
	case errors.As(err, &sqlServer):
		return named(SQLServer, strconv.Itoa(int(sqlServer.Number)))
	case oracleCode(err) != "":
		return named(Oracle, oracleCode(err))
	case errors.As(err, &firebird):
		for _, code := range firebird.GDSCodes {
			if reason := named(Firebird, strconv.Itoa(code)); reason != "" {
				return reason
			}
		}
	case errors.As(err, &server):
		if reason := named(server.Engine, server.Code); reason != "" {
			return reason
		}
	}

	return written(err)
}

func named(engine, code string) Reason {
	for reason, list := range codes[engine] {
		if slices.Contains(list, code) {
			return reason
		}
	}

	return ""
}

// messages are for SQLite, BigQuery, Druid and the lake, which have one code for all of these and
// always write in English.
var messages = []struct {
	reason  Reason
	pattern *regexp.Regexp
}{
	{UnknownColumn, regexp.MustCompile(`no such column|Unrecognized name|Referenced column|^Column '.*' not found in any table`)},
	{SyntaxError, regexp.MustCompile(`(?i)syntax error|^Received an unexpected token`)},
	{PermissionDenied, regexp.MustCompile(`readonly database|not authorized`)},
	{AnswerTooLarge, regexp.MustCompile(`string or blob too big|too many columns in result set`)},
	{UnknownDatabase, regexp.MustCompile(`unable to open database|Not found: (Project|Dataset)`)},
}

func written(err error) Reason {
	for _, message := range messages {
		if message.pattern.MatchString(err.Error()) {
			return message.reason
		}
	}

	return ""
}
