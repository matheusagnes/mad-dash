package transport

import (
	"cmp"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"time"
)

// standard is a source reached through database/sql.
type standard struct {
	db        *sql.DB
	statement time.Duration
	answer    int
	// undo runs every query in a transaction that is rolled back, for a database that
	// has no other way to refuse to write.
	undo bool
	// transaction and opening make the database itself refuse to write in it: the second is a
	// statement, for a driver that cannot ask.
	transaction sql.TxOptions
	opening     string
	// accept says what may not even be sent, for a database that would do some of it, and how to
	// write the rest.
	accept func(query string) (string, error)
	// lost recognizes a connection that is gone where the driver does not say so. A query of a
	// source that only reads is then sent again.
	lost func(error) bool
	// early recognizes what passes in seconds and left nothing done: a table that was changed
	// too recently to be read, or by two connections at once.
	early func(error) bool
	// lingers: what stops a query may still arrive after it, and stop the next one.
	lingers bool
	// commits: a driver that says nothing when its own commit is refused. A statement that may
	// write then has a transaction, whose end is part of the answer.
	commits bool
	// expired recognizes the database's own way to say that a query took too long.
	expired func(error) bool
	// reads recognizes a query that changes nothing in its session. The connection of any
	// other is closed, for a database that does not undo the changes. Nil keeps them all.
	reads func(query string) bool
	// stop ends in the server the query of a connection that was abandoned, for a database
	// that goes on without anybody to answer to.
	stop func(connection any)
	// asks for the version of the server.
	versionQuery string
	value        func(kind string, value any) any
	// argument changes a value into one that the driver can send. Nil changes none.
	argument func(any) any
	// kinds are the names of the types that the driver calls by others.
	kinds map[string]string
	// counter is a last column that numbers the rows of a page, and is not part of the answer.
	counter string
}

// openStandard limits the connections and prepares each one of them.
func openStandard(connector driver.Connector, settings Settings, prepare func(context.Context, driver.Conn) (driver.Conn, error)) *standard {
	db := sql.OpenDB(&prepared{connector, settings.Connect, prepare})
	db.SetMaxOpenConns(settings.Open)
	db.SetMaxIdleConns(settings.Open)
	db.SetConnMaxIdleTime(settings.Idle)

	return &standard{
		db: db, statement: settings.Statement, answer: settings.Answer, value: plain,
		expired: func(error) bool { return false },
	}
}

type prepared struct {
	driver.Connector
	timeout time.Duration
	prepare func(context.Context, driver.Conn) (driver.Conn, error)
}

func (p *prepared) Connect(ctx context.Context) (driver.Conn, error) {
	limited, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	connection, err := p.Connector.Connect(limited)
	if err == nil && p.prepare != nil {
		entered := connection
		if connection, err = p.prepare(limited, entered); err != nil {
			entered.Close()
		}
	}
	if err != nil {
		if limited.Err() != nil && !errors.Is(err, limited.Err()) {
			err = errors.Join(limited.Err(), err)
		}

		return nil, &ConnectError{err}
	}

	return connection, nil
}

func (s *standard) run(ctx context.Context, query string, args []any, _ int, to *sink) (*Result, error) {
	if s.accept != nil {
		var err error
		if query, err = s.accept(query); err != nil {
			return nil, err
		}
	}
	result, err := s.once(ctx, query, args, to)
	// The database had closed the connection, and the query did not run. Every other
	// one of the pool may be gone too.
	for idle := s.db.Stats().MaxOpenConnections; idle > 0 && errors.Is(err, driver.ErrBadConn) && !errors.Is(err, ErrTimeout) && ctx.Err() == nil; idle-- {
		result, err = s.once(ctx, query, args, to)
	}
	for tries := 5; tries > 0 && err != nil && s.early != nil && s.early(err) && ctx.Err() == nil; tries-- {
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
			result, err = s.once(ctx, query, args, to)
		}
	}

	return result, err
}

func (s *standard) once(ctx context.Context, query string, args []any, to *sink) (*Result, error) {
	connection, err := s.db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer connection.Close()
	if s.reads != nil && !s.reads(query) {
		defer connection.Raw(func(any) error { return driver.ErrBadConn })
	}

	var behind any
	connection.Raw(func(raw any) error { behind = raw; return nil })

	limited, cancel := context.WithTimeout(ctx, s.statement)
	defer cancel()
	started := time.Now()
	result, err := s.read(limited, cancel, connection, query, args, to)
	if err != nil {
		if s.stop != nil && limited.Err() != nil {
			s.stop(behind)
		}
		if s.lost != nil && limited.Err() == nil && s.lost(err) {
			err = fmt.Errorf("%w: %w", driver.ErrBadConn, err)
		}
		if s.lingers && limited.Err() != nil || errors.Is(err, driver.ErrBadConn) {
			connection.Raw(func(any) error { return driver.ErrBadConn })
		}
		if ctx.Err() == nil && !gaveUp(err) && (limited.Err() != nil || s.expired(err)) {
			err = fmt.Errorf("%w: %w", ErrTimeout, err)
		}

		return nil, err
	}
	result.Took = time.Since(started)

	return result, nil
}

// read cancels a query that it gives up on: closing the rows would wait for all of them.
func (s *standard) read(ctx context.Context, cancel func(), connection *sql.Conn, query string, args []any, to *sink) (*Result, error) {
	send := connection.QueryContext
	end := func() error { return nil }
	if s.undo || s.commits {
		transaction, err := connection.BeginTx(ctx, &s.transaction)
		if err != nil {
			return nil, err
		}
		defer transaction.Rollback()
		if s.opening != "" {
			if _, err := transaction.ExecContext(ctx, s.opening); err != nil {
				return nil, err
			}
		}
		send = transaction.QueryContext
		if s.commits {
			end = transaction.Commit
		}
	}
	if s.argument != nil {
		args = slices.Clone(args)
		for i := range args {
			args[i] = s.argument(args[i])
		}
	}
	rows, err := send(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	result, err := s.rows(cancel, rows, to)
	if err != nil {
		return nil, err
	}

	return result, end()
}

func (s *standard) rows(cancel func(), rows *sql.Rows, to *sink) (*Result, error) {
	defer rows.Close()
	types, err := rows.ColumnTypes()
	if err != nil {
		return nil, err
	}

	result := &Result{Columns: make([]Column, len(types)), to: to}
	for i, t := range types {
		name, _ := s.value("", t.Name()).(string) // which may be in the characters of the texts
		result.Columns[i] = Column{name, cmp.Or(s.kinds[t.DatabaseTypeName()], t.DatabaseTypeName())}
	}
	if last := len(types) - 1; s.counter != "" && last >= 0 && result.Columns[last].Name == s.counter {
		result.Columns = result.Columns[:last]
	}
	into := make([]any, len(types))
	for rows.Next() {
		row := make([]any, len(types))
		for i := range row {
			into[i] = &row[i]
		}
		if err := rows.Scan(into...); err != nil {
			return nil, err
		}
		row = row[:len(result.Columns)]
		for i, value := range row {
			row[i] = s.value(result.Columns[i].Type, value)
		}
		if err := result.add(row, s.answer); err != nil {
			cancel()

			return nil, err
		}
	}

	if err := cmp.Or(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}

	return result, nil
}

func (s *standard) version(ctx context.Context) (string, error) {
	result, err := s.run(ctx, s.versionQuery, nil, 0, nil)
	if err != nil || len(result.Rows) == 0 {
		return "", err
	}

	return fmt.Sprint(result.Rows[0][0]), nil
}

func (s *standard) close() { s.db.Close() }

// plain leaves only the types a Result promises.
func plain(kind string, value any) any {
	switch v := value.(type) {
	case []byte:
		return string(v)
	case float32:
		// The shortest text of 0.1 is 0.1 in both sizes. The conversion alone gives
		// 0.10000000149011612.
		number, _ := strconv.ParseFloat(strconv.FormatFloat(float64(v), 'g', -1, 32), 64)

		return number
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return strconv.FormatFloat(v, 'g', -1, 64)
		}
	case uint64:
		if v > math.MaxInt64 {
			return strconv.FormatUint(v, 10)
		}

		return int64(v)
	case time.Time:
		return moment(kind, v)
	}

	return value
}

func moment(kind string, at time.Time) string {
	switch kind {
	case "DATE":
		return at.Format("2006-01-02")
	case "TIME":
		return at.Format("15:04:05.999999999")
	case "DATETIMEOFFSET":
		return at.Format("2006-01-02 15:04:05.999999999 -07:00")
	default:
		return at.Format("2006-01-02 15:04:05.999999999")
	}
}
