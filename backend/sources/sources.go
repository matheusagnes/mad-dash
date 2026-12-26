// Package sources is the only way from the application to the databases of its customers.
// Every query passes the rules of this installation and of the organization, runs within
// limits, and stays in the history.
package sources

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"go.laravel.com/crypt"

	"app/engine/cloud"
	"app/engine/failure"
	"app/engine/network"
	"app/engine/transport"
	"app/models"
	"app/tenant"
)

// Settings are the rules of an installation.
type Settings struct {
	Connect, Tunnel, Statement time.Duration
	Size                       transport.Size // of an answer
	CellBytes                  int
	SchemaAge                  time.Duration // how long the tables of a source are remembered
	ExposeDriverErrors         bool          // to administrators only
	AllowSQLite                bool
	SQLiteRoot                 string        // where the files have to be, or empty for anywhere
	Uploads                    string        // where the product keeps the files it made
	Copies                     string        // where it keeps the copies of the rows of a source
	CopyRows                   int           // the most of one
	Lake                       string        // where the copies of whole tables are
	LakeSocket                 string        // of the engine that reads them, or empty without one
	Documents                  int           // of MongoDB that a question may read
	Export                     time.Duration // how long the query of a file may take
	BlockPrivate               bool
	IdentityHosts              []string            // see mayIdentify
	Environment                func(string) string // where the clouds say who this machine is
	BigQueryMaxBytes           int64
	Bases                      map[string]string
	Own                        []network.Source // the databases of the product itself
	// Observe is told of each query that ran, and of how many milliseconds it took when
	// that is known.
	Observe func(engine string, failed bool, took *int64)
}

// connections is how many a source gets at the same time, whatever the number of people
// looking at it.
const connections = 8

// Databases are the ones of the customers.
type Databases struct {
	settings Settings
	guard    *network.Guard
	pools    *transport.Pools
	ours     *transport.Pools // for the files of the copies, which no source may be in
	files    *transport.Pools // for the queries of the files, which take longer
	writers  *transport.Pools // for the login that writes, apart from everything that reads
	rows     int              // where some databases stop
	together flights
}

// Rows that a query of a chart never gets to: it has a limit of its own.
const mostRows = 100_000

func New(settings Settings) *Databases {
	d := &Databases{
		settings: settings,
		guard:    &network.Guard{BlockPrivate: settings.BlockPrivate, Own: settings.Own},
		rows:     max(mostRows, settings.CopyRows+1),
	}
	limits := transport.Settings{
		Connect: settings.Connect, Tunnel: settings.Tunnel, Statement: settings.Statement,
		Open: connections, Idle: 5 * time.Minute, Rows: d.rows, Documents: settings.Documents, Size: settings.Size, Bases: settings.Bases,
	}
	d.ours = transport.NewPools(limits)
	limits.Dial, limits.Allow, limits.Enter = d.guard.DialContext, d.allow, enter(cloud.New(settings.Environment))
	d.pools = transport.NewPools(limits)
	limits.Open = 2
	d.writers = transport.NewPools(limits)
	limits.Statement = settings.Export
	d.files = transport.NewPools(limits)

	return d
}

// Elsewhere are the same with other addresses for the services of the clouds, for a test.
func (d *Databases) Elsewhere(bases map[string]string) *Databases {
	settings := d.settings
	settings.Bases = bases

	return New(settings)
}

// Longest is how long a query that nobody waits for may take.
func (d *Databases) Longest() time.Duration { return d.settings.Export }

// Close disconnects everything.
func (d *Databases) Close() {
	d.pools.Close()
	d.ours.Close()
	d.files.Close()
	d.writers.Close()
}

// Check refuses a source that would not be connected to, before it is stored.
func (d *Databases) Check(ctx context.Context, source *models.DataSource) error {
	to := address(source)
	err := d.allow(ctx, to)
	if err != nil {
		return err
	}

	if err := d.leaveOthersAlone(ctx, source, to); err != nil {
		return err
	}
	if err := d.mayIdentify(ctx, to); err != nil {
		return err
	}
	if to.TLS == (transport.TLS{}) {
		return nil
	}
	if to.Credentials, err = Open(ctx, source.Credentials); err != nil {
		return err
	}
	_, err = to.Encryption()

	return err
}

func (d *Databases) allow(ctx context.Context, source transport.Source) error {
	if source.Engine == transport.Lake {
		return nil // it goes to a socket that nobody chose
	}
	if source.Engine == transport.SQLite {
		if err := d.allowFile(source.Database); err != nil {
			return err
		}
	}
	through := ""
	if source.SSH != nil {
		through = source.SSH.Host
	}

	return d.guard.CheckSource(ctx, network.Source{
		Engine: source.Engine, Host: source.Host, Database: source.Database, Through: through,
	})
}

func (d *Databases) allowFile(path string) error {
	if !d.settings.AllowSQLite {
		return invalid("SQLite data sources are disabled on this server.")
	}
	if holds(d.settings.Copies, path) || holds(d.settings.Lake, path) {
		return invalid("SQLite database path is outside the allowed directory.")
	}
	if d.settings.SQLiteRoot == "" {
		return nil
	}
	root, err := filepath.EvalSymlinks(d.settings.SQLiteRoot)
	if err != nil {
		return invalid("The configured SQLite root directory does not exist.")
	}
	file, err := filepath.EvalSymlinks(path)
	if err != nil {
		return invalid("SQLite database file was not found.")
	}
	if within, err := filepath.Rel(root, file); err != nil || !filepath.IsLocal(within) || within == "." {
		return invalid("SQLite database path is outside the allowed directory.")
	}

	return nil
}

func invalid(message string) error { return failure.New(failure.InvalidDatasource, message, nil) }

// connection is how to connect to a source, with its secrets in the clear.
func (d *Databases) connection(ctx context.Context, source *models.DataSource) (transport.Source, error) {
	to := address(source)
	if err := d.leaveOthersAlone(ctx, source, to); err != nil {
		return to, err
	}
	if err := d.mayIdentify(ctx, to); err != nil {
		return to, err
	}
	switch source.Engine {
	case transport.BigQuery:
		to.MaxBytes = cmp.Or(max(0, whole(source.Option("max_bytes_billed"))), d.settings.BigQueryMaxBytes)
	case transport.Lake:
		if d.settings.LakeSocket == "" {
			return to, invalid("This installation has no lake.")
		}
		// Nothing of it comes from what is stored: each organization has only its own.
		hidden, err := personalOf(ctx)

		return transport.Source{Engine: transport.Lake, Host: d.settings.LakeSocket, Database: tenant.Organization(ctx).ULID, ReadOnly: true, Hidden: hidden}, err
	}

	var err error
	open := func(into, stored *string) {
		if err == nil {
			*into, err = Open(ctx, stored)
		}
	}
	open(&to.Password, source.Password)
	open(&to.Credentials, source.Credentials)
	if to.SSH != nil {
		// Whoever goes back to the password leaves the key stored.
		if source.SSHUseKey && source.SSHPrivateKey != nil || source.SSHPassword == nil {
			open(&to.SSH.PrivateKey, source.SSHPrivateKey)
		} else {
			open(&to.SSH.Password, source.SSHPassword)
		}
	}

	return to, err
}

// address is where a source is, without the secrets it takes to enter.
func address(source *models.DataSource) transport.Source {
	to := transport.Source{
		Engine: source.Engine, Host: text(source.Host), Port: int(number(source.Port)), Database: text(source.Database),
		Username: text(source.Username), ReadOnly: source.ReadOnly,
		Project: option(source, "project_id"), Location: option(source, "location"),
		Identity: option(source, identityOption), Schema: option(source, "schema"), Warehouse: option(source, "warehouse"), Role: option(source, "role"),
		Results: option(source, "results"),
	}
	switch source.Engine {
	case transport.SQLite:
		if to.Database != "" {
			// A link before a ".." leads somewhere else, so what is checked is what is opened.
			to.Database = filepath.Clean(to.Database)
		}
	case transport.Oracle:
		to.SID = option(source, "name_type") == "sid"
	case transport.MongoDB:
		to.SRV, to.AuthDB = flag(source.Option("srv"), false), option(source, "auth_database")
	case transport.Firebird:
		to.Charset = option(source, "charset")
	}
	if HasSSLModes(source) {
		to.TLS = transport.TLS{Mode: option(source, "ssl_mode"), Authority: option(source, "ssl_ca"), Certificate: option(source, "ssl_cert")}
	}
	switch source.Engine {
	case transport.SQLServer, transport.Sybase:
		to.PlainText = !flag(source.Option("encrypt"), true)
		to.AnyCertificate = flag(source.Option("trust_server_certificate"), false)
	case transport.ClickHouse, transport.Trino, transport.Spark, transport.Druid:
		to.PlainText = !flag(source.Option("secure"), false)
	}
	if source.Mode == "ssh" && transport.Tunnels(source.Engine) {
		to.SSH = &transport.SSH{Host: text(source.SSHHost), Port: int(number(source.SSHPort)), User: text(source.SSHUser)}
	}

	return to
}

// HasSSLModes tells whether a source takes ssl_mode, ssl_ca and ssl_cert in its options, and
// the private key of the last one as its credentials.
func HasSSLModes(source *models.DataSource) bool {
	return slices.Contains([]string{transport.Postgres, transport.Redshift, transport.MySQL, transport.Oracle, transport.MongoDB, transport.Vertica}, source.Engine)
}

// Open reads a stored secret. Nil and empty are no secret.
func Open(ctx context.Context, stored *string) (string, error) {
	if stored == nil || *stored == "" {
		return "", nil
	}
	secret, err := crypt.DecryptString(ctx, *stored)
	if err != nil {
		return "", errors.Join(invalid("A stored secret can no longer be read. Type it again."), err)
	}

	return secret, nil
}

// Seal prepares a secret to be stored. One that did not change stays as it is stored, so
// the source does not look changed.
func Seal(ctx context.Context, secret, stored *string) (*string, error) {
	if secret == nil {
		return nil, nil
	}
	if current, err := Open(ctx, stored); err == nil && current == *secret {
		return stored, nil
	}
	sealed, err := crypt.EncryptString(ctx, *secret)

	return &sealed, err
}

func text(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}

func number(value *int64) int64 {
	if value == nil {
		return 0
	}

	return *value
}

func option(source *models.DataSource, name string) string {
	value, _ := source.Option(name).(string)

	return strings.TrimSpace(value)
}

// flag reads an option written by hand too. What cannot be understood is the fallback.
func flag(value any, fallback bool) bool {
	switch strings.ToLower(strings.TrimSpace(fmt.Sprint(value))) {
	case "true", "1", "on", "yes":
		return true
	case "false", "0", "off", "no":
		return false
	}

	return fallback
}

func whole(value any) int64 {
	var n int64
	fmt.Sscan(fmt.Sprint(value), &n)

	return n
}
