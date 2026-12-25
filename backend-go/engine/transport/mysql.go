package transport

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/go-sql-driver/mysql"
)

var readsMySQL = regexp.MustCompile(`(?i)^[\s(]*(SELECT|WITH|SHOW|EXPLAIN)\b`)

func openMySQL(source Source, settings Settings) (engine, error) {
	configuration := mysql.NewConfig()
	configuration.User = source.Username
	configuration.Passwd = source.Password
	configuration.Net = "tcp"
	configuration.Addr = source.address(3306)
	configuration.DBName = source.Database
	configuration.DialFunc = settings.Dial
	configuration.Logger = &mysql.NopLogger{}
	connector, err := mysql.NewConnector(configuration)
	if err != nil {
		return nil, err
	}

	opened := openStandard(connector, settings, func(ctx context.Context, connection driver.Conn) (driver.Conn, error) {
		return prepareMySQL(ctx, connection, source.ReadOnly, settings)
	})
	opened.versionQuery = "SELECT VERSION()"
	opened.reads = readsMySQL.MatchString
	opened.stop = func(connection any) {
		ctx, cancel := context.WithTimeout(context.Background(), settings.Connect)
		defer cancel()
		if other, err := connector.Connect(ctx); err == nil {
			defer other.Close()
			other.(driver.ExecerContext).ExecContext(ctx, "KILL QUERY "+connection.(numberedMySQL).id, nil)
		}
	}
	opened.expired = func(err error) bool {
		known := (*mysql.MySQLError)(nil)

		// The one of MySQL and the one of MariaDB.
		return errors.As(err, &known) && (known.Number == 3024 || known.Number == 1969)
	}

	return opened, nil
}

// numberedMySQL is a connection with the number the server knows it by.
type numberedMySQL struct {
	connectionMySQL
	id string
}

// connectionMySQL is all that database/sql looks for in a connection of the driver.
type connectionMySQL interface {
	driver.Conn
	driver.ConnBeginTx
	driver.ConnPrepareContext
	driver.ExecerContext
	driver.NamedValueChecker
	driver.Pinger
	driver.QueryerContext
	driver.SessionResetter
	driver.Validator
}

func prepareMySQL(ctx context.Context, connection driver.Conn, readOnly bool, settings Settings) (driver.Conn, error) {
	version, err := first(ctx, connection, "SELECT VERSION()")
	if err != nil {
		return nil, err
	}
	id, err := first(ctx, connection, "SELECT CONNECTION_ID()")
	if err != nil {
		return nil, err
	}
	limit := fmt.Sprintf("SET SESSION max_execution_time = %d", settings.Statement.Milliseconds())
	if strings.Contains(version, "MariaDB") {
		limit = fmt.Sprintf("SET SESSION max_statement_time = %g", settings.Statement.Seconds())
	}
	statements := []string{limit}
	if readOnly {
		statements = append(statements, "SET SESSION TRANSACTION READ ONLY")
	}
	for _, statement := range statements {
		if _, err := connection.(driver.ExecerContext).ExecContext(ctx, statement, nil); err != nil {
			return nil, fmt.Errorf("%s: %w", statement, err)
		}
	}

	return numberedMySQL{connection.(connectionMySQL), id}, nil
}

func first(ctx context.Context, connection driver.Conn, query string) (string, error) {
	rows, err := connection.(driver.QueryerContext).QueryContext(ctx, query, nil)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	row := make([]driver.Value, len(rows.Columns()))
	if err := rows.Next(row); err != nil {
		return "", err
	}

	return fmt.Sprint(plain("", row[0])), nil
}
