package transport

import (
	"cmp"
	"context"
	"crypto/tls"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"syscall"
	"time"

	ora "github.com/sijms/go-ora/v2"
	"github.com/sijms/go-ora/v2/network"

	"app/engine/guard"
	"app/engine/sqltext"
)

// A query of the application has texts for its dates, which the server reads with the first
// of these, and the days of the organization come from moments in UTC.
var oracleSession = "ALTER SESSION SET NLS_DATE_FORMAT = 'YYYY-MM-DD HH24:MI:SS'" +
	" NLS_TIMESTAMP_FORMAT = 'YYYY-MM-DD HH24:MI:SS.FF' NLS_TIMESTAMP_TZ_FORMAT = 'YYYY-MM-DD HH24:MI:SS.FF TZH:TZM'" +
	" NLS_NUMERIC_CHARACTERS = '.,' NLS_SORT = BINARY NLS_COMP = BINARY TIME_ZONE = '+00:00'"

func openOracle(source Source, settings Settings) (engine, error) {
	encryption, err := source.Encryption()
	if err != nil {
		return nil, err
	}
	if source.TLS.mode() == Prefer {
		encryption = nil // it has another port, and no server offers it on this one
	}
	options := map[string]string{
		"PROGRAM": "mad-dash", "PREFETCH_ROWS": "500", "SSL": strconv.FormatBool(encryption != nil),
		"CONNECT TIMEOUT": strconv.Itoa(int(settings.Connect.Seconds()) + 1),
	}
	service := source.Database
	if source.SID {
		options["SID"], service = source.Database, ""
	}
	connector := &oracleConnector{
		address: ora.BuildUrl(source.Host, cmp.Or(source.Port, 1521), service, source.Username, source.Password, options),
		dialer:  byName{settings.Dial, source.Host}, encryption: encryption,
	}

	opened := openStandard(connector, settings, func(ctx context.Context, connection driver.Conn) (driver.Conn, error) {
		statements := []string{oracleSession}
		if source.Schema != "" {
			statements = append(statements, "ALTER SESSION SET CURRENT_SCHEMA = "+doubleQuoted(source.Schema))
		}
		for _, statement := range statements {
			if _, err := connection.(driver.ExecerContext).ExecContext(ctx, statement, nil); err != nil {
				return nil, fmt.Errorf("%s: %w", statement, err)
			}
		}

		return connection, nil
	})
	opened.versionQuery = "SELECT version FROM product_component_version WHERE product LIKE 'Oracle%' AND ROWNUM = 1"
	if source.ReadOnly {
		opened.undo, opened.opening = true, "SET TRANSACTION READ ONLY"
		// Creating or dropping a table ends the transaction first, and is done.
		opened.accept = func(query string) (string, error) {
			if err := guard.Validate(query, Oracle); err != nil {
				return "", err
			}

			return sqltext.TrimSemicolon(query, Oracle)
		}
		opened.lost = func(err error) bool {
			return errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) || errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE)
		}
	}
	// What rebuilds its tables every night is read by a dashboard right after.
	opened.early = func(err error) bool { return oracleCode(err) == "1466" }
	opened.lingers = true
	opened.expired = func(err error) bool {
		canceled := oracleCode(err)

		return canceled == "1013" || canceled == "3136"
	}
	opened.argument = func(value any) any {
		switch value {
		case true:
			return int64(1)
		case false:
			return int64(0)
		}

		return value
	}
	opened.value = oracleValue
	opened.kinds = map[string]string{
		"NCHAR": "VARCHAR2", "TimeStampDTY": "TIMESTAMP", "TimeStampTZ_DTY": "TIMESTAMP WITH TIME ZONE",
		"TimeStampLTZ_DTY": "TIMESTAMP WITH LOCAL TIME ZONE", "IBFloat": "BINARY_FLOAT", "IBDouble": "BINARY_DOUBLE",
		"OCIClobLocator": "CLOB", "OCIBlobLocator": "BLOB", "LongVarChar": "CLOB", "LongRaw": "BLOB", "OCIFileLocator": "BFILE", "OCIXMLType": "XMLTYPE",
		"IntervalYM_DTY": "INTERVAL YEAR TO MONTH", "IntervalDS_DTY": "INTERVAL DAY TO SECOND",
	}
	opened.counter = sqltext.PageRow

	return opened, nil
}

// oracleConnector gives each connection an encryption of its own, because the driver writes
// in it.
type oracleConnector struct {
	address    string
	dialer     byName
	encryption *tls.Config
}

func (c *oracleConnector) Connect(ctx context.Context) (driver.Conn, error) {
	connector := ora.NewConnector(c.address).(*ora.OracleConnector)
	connector.Dialer(c.dialer)
	if c.encryption != nil {
		connector.WithTLSConfig(c.encryption.Clone())
	}

	return connector.Connect(ctx)
}

func (c *oracleConnector) Driver() driver.Driver { return ora.NewDriver() }

func doubleQuoted(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }

func oracleValue(kind string, value any) any {
	switch v := value.(type) {
	case string:
		// Every number comes as a text.
		if kind == "NUMBER" {
			if number, err := strconv.ParseInt(v, 10, 64); err == nil {
				return number
			}
		}
	case time.Time:
		switch {
		case kind == "TIMESTAMP WITH TIME ZONE":
			return moment("DATETIMEOFFSET", v)
		// A DATE has a time there, which most of them leave at midnight.
		case kind == "DATE" && v.Equal(time.Date(v.Year(), v.Month(), v.Day(), 0, 0, 0, 0, v.Location())):
			return moment("DATE", v)
		case kind == "DATE":
			return moment("", v)
		}
	}

	return plain(kind, value)
}

func oracleCode(err error) string {
	if known, ok := errors.AsType[*network.OracleError](err); ok {
		return strconv.Itoa(known.ErrCode)
	}

	return ""
}
