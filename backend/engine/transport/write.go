package transport

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	mssql "github.com/microsoft/go-mssqldb"
)

// Writers are the databases that Write knows how to change.
var Writers = []string{Postgres, MySQL, SQLServer}

// Transaction sends statements that are kept together, or not at all. Their placeholders are the
// ones of Run.
type Transaction interface {
	Query(ctx context.Context, query string, args ...any) (*Result, error)
	// Exec is for what answers nothing. The error of any part of it is the error of all of it.
	Exec(ctx context.Context, query string, args ...any) error
}

// ErrUnknown is in the error of a transaction that may have been kept: the connection was lost
// while it was ending. Nobody should send it again without looking.
var ErrUnknown = errors.New("the database did not say whether the changes were kept")

// Write keeps what work did when it gives no error. Nothing is sent a second time: a statement
// whose answer was lost may have been done. Work has a limit of time, in its context. The source has
// to have been entered to write.
func (p *Pools) Write(ctx context.Context, source Source, work func(context.Context, Transaction) error) error {
	if source.ReadOnly || !slices.Contains(Writers, source.Engine) {
		return fmt.Errorf("transport: nothing is written to this %s", source.Engine)
	}

	return p.use(ctx, source, func(open *pool) error {
		limited, cancel := context.WithTimeout(ctx, p.settings.Statement)
		defer cancel()
		var err error
		switch engine := open.engine.(type) {
		case *postgres:
			err = engine.write(limited, work)
		case *standard:
			err = engine.write(limited, work)
		}
		if err != nil && !errors.Is(err, ErrUnknown) && ctx.Err() == nil && limited.Err() != nil {
			err = fmt.Errorf("%w: %w", ErrTimeout, err)
		}

		return err
	})
}

type standardTransaction struct {
	*sql.Tx
	of *standard
}

func (s *standard) write(ctx context.Context, work func(context.Context, Transaction) error) error {
	connection, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer connection.Close()
	// What a trigger or a procedure left in the session is not for the next one.
	defer connection.Raw(func(any) error { return driver.ErrBadConn })
	transaction, err := connection.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer transaction.Rollback()
	if err := work(ctx, standardTransaction{transaction, s}); err != nil {
		return err
	}
	if err := transaction.Commit(); err != nil {
		if refused(err) {
			return err
		}

		return fmt.Errorf("%w: %w", ErrUnknown, err)
	}

	return nil
}

func (t standardTransaction) Query(ctx context.Context, query string, args ...any) (*Result, error) {
	rows, err := t.Tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}

	return t.of.rows(func() {}, rows, nil)
}

func (t standardTransaction) Exec(ctx context.Context, query string, args ...any) error {
	_, err := t.Tx.ExecContext(ctx, query, args...)

	return err
}

type postgresTransaction struct {
	pgx.Tx
	of *postgres
}

func (p *postgres) write(ctx context.Context, work func(context.Context, Transaction) error) error {
	connection, err := p.pool.Acquire(ctx)
	if err != nil {
		return &ConnectError{err}
	}
	defer connection.Release()
	defer connection.Conn().Close(context.WithoutCancel(ctx)) // as in the others
	transaction, err := connection.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(context.WithoutCancel(ctx))
	if _, err := transaction.Exec(ctx, "SET LOCAL statement_timeout = "+strconv.FormatInt(p.statement.Milliseconds(), 10), pgx.QueryExecModeSimpleProtocol); err != nil {
		return err
	}
	if err := work(ctx, postgresTransaction{transaction, p}); err != nil {
		return err
	}
	if err := transaction.Commit(ctx); err != nil {
		// A transaction that had failed ends as if it had been undone, and the driver says so.
		if refused(err) || errors.Is(err, pgx.ErrTxCommitRollback) {
			return err
		}

		return fmt.Errorf("%w: %w", ErrUnknown, err)
	}

	return nil
}

func (t postgresTransaction) Exec(ctx context.Context, query string, args ...any) error {
	_, err := t.Query(ctx, query, args...)

	return err
}

func (t postgresTransaction) Query(ctx context.Context, query string, args ...any) (*Result, error) {
	values := make([][]byte, len(args))
	for i, arg := range args {
		var err error
		if values[i], err = text(arg); err != nil {
			return nil, fmt.Errorf("parameter %d: %w", i+1, err)
		}
	}
	started := time.Now()
	reader := t.Tx.Conn().PgConn().ExecParams(ctx, query, values, nil, nil, nil)
	result := &Result{}
	for reader.NextRow() {
		if err := result.add(postgresRow(reader.FieldDescriptions(), reader.Values()), t.of.answer); err != nil {
			reader.Close()

			return nil, err
		}
	}
	result.Columns = t.of.header(reader.FieldDescriptions()).Columns
	if _, err := reader.Close(); err != nil {
		if expired, ok := errors.AsType[*pgconn.PgError](err); ok && expired.Code == "57014" {
			err = fmt.Errorf("%w: %w", ErrTimeout, err)
		}

		return nil, err
	}
	result.Took = time.Since(started)

	return result, nil
}

// refused tells whether an error is the word of the server, and not of a connection that was lost.
func refused(err error) bool {
	_, ofPostgres := errors.AsType[*pgconn.PgError](err)
	_, ofMySQL := errors.AsType[*mysql.MySQLError](err)
	_, ofSQLServer := errors.AsType[mssql.Error](err)

	return ofPostgres || ofMySQL || ofSQLServer
}

// Why a database refused to keep a change.
const (
	Repeated      Reason = "unique"        // another row has the same value
	Missing       Reason = "value_missing" // a column that takes no null
	Referenced    Reason = "reference"     // a row that is not there, or that others need
	NotAllowed    Reason = "check"         // a rule of the table
	Unfit         Reason = "value_invalid" // a type or a size
	Busy          Reason = "busy"          // somebody else is changing the same
	RefusedInside Reason = "refused"       // a trigger or a procedure said no
)

var refusals = map[string]map[Reason][]string{
	Postgres: {
		Repeated: {"23505", "23P01"}, Missing: {"23502"}, Referenced: {"23503", "23001"}, NotAllowed: {"23514", "44000"},
		Unfit: {"22001", "22003", "22007", "22008", "22P02", "22P03", "42804", "428C9"},
		Busy:  {"40001", "40P01", "55P03"}, RefusedInside: {"P0001"},
	},
	MySQL: {
		Repeated: {"1062", "1586"}, Missing: {"1048", "1364"}, Referenced: {"1216", "1217", "1451", "1452"}, NotAllowed: {"3819", "4025", "1369"},
		Unfit: {"1264", "1265", "1292", "1366", "1406", "1411", "3140", "3105"},
		Busy:  {"1205", "1213"}, RefusedInside: {"1644"},
	},
	SQLServer: {
		Repeated: {"2601", "2627"}, Missing: {"515"}, Referenced: {"547"}, NotAllowed: {"550"},
		Unfit: {"220", "241", "242", "245", "248", "2628", "8114", "8115", "8152", "8169", "271", "544"},
		Busy:  {"1205", "1222"}, RefusedInside: {"50000"},
	},
}

// RefusalOf is why a change was refused, and empty when it is not one of these reasons.
func RefusalOf(err error) Reason {
	engine, code := "", ""
	if of, ok := errors.AsType[*pgconn.PgError](err); ok {
		engine, code = Postgres, of.Code
	} else if of, ok := errors.AsType[*mysql.MySQLError](err); ok {
		engine, code = MySQL, strconv.Itoa(int(of.Number))
	} else if of, ok := errors.AsType[mssql.Error](err); ok {
		engine, code = SQLServer, strconv.Itoa(int(of.Number))
	}
	for reason, list := range refusals[engine] {
		if slices.Contains(list, code) {
			return reason
		}
	}

	return ""
}
