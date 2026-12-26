package transport

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgproto3"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type postgres struct {
	pool      *pgxpool.Pool
	readOnly  bool
	engine    string
	before    []string // statements of the transaction, that come before the query
	end       string
	statement time.Duration
	answer    int
	types     *pgtype.Map
}

func openPostgres(source Source, settings Settings) (engine, error) {
	if source.Engine == MotherDuck { // it has one user, and is only on the internet
		source.Username, source.TLS.Mode = "postgres", VerifyFull
	}
	encryption, err := source.Encryption()
	if err != nil {
		return nil, err
	}
	// The driver only learns from this whether to go on without encryption.
	mode := Require
	if encryption == nil || source.TLS.mode() == Prefer {
		mode = source.TLS.mode()
	}
	address := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(source.Username, source.Password),
		Host:     source.address(Ports[source.Engine]),
		Path:     "/" + source.Database,
		RawQuery: url.Values{"sslmode": {mode}, "application_name": {"mad-dash"}}.Encode(),
	}
	configuration, err := pgxpool.ParseConfig(address.String())
	if err != nil {
		// The message of the driver repeats the address, password included.
		return nil, errors.New("transport: the address of the PostgreSQL server is not valid")
	}
	connection := configuration.ConnConfig
	// Otherwise an empty one is looked up in the files of whoever runs this server.
	connection.Password = source.Password
	connection.TLSConfig = encryption
	connection.ConnectTimeout = settings.Connect
	connection.DialFunc = pgconn.DialFunc(settings.Dial)
	// Names are resolved by who dials: the tunnel, or the guard against private addresses.
	connection.LookupFunc = func(_ context.Context, host string) ([]string, error) { return []string{host}, nil }
	if settings.Answer > 0 {
		// A row is whole in memory before any of it is counted.
		connection.BuildFrontend = func(r io.Reader, w io.Writer) *pgproto3.Frontend {
			frontend := pgproto3.NewFrontend(r, w)
			frontend.SetMaxBodyLen(settings.Answer + 1<<20)

			return frontend
		}
	}
	timeout := "SET LOCAL statement_timeout = " + strconv.FormatInt(settings.Statement.Milliseconds(), 10)
	opened := &postgres{
		readOnly: source.ReadOnly, engine: source.Engine, end: "COMMIT",
		// The guard reads the query before the server does, and both must see the same strings.
		before:    []string{"BEGIN", timeout, "SET LOCAL standard_conforming_strings = on"},
		statement: settings.Statement, answer: settings.Answer, types: pgtype.NewMap(),
	}
	if source.ReadOnly {
		opened.before[0], opened.end = "BEGIN READ ONLY", "ROLLBACK"
	}
	if source.Schema != "" && source.Engine != MotherDuck {
		opened.before = append(opened.before, `SET LOCAL search_path = "`+strings.ReplaceAll(source.Schema, `"`, `""`)+`"`)
	}
	switch source.Engine {
	case Redshift: // it has no such setting, and the guard has dialects for both ways to read them
		opened.before[2] = "SET LOCAL timezone = 'UTC'"
	case MotherDuck:
		// DuckDB answers there, and takes no settings. What a query writes is undone.
		opened.before = []string{"BEGIN"}
		connection.RuntimeParams["options"] = "--attach_mode=single"
	}
	if source.As != "" {
		opened.before = append(opened.before, "SET LOCAL ROLE "+doubleQuoted(source.As))
	}
	if source.Identity != "" {
		configuration.BeforeConnect = func(ctx context.Context, each *pgx.ConnConfig) (err error) {
			each.Password, _, err = settings.Enter(ctx, source)

			return err
		}
	}
	configuration.MaxConns = int32(settings.Open)
	configuration.MaxConnIdleTime = settings.Idle
	if opened.pool, err = pgxpool.NewWithConfig(context.Background(), configuration); err != nil {
		return nil, err
	}

	return opened, nil
}

// run sends the query inside a transaction, all in one trip to the server. That way
// nothing a query changes in the session, such as with set_config, reaches the next one,
// and it works behind a PgBouncer that shares sessions.
func (p *postgres) run(ctx context.Context, query string, args []any, _ int, to *sink) (*Result, error) {
	values := make([][]byte, len(args))
	for i, arg := range args {
		text, err := text(arg)
		if err != nil {
			return nil, fmt.Errorf("parameter %d: %w", i+1, err)
		}
		values[i] = text
	}
	types := make([]uint32, len(args)) // zero lets the query give the type
	if p.engine == MotherDuck {
		for i, arg := range args {
			types[i] = duckType(arg)
		}
	}
	for {
		result, lost, err := p.once(ctx, query, values, types, to)
		if lost {
			// The others of the pool are from the same moment, and probably gone too.
			p.pool.Reset()
			result, _, err = p.once(ctx, query, values, types, to)
		}
		if !untyped(err, types) {
			return result, err
		}
	}
}

var parameterNumber = regexp.MustCompile(`\$([0-9]+)`)

// untyped makes text of a parameter that nothing in the query gives a type to, such as the
// first of "$1 IS NULL OR country = $2". It says whether there was one.
func untyped(err error, types []uint32) bool {
	refused := (*pgconn.PgError)(nil)
	if !errors.As(err, &refused) || refused.Code != "42P18" {
		return false
	}
	found := parameterNumber.FindStringSubmatch(refused.Message)
	if found == nil {
		return false
	}
	number, err := strconv.Atoi(found[1])
	if err != nil || number < 1 || number > len(types) || types[number-1] != 0 {
		return false
	}
	types[number-1] = pgtype.TextOID

	return true
}

// once also says whether the connection was lost and the query can be sent again.
func (p *postgres) once(ctx context.Context, query string, values [][]byte, types []uint32, to *sink) (result *Result, lost bool, err error) {
	pooled, err := p.pool.Acquire(ctx)
	if err != nil {
		return nil, false, &ConnectError{err}
	}
	defer pooled.Release()
	connection := pooled.Conn().PgConn()

	batch := &pgconn.Batch{}
	for _, statement := range p.before {
		batch.ExecParams(statement, nil, nil, nil, nil)
	}
	batch.ExecParams(query, values, types, nil, nil)
	batch.ExecParams(p.end, nil, nil, nil, nil)

	// The server stops the query first, and says why.
	limited, cancel := context.WithTimeout(ctx, p.statement+time.Second)
	defer cancel()
	started := time.Now()
	result, err = p.read(cancel, connection.ExecBatch(limited, batch), to)
	if gaveUp(err) {
		return nil, false, err
	}
	if err != nil {
		lost = connection.IsClosed() && limited.Err() == nil && (p.readOnly || pgconn.SafeToRetry(err))
		if !connection.IsClosed() {
			connection.Exec(limited, "ROLLBACK").Close()
		}
		canceled := (*pgconn.PgError)(nil)
		if ctx.Err() == nil && (limited.Err() != nil || errors.As(err, &canceled) && canceled.Code == "57014") {
			err = fmt.Errorf("%w: %w", ErrTimeout, err)
		}

		return nil, lost, err
	}
	result.Took = time.Since(started)

	return result, false, nil
}

// read cancels a query that it gives up on: closing the results would wait for all of them.
func (p *postgres) read(cancel func(), results *pgconn.MultiResultReader, to *sink) (*Result, error) {
	defer results.Close()
	result := &Result{to: to}
	for statement := 0; results.NextResult(); statement++ {
		reader := results.ResultReader()
		if statement != len(p.before) {
			continue
		}
		fields := reader.FieldDescriptions()
		result.Columns = p.header(fields).Columns
		for reader.NextRow() {
			if err := result.add(postgresRow(fields, reader.Values()), p.answer); err != nil {
				cancel()

				return nil, err
			}
		}
	}
	err := results.Close()
	if _, ok := errors.AsType[*pgproto3.ExceededMaxBodyLenErr](err); ok {
		err = fmt.Errorf("%w: %w", ErrTooLarge, err)
	}

	return result, err
}

func (p *postgres) header(fields []pgconn.FieldDescription) *Result {
	result := &Result{Columns: make([]Column, len(fields))}
	for i, field := range fields {
		result.Columns[i].Name = field.Name
		if p.engine == Redshift && field.DataTypeOID == superOID {
			result.Columns[i].Type = "SUPER"
		}
		if known, ok := p.types.TypeForOID(field.DataTypeOID); ok {
			result.Columns[i].Type = strings.ToUpper(known.Name)
		}
	}

	return result
}

func postgresRow(fields []pgconn.FieldDescription, values [][]byte) []any {
	row := make([]any, len(fields))
	for i, value := range values {
		row[i] = postgresValue(fields[i].DataTypeOID, value)
	}

	return row
}

// duckType is for a query that does not give one to its parameters.
func duckType(arg any) uint32 {
	switch arg.(type) {
	case bool:
		return pgtype.BoolOID
	case int, int64:
		return pgtype.Int8OID
	case float64:
		return pgtype.Float8OID
	}

	return pgtype.TextOID
}

// superOID is the type of Redshift for JSON.
const superOID = 4000

func postgresValue(oid uint32, value []byte) any {
	if value == nil {
		return nil
	}
	text := string(value)
	switch oid {
	case pgtype.BoolOID:
		return text == "t"
	case pgtype.Int2OID, pgtype.Int4OID, pgtype.Int8OID, pgtype.OIDOID:
		if number, err := strconv.ParseInt(text, 10, 64); err == nil {
			return number
		}
	case pgtype.Float4OID, pgtype.Float8OID:
		if number, err := strconv.ParseFloat(text, 64); err == nil && !math.IsNaN(number) && !math.IsInf(number, 0) {
			return number
		}
	}

	return text
}

func (p *postgres) version(ctx context.Context) (string, error) {
	if p.engine != Postgres { // the version that they announce is the one of a PostgreSQL
		result, err := p.run(ctx, "SELECT version()", nil, 0, nil)
		if err != nil {
			return "", err
		}
		text := fmt.Sprint(result.Rows[0][0])
		if _, own, found := strings.Cut(text, "Redshift "); found {
			text = own
		}

		return text, nil
	}
	connection, err := p.pool.Acquire(ctx)
	if err != nil {
		return "", &ConnectError{err}
	}
	defer connection.Release()

	return connection.Conn().PgConn().ParameterStatus("server_version"), connection.Ping(ctx)
}

func (p *postgres) close() { p.pool.Close() }

// text writes a parameter for the server to read in the type the query gives it, so that
// "2026-12-25" is a date next to a date.
func text(value any) ([]byte, error) {
	switch v := value.(type) {
	case nil:
		return nil, nil
	case string:
		return []byte(v), nil
	case bool:
		return strconv.AppendBool(nil, v), nil
	case int:
		return strconv.AppendInt(nil, int64(v), 10), nil
	case int64:
		return strconv.AppendInt(nil, v, 10), nil
	case float64:
		return strconv.AppendFloat(nil, v, 'g', -1, 64), nil
	default:
		return nil, fmt.Errorf("a %T cannot be sent to the database", value)
	}
}
