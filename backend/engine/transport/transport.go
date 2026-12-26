// Package transport runs queries on the databases of the customers. Each source has one
// set of connections, and one SSH tunnel when it uses one, shared by every request.
package transport

import (
	"cmp"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"sync"
	"time"
)

// The engines this package connects to.
const (
	MySQL      = "mysql"
	Postgres   = "pgsql"
	SQLite     = "sqlite"
	SQLServer  = "sqlsrv"
	ClickHouse = "clickhouse"
	BigQuery   = "bigquery"
	Snowflake  = "snowflake"
	Oracle     = "oracle"
	Firebird   = "firebird"
	Redshift   = "redshift"
	Trino      = "trino"
	Athena     = "athena"
	Databricks = "databricks"
	Spark      = "spark"
	MongoDB    = "mongodb"
	MotherDuck = "motherduck"
	Druid      = "druid"
	Vertica    = "vertica"
	Sybase     = "sybase" // SAP ASE
	Lake       = "lake"   // the copies that the product keeps
)

// Source is where a database is and how to enter.
type Source struct {
	Engine   string
	Host     string // the account for Snowflake, the workspace for Databricks, the socket for the lake
	Port     int
	Database string // the path of the file for SQLite and Firebird, the dataset for BigQuery, the service for Oracle, the catalog for Trino and Databricks, the organization for the lake
	SID      bool   // the database of Oracle has the old kind of name
	Username string // the access key for Athena, and the service principal for Databricks, or empty with the token of a person
	Password string // of the private key for Snowflake, and the token of MotherDuck

	// Identity is the cloud that vouches for this server, with no password, or empty.
	Identity string

	// ReadOnly makes the database itself refuse to write, whatever the query says. Some
	// cannot, and need the guard and a login without the right to write: in SQL Server and SAP ASE
	// what a query writes is undone, unless the query commits. Oracle and Vertica refuse to change
	// rows, and the guard is asked here about the rest. BigQuery, Snowflake, Trino, Athena, Databricks,
	// Spark and Druid have nothing of the kind, and what is asked of MongoDB can only read.
	ReadOnly bool

	// PlainText and AnyCertificate are for SQL Server and SAP ASE, and the first for ClickHouse, Trino,
	// Spark and Druid too.
	// They are encrypted and checked unless told otherwise.
	PlainText      bool
	AnyCertificate bool
	TLS            TLS // for PostgreSQL, Redshift, MySQL, Oracle, MongoDB and Vertica

	SSH *SSH

	// Credentials is the key file of the service account for BigQuery, the private key for
	// Snowflake, and the one of the certificate of the client for PostgreSQL and MySQL.
	Credentials string

	Project  string // who pays in BigQuery: the project of the key file when empty
	Location string // of the dataset in BigQuery, and the region of Athena
	MaxBytes int64  // what one query may read in BigQuery, which charges for it

	// As is the role that each query of PostgreSQL runs with, or empty for the one of the login, which
	// has to be a member of it.
	As string

	Charset   string // in Firebird: one of FirebirdCharsets, and empty to ask the database
	Schema    string // the one that PostgreSQL, Redshift and Vertica give to the user when empty, PUBLIC in Snowflake, "default" in Trino and Databricks, and the one of the user in Oracle
	Warehouse string // in Snowflake and Databricks, and the workgroup of Athena
	Results   string // where in S3 Athena leaves its answers, when the workgroup does not say
	Role      string // in Snowflake and Firebird
	SRV       bool   // the host of MongoDB is a name that has the ones of its servers in the DNS
	AuthDB    string // where MongoDB keeps the user: admin when empty

	Hidden []Hidden // from whoever asks, only in the lake
}

// Hidden is a column that is not there for whoever asks.
type Hidden struct {
	Table  string `json:"table"`
	Column string `json:"column"`
}

// SSH is a server to go through. The private key is used when there is one.
type SSH struct {
	Host       string
	Port       int
	User       string
	Password   string
	PrivateKey string
	// HostKey is the fingerprint the server must have, as in Status. Empty accepts any.
	HostKey string
}

// DialFunc opens network connections. It is where private addresses are refused.
type DialFunc func(ctx context.Context, network, address string) (net.Conn, error)

type Settings struct {
	Connect   time.Duration // to enter a database, tunnel not included
	Tunnel    time.Duration // to enter the SSH server
	Statement time.Duration // for each query
	Open      int           // connections to each source at the same time
	Idle      time.Duration // how long a source nobody uses stays connected
	Dial      DialFunc
	// Allow is asked before a source is connected, and its error is the answer of the query.
	Allow func(ctx context.Context, source Source) error
	// Enter gives what goes in the place of the password for a source with an Identity.
	Enter func(ctx context.Context, source Source) (token string, lasts time.Duration, err error)
	// Rows is where the databases that answer over HTTP stop sending. It is a second limit:
	// each query has its own.
	Rows int
	// Documents is how many of a collection of MongoDB a question may read.
	Documents int
	Size
	// Bases are other addresses for the services of the clouds, in a test.
	Bases map[string]string

	certificates *tls.Config // of the servers of the tests
}

// Size is how much of the memory of this server a query may take. Zero sets no limit.
type Size struct {
	Answer int // of all the rows: the bytes of the texts, and 8 for each cell
	// SQLite runs inside this server, and has one whole row in memory before any of it is
	// counted.
	Value   int // bytes in one value
	Columns int
}

// base is where a service is.
func (s Settings) base(address string) string { return cmp.Or(s.Bases[address], address) }

type Column struct {
	Name string
	Type string // as the database calls it; empty when it does not say
}

// Result has nil, bool, int64, float64 and string in its cells. Numbers that lose digits
// in a float64, and every date, are the text the database wrote.
type Result struct {
	Columns []Column
	Rows    [][]any
	Took    time.Duration

	size  int
	to    *sink // when the rows are not for memory
	begun bool
}

// sink takes the rows of an answer one at a time.
type sink struct {
	row   func(columns []Column, row []any) error
	begun bool
}

// stopped is the error of whoever was taking the rows, and not of the database.
type stopped struct{ err error }

func (s *stopped) Error() string { return s.err.Error() }
func (s *stopped) Unwrap() error { return s.err }

// ErrTooManyDocuments is about a collection of MongoDB with more of them than a question may read.
var ErrTooManyDocuments = errors.New("the question reads too many documents")

var errInterrupted = errors.New("the connection was lost before the last row")

// gaveUp tells whether this side ended the query.
func gaveUp(err error) bool {
	_, ok := errors.AsType[*stopped](err)

	return ok || errors.Is(err, ErrTooLarge) || errors.Is(err, ErrTooManyDocuments)
}

// add refuses the row that makes an answer larger than most. Half of an answer would be
// a wrong one, so there is none.
func (r *Result) add(row []any, most int) error {
	if r.to != nil {
		if r.size = 0; r.to.begun && !r.begun {
			return &stopped{errInterrupted} // the query was sent again
		}
		r.begun, r.to.begun = true, true
	}
	r.size += 8 * len(row)
	for _, value := range row {
		if text, ok := value.(string); ok {
			r.size += len(text)
		}
	}
	if most > 0 && r.size > most {
		return ErrTooLarge
	}
	if r.to != nil {
		if err := r.to.row(r.Columns, row); err != nil {
			return &stopped{err}
		}

		return nil
	}
	r.Rows = append(r.Rows, row)

	return nil
}

type Status struct {
	Version string
	Took    time.Duration
	// HostKey is the fingerprint of the SSH server, to compare next time.
	HostKey string
}

// ConnectError says that the database was not reached or did not let us in, so the query
// is not to blame.
type ConnectError struct{ Err error }

func (e *ConnectError) Error() string { return "connecting: " + e.Err.Error() }
func (e *ConnectError) Unwrap() error { return e.Err }

// ErrTimeout is in the error of a query that took longer than Settings.Statement.
var ErrTimeout = errors.New("the query took too long")

// ErrTooLarge is in the error of a query with an answer larger than Settings.Size.
var ErrTooLarge = errors.New("the answer is too large")

// engine is one open source. Its methods may be called at the same time.
type engine interface {
	// run may stop at a number of rows, when it is not zero. The rows go to the sink when
	// there is one, and are not in the result.
	run(ctx context.Context, query string, args []any, rows int, to *sink) (*Result, error)
	version(ctx context.Context) (string, error)
	close()
}

// Pools keeps the sources connected.
type Pools struct {
	settings Settings
	mu       sync.Mutex
	open     map[[sha256.Size]byte]*pool
	closed   bool
}

type pool struct {
	engine
	tunnel *tunnel
	users  int
	idle   *time.Timer
}

func NewPools(settings Settings) *Pools {
	if settings.Dial == nil {
		settings.Dial = (&net.Dialer{}).DialContext
	}
	settings.Open = max(settings.Open, 1)

	return &Pools{settings: settings, open: map[[sha256.Size]byte]*pool{}}
}

// Run sends one statement. Its placeholders are the ones of the database: $1 in
// PostgreSQL, Redshift and MotherDuck, @p1 in SQL Server, :1 in Oracle, :md_p1 in Databricks and Spark,
// {name:Type} with a sql.NamedArg in ClickHouse, ? in the others.
func (p *Pools) Run(ctx context.Context, source Source, query string, args ...any) (*Result, error) {
	return p.run(ctx, source, query, args, p.settings.Rows)
}

// Stream is Run for an answer that does not fit in memory: it gives each row and forgets
// it. An error of row ends the query and is the one returned. The query has to say how
// many rows it wants.
func (p *Pools) Stream(ctx context.Context, source Source, query string, args []any, row func(columns []Column, row []any) error) (*Result, error) {
	var result *Result
	err := p.use(ctx, source, func(open *pool) (err error) {
		result, err = open.run(ctx, query, args, 0, &sink{row: row})

		return err
	})
	if stopped, ok := errors.AsType[*stopped](err); ok {
		err = stopped.err
	}

	return result, err
}

func (p *Pools) run(ctx context.Context, source Source, query string, args []any, rows int) (*Result, error) {
	var result *Result
	err := p.use(ctx, source, func(open *pool) (err error) {
		result, err = open.run(ctx, query, args, rows, nil)

		return err
	})

	return result, err
}

// Explain returns how the database would run a query, in its own words. SQL Server and
// Firebird only answer that outside of a query, Oracle in a table that it writes, and the lake
// and MongoDB never, so they get an empty result.
func (p *Pools) Explain(ctx context.Context, source Source, query string, args ...any) (*Result, error) {
	switch source.Engine {
	case SQLServer, Oracle, Firebird, Sybase, Lake, MongoDB:
		return &Result{}, nil
	case Druid:
		return p.Run(ctx, source, "EXPLAIN PLAN FOR "+query, args...)
	case SQLite:
		return p.Run(ctx, source, "EXPLAIN QUERY PLAN "+query, args...)
	case Snowflake:
		return p.Run(ctx, source, "EXPLAIN USING TABULAR "+query, args...)
	case BigQuery:
		var result *Result
		err := p.use(ctx, source, func(open *pool) (err error) {
			result, err = open.engine.(*bigQuery).estimate(ctx, query, args)

			return err
		})

		return result, err
	default:
		return p.Run(ctx, source, "EXPLAIN "+query, args...)
	}
}

// Ping enters the database and says which one it is.
func (p *Pools) Ping(ctx context.Context, source Source) (*Status, error) {
	status := &Status{}
	err := p.use(ctx, source, func(open *pool) (err error) {
		started := time.Now()
		status.Version, err = open.version(ctx)
		status.Took = time.Since(started)
		if open.tunnel != nil {
			status.HostKey = open.tunnel.fingerprint()
		}

		return err
	})
	if err != nil {
		return nil, err
	}

	return status, nil
}

// Close disconnects every source. Queries still running fail.
func (p *Pools) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	for key, open := range p.open {
		p.drop(key, open)
	}
}

func (p *Pools) use(ctx context.Context, source Source, work func(*pool) error) error {
	key, open, err := p.enter(ctx, source)
	if err != nil {
		return err
	}
	defer p.leave(key, open)

	return work(open)
}

func (p *Pools) enter(ctx context.Context, source Source) (key [sha256.Size]byte, open *pool, err error) {
	// Settings that change, a password included, are another source.
	text, err := json.Marshal(source)
	if err != nil {
		return key, nil, err
	}
	key = sha256.Sum256(text)

	p.mu.Lock()
	known := p.open[key] != nil
	p.mu.Unlock()
	if !known && p.settings.Allow != nil {
		if err := p.settings.Allow(ctx, source); err != nil {
			return key, nil, err
		}
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return key, nil, errors.New("transport: the server is stopping")
	}
	open = p.open[key]
	if open == nil {
		if open, err = p.connect(source); err != nil {
			return key, nil, err
		}
		p.open[key] = open
	}
	if open.idle != nil {
		open.idle.Stop()
	}
	open.users++

	return key, open, nil
}

func (p *Pools) leave(key [sha256.Size]byte, open *pool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	open.users--
	if open.users > 0 || p.open[key] != open {
		return
	}
	open.idle = time.AfterFunc(p.settings.Idle, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		// Someone may have entered while this waited for the lock.
		if open.users == 0 && p.open[key] == open {
			p.drop(key, open)
		}
	})
}

func (p *Pools) drop(key [sha256.Size]byte, open *pool) {
	delete(p.open, key)
	if open.idle != nil {
		open.idle.Stop()
	}
	// Closing waits for the network, and nobody else should.
	go func() {
		open.close()
		if open.tunnel != nil {
			open.tunnel.close()
		}
	}()
}

// connect prepares a source. Nothing reaches the network before the first query.
func (p *Pools) connect(source Source) (*pool, error) {
	settings, open := p.settings, &pool{}
	if source.SSH != nil {
		if !Tunnels(source.Engine) {
			return nil, fmt.Errorf("transport: %s cannot be behind an SSH tunnel", source.Engine)
		}
		open.tunnel = &tunnel{server: *source.SSH, timeout: settings.Tunnel, dial: settings.Dial}
		settings.Dial = open.tunnel.Dial
		settings.Connect += settings.Tunnel
	}

	var err error
	switch source.Engine {
	case Postgres, Redshift, MotherDuck:
		open.engine, err = openPostgres(source, settings)
	case MySQL:
		open.engine, err = openMySQL(source, settings)
	case SQLite:
		open.engine, err = openSQLite(source, settings)
	case SQLServer:
		open.engine, err = openSQLServer(source, settings)
	case ClickHouse:
		open.engine, err = openClickHouse(source, settings)
	case BigQuery:
		open.engine, err = openBigQuery(source, settings)
	case Snowflake:
		open.engine, err = openSnowflake(source, settings)
	case Oracle:
		open.engine, err = openOracle(source, settings)
	case Firebird:
		open.engine, err = openFirebird(source, settings)
	case Trino:
		open.engine, err = openTrino(source, settings)
	case Athena:
		open.engine, err = openAthena(source, settings)
	case Databricks:
		open.engine, err = openDatabricks(source, settings)
	case Spark:
		open.engine, err = openSpark(source, settings)
	case MongoDB:
		open.engine, err = openMongoDB(source, settings)
	case Druid:
		open.engine, err = openDruid(source, settings)
	case Vertica:
		open.engine, err = openVertica(source, settings)
	case Sybase:
		open.engine, err = openSybase(source, settings)
	case Lake:
		open.engine, err = openLake(source, settings)
	default:
		err = fmt.Errorf("transport: %q is not a known engine", source.Engine)
	}

	return open, err
}

func (s SSH) address() string { return net.JoinHostPort(s.Host, strconv.Itoa(cmp.Or(s.Port, 22))) }

func (s Source) address(port int) string {
	return net.JoinHostPort(s.Host, strconv.Itoa(cmp.Or(s.Port, port)))
}

// Ports are the ones a server listens on when nobody says another.
var Ports = map[string]int{Postgres: 5432, MySQL: 3306, SQLServer: 1433, ClickHouse: 8443, Oracle: 1521, Firebird: 3050, Redshift: 5439, Trino: 8443, Spark: 10000, MongoDB: 27017, MotherDuck: 5432, Druid: 9088, Vertica: 5433, Sybase: 5000}

// Tunnels tells whether an engine can be behind an SSH server. A file has no address, and the
// services of a cloud are reached by a name that their certificate has.
func Tunnels(engine string) bool {
	return !slices.Contains([]string{SQLite, BigQuery, Snowflake, Athena, Databricks, MotherDuck, Lake}, engine)
}

// Address is the host and port a connection goes to first, or empty for what has no single one.
func (s Source) Address() string {
	switch {
	case s.Engine == SQLite, s.Engine == Lake, s.SRV && s.SSH == nil: // the servers of the last one are in the DNS
		return ""
	case s.SSH != nil:
		return s.SSH.address()
	case s.Engine == BigQuery:
		return "bigquery.googleapis.com:443"
	case s.Engine == Snowflake:
		return snowflakeAccount(s.Host) + snowflakeSuffix + ":443"
	case s.Engine == Athena:
		return s.athenaHost() + ":443"
	case s.Engine == Databricks:
		return databricksWorkspace(s.Host) + ":443"
	case s.Engine == ClickHouse && s.PlainText:
		return s.address(8123)
	case s.Engine == Trino && s.PlainText:
		return s.address(8080)
	case s.Engine == Druid && s.PlainText:
		return s.address(8888)
	}

	return s.address(Ports[s.Engine])
}
