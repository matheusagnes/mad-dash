package lakes_test

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/engine/transport"
	"app/lakes"
	"app/models"
	"app/tests"
)

// These have the engine that people install and the databases that people have. MD_TEST_LAKE is
// the folder of the engine, with its socket in engine.sock.

type database struct {
	name, engine, address string
	pools                 *transport.Pools
	source                transport.Source
}

func databases(t *testing.T) []*database {
	t.Helper()
	if os.Getenv("MD_TEST_LAKE") == "" {
		t.Skip("MD_TEST_LAKE is the folder of an engine that is running")
	}
	var found []*database
	for _, one := range []database{
		{name: "MySQL", engine: transport.MySQL, address: os.Getenv("MD_TEST_MYSQL")},
		{name: "MariaDB", engine: transport.MySQL, address: os.Getenv("MD_TEST_MARIADB")},
		{name: "PostgreSQL", engine: transport.Postgres, address: os.Getenv("MD_TEST_POSTGRES")},
		{name: "SQL Server", engine: transport.SQLServer, address: os.Getenv("MD_TEST_SQLSERVER")},
		{name: "ClickHouse", engine: transport.ClickHouse, address: os.Getenv("MD_TEST_CLICKHOUSE")},
	} {
		if one.address == "" {
			continue
		}
		at, err := url.Parse(one.address)
		if err != nil {
			t.Fatal(err)
		}
		port, _ := strconv.Atoi(at.Port())
		password, _ := at.User.Password()
		one.source = transport.Source{Engine: one.engine, Host: at.Hostname(), Port: port, Username: at.User.Username(), Password: password, Database: strings.Trim(at.Path, "/")}
		one.source.PlainText, one.source.AnyCertificate = one.engine == transport.ClickHouse, one.engine == transport.SQLServer
		one.pools = transport.NewPools(transport.Settings{Connect: 10 * time.Second, Statement: 10 * time.Minute, Open: 2, Idle: time.Minute})
		t.Cleanup(one.pools.Close)
		found = append(found, &one)
	}
	if len(found) == 0 {
		t.Fatal("there is no database to copy")
	}

	return found
}

func (d *database) run(t *testing.T, statements ...string) *transport.Result {
	t.Helper()
	var last *transport.Result
	for _, statement := range statements {
		var err error
		if last, err = d.pools.Run(t.Context(), d.source, statement); err != nil {
			t.Fatalf("%s: %v\n%s", d.name, err, statement)
		}
	}

	return last
}

func (d *database) options() map[string]any {
	if d.engine == transport.SQLServer {
		return map[string]any{"trust_server_certificate": true}
	}

	return nil
}

// place is an organization with one of the databases.
type place struct {
	t      *testing.T
	client *laraveltest.Client
	ana    tests.Person
	source string
}

func settle(t *testing.T, d *database, variables map[string]string) *place {
	t.Helper()
	root := os.Getenv("MD_TEST_LAKE")
	settings := map[string]string{"MD_LAKE_SOCKET": filepath.Join(root, "engine.sock"), "MD_LAKE_ROOT": root, "MD_SESSION_IDLE_MINUTES": "100000"}
	for name, value := range variables {
		settings[name] = value
	}
	client := tests.New(t, settings)
	p := &place{t: t, client: client, ana: tests.Join(t, client, "ana@example.com", models.Owner, nil)}
	made := p.as().PostJSON("/api/v1/datasources", map[string]any{
		"name": d.name, "engine": d.engine, "mode": "direct", "host": d.source.Host, "port": d.source.Port,
		"database": d.source.Database, "username": d.source.Username, "password": d.source.Password, "readOnly": true,
		"options": d.options(),
	}).AssertStatus(http.StatusCreated)
	p.source = data[models.DataSourceSummary](t, made).ULID

	return p
}

func (p *place) as() *laraveltest.Client { return p.client.WithToken(p.ana.Token) }

// make copies a table with all of its columns as they are.
func (p *place) make(table string, more map[string]any) models.LakeTableSummary {
	p.t.Helper()
	offer := data[lakes.Offer](p.t, p.as().Get("/api/v1/lake/datasources/"+p.source+"/table?table="+table).AssertOK())
	columns := []any{}
	for _, column := range offer.Columns {
		columns = append(columns, map[string]any{"name": column.Name, "treatment": "keep"})
	}
	wish := map[string]any{"dataSourceUlid": p.source, "sourceTable": table, "label": table, "mode": "whole", "columns": columns}
	for name, value := range more {
		wish[name] = value
	}

	return data[models.LakeTableSummary](p.t, p.as().PostJSON(tables, wish).AssertStatus(http.StatusCreated))
}

func (p *place) show(table models.LakeTableSummary) models.LakeTableSummary {
	p.t.Helper()

	return data[models.LakeTableSummary](p.t, p.as().Get(tables+"/"+table.ULID).AssertOK())
}

// query asks the engine, as the lake will be read.
func (p *place) query(sql string) string {
	p.t.Helper()
	answer, err := p.ask(sql)
	if err != nil {
		p.t.Fatal(err)
	}

	return answer
}

func (p *place) ask(sql string) (string, error) {
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "unix", filepath.Join(os.Getenv("MD_TEST_LAKE"), "engine.sock"))
	}}}
	body, err := json.Marshal(map[string]any{"sql": sql, "params": []any{}, "limit": 1000})
	if err != nil {
		return "", err
	}
	response, err := client.Post("http://lake/lakes/"+p.ana.Organization.ULID+"/query", "application/json", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	var answer struct {
		Rows    [][]jsontext.Value `json:"rows"`
		Message string             `json:"message"`
	}
	if err := json.UnmarshalRead(response.Body, &answer); err != nil {
		return "", err
	}
	if response.StatusCode != http.StatusOK {
		return "refused: " + answer.Message, nil
	}
	var lines []string
	for _, row := range answer.Rows {
		cells := make([]string, len(row))
		for i, cell := range row {
			switch cell.Kind() {
			case 'n':
				cells[i] = "<nil>"
			case '"':
				if err := json.Unmarshal(cell, &cells[i]); err != nil {
					return "", err
				}
			default:
				cells[i] = string(cell) // a number with all of its digits
			}
		}
		lines = append(lines, strings.Join(cells, "|"))
	}

	return strings.Join(lines, "\n"), nil
}

func (p *place) copy(table models.LakeTableSummary, body map[string]any) models.LakeTableSummary {
	p.t.Helper()
	p.as().PostJSON(tables+"/"+table.ULID+"/runs", body).AssertOK()

	return p.finish(table)
}

// finish goes on with the copy of a table, one part after another.
func (p *place) finish(table models.LakeTableSummary) models.LakeTableSummary {
	p.t.Helper()
	for range 100 {
		if table = p.show(table); last(table) != "reading" {
			break
		}
		wake(p.t, p.client)
	}

	return table
}

// The values where a type is most often lost on the way.
var awkward = map[string][]string{
	transport.MySQL: {
		"DROP TABLE IF EXISTS lake_types",
		"SET SESSION sql_mode = ''",
		`CREATE TABLE lake_types (id BIGINT UNSIGNED PRIMARY KEY, small TINYINT, price DECIMAL(38,10), words VARCHAR(100), day DATE, at DATETIME(6), hour TIME, ok BOOLEAN, rate DOUBLE, kind ENUM('a','b'), extra JSON, picture BLOB) CHARACTER SET utf8mb4`,
		`INSERT INTO lake_types VALUES
			(18446744073709551615, -128, 1234567890123456789012345678.0123456789, 'ação "x" \\ 日本 🙂\nnew line', '2024-02-29', '2024-02-29 23:59:59.123456', '-100:20:30', 1, 0.1, 'b', '{"a": 1}', x'FF00'),
			(1, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL),
			(2, 0, -0.0000000001, '', '1000-01-01', '1000-01-01 00:00:00', '00:00:00', 0, -1e300, 'a', '[]', '')`,
	},
	transport.Postgres: {
		"DROP TABLE IF EXISTS lake_types",
		`CREATE TABLE lake_types (id NUMERIC(20,0) PRIMARY KEY, small SMALLINT, price NUMERIC(38,10), words TEXT, day DATE, at TIMESTAMP(6), hour TIME, ok BOOLEAN, rate DOUBLE PRECISION, kind UUID, extra JSONB, picture BYTEA, moment TIMESTAMPTZ)`,
		`INSERT INTO lake_types VALUES
			(18446744073709551615, -128, 1234567890123456789012345678.0123456789, E'ação "x" \\ 日本 🙂\nnew line', '2024-02-29', '2024-02-29 23:59:59.123456', '10:20:30', true, 0.1, '00000000-0000-0000-0000-000000000001', '{"a": 1}', '\xFF00', '2024-02-29 20:59:59.123456-03'),
			(1, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL),
			(2, 0, -0.0000000001, '', '1000-01-01', '1000-01-01 00:00:00', '00:00:00', false, 'NaN', '00000000-0000-0000-0000-000000000002', '[]', '', 'infinity')`,
	},
	transport.SQLServer: {
		"DROP TABLE IF EXISTS lake_types",
		`CREATE TABLE lake_types (id DECIMAL(20,0) PRIMARY KEY, small SMALLINT, price DECIMAL(38,10), words NVARCHAR(100), day DATE, at DATETIME2(6), hour TIME(0), ok BIT, rate FLOAT, kind UNIQUEIDENTIFIER, extra NVARCHAR(MAX), picture VARBINARY(10), moment DATETIMEOFFSET(6), code VARCHAR(20), version ROWVERSION)`,
		`INSERT INTO lake_types (id, small, price, words, day, at, hour, ok, rate, kind, extra, picture, moment, code) VALUES
			(18446744073709551615, -128, 1234567890123456789012345678.0123456789, N'ação "x" \ 日本 🙂' + NCHAR(10) + N'new line', '2024-02-29', '2024-02-29 23:59:59.123456', '10:20:30', 1, 0.1, '00000000-0000-0000-0000-000000000001', '{"a": 1}', 0xFF00, '2024-02-29 20:59:59.123456 -03:00', 'ação'),
			(1, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL),
			(2, 0, -0.0000000001, '', '1000-01-01', '1000-01-01 00:00:00', '00:00:00', 0, -1e300, '00000000-0000-0000-0000-000000000002', '[]', 0x, '1000-01-01 00:00:00 +00:00', '')`,
	},
	transport.ClickHouse: {
		"DROP TABLE IF EXISTS lake_types",
		`CREATE TABLE lake_types (id UInt64, small Nullable(Int16), price Nullable(Decimal(38, 10)), words Nullable(String), day Nullable(Date32), at Nullable(DateTime64(6)), hour Nullable(String), ok Nullable(Bool), rate Nullable(Float64), kind Nullable(UUID), extra Nullable(String), moment Nullable(DateTime64(3, 'America/Sao_Paulo'))) ENGINE = ReplacingMergeTree ORDER BY id`,
		`INSERT INTO lake_types VALUES
			(18446744073709551615, -128, 1234567890123456789012345678.0123456789, 'ação "x" \\ 日本 🙂\nnew line', '2024-02-29', '2024-02-29 23:59:59.123456', '10:20:30', true, 0.1, '00000000-0000-0000-0000-000000000001', '{"a": 1}', '2024-02-29 20:59:59.123'),
			(1, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL),
			(2, 0, -0.0000000001, 'old', '1900-01-01', '1900-01-01 00:00:00', '00:00:00', false, -1e300, NULL, '[]', NULL)`,
		`INSERT INTO lake_types VALUES (2, 0, -0.0000000001, '', '1900-01-01', '1900-01-01 00:00:00', '00:00:00', false, -1e300, NULL, '[]', NULL)`,
	},
}

func TestValuesArriveAsTheyWere(t *testing.T) {
	for _, d := range databases(t) {
		t.Run(d.name, func(t *testing.T) {
			d.run(t, slices.DeleteFunc(slices.Clone(awkward[d.engine]), func(statement string) bool { return strings.HasPrefix(statement, "SET ") })...)
			p := settle(t, d, nil)
			table := p.show(p.make("lake_types", nil))
			if last(table) != "published" || *table.Rows != 3 {
				t.Fatalf("%s: %+v", last(table), table.LastRun)
			}
			got := p.query("SELECT CAST(id AS VARCHAR), small, CAST(price AS VARCHAR), words, CAST(day AS VARCHAR), CAST(\"at\" AS VARCHAR), hour, CAST(ok AS INTEGER), rate, extra FROM lake_types ORDER BY id")
			want := []string{
				"1|<nil>|<nil>|<nil>|<nil>|<nil>|<nil>|<nil>|<nil>|<nil>",
				"2|0|-0.0000000001||1000-01-01|1000-01-01 00:00:00|00:00:00|0|-1e+300|[]",
				"18446744073709551615|-128|1234567890123456789012345678.0123456789|ação \"x\" \\ 日本 🙂\nnew line|2024-02-29|2024-02-29 23:59:59.123456|-100:20:30|1|0.1|{\"a\": 1}",
			}
			switch d.engine {
			case transport.Postgres:
				want[1] = strings.Replace(want[1], "-1e+300", "<nil>", 1)
			case transport.ClickHouse: // which has no day before that one
				want[1] = strings.ReplaceAll(want[1], "1000-", "1900-")
			}
			if d.engine != transport.MySQL {
				want[2] = strings.Replace(want[2], "-100:", "10:", 1)
				if moment := p.query("SELECT epoch_ms(moment) FROM lake_types WHERE small = -128"); moment != "1709251199123" {
					t.Errorf("the moment is %s", moment)
				}
			}
			if d.name == "MariaDB" {
				got = strings.ReplaceAll(got, `{"a":1}`, `{"a": 1}`)
			}
			if got != strings.Join(want, "\n") {
				t.Errorf("got\n%s\nand not\n%s", got, strings.Join(want, "\n"))
			}
		})
	}
}

// grow gives a table of sales with so many rows.
func (d *database) grow(t *testing.T, table string, rows int) {
	t.Helper()
	columns := "(id BIGINT PRIMARY KEY, customer INT, total DECIMAL(12,2), state VARCHAR(2), updated_at TIMESTAMP(6) NULL)"
	switch d.engine {
	case transport.SQLServer:
		columns = strings.Replace(columns, "TIMESTAMP", "DATETIME2", 1)
	case transport.ClickHouse:
		columns = "(id Int64, customer Int32, total Decimal(12, 2), state Nullable(String), updated_at Nullable(DateTime64(6))) ENGINE = ReplacingMergeTree ORDER BY id"
	}
	d.run(t, "DROP TABLE IF EXISTS "+table, "CREATE TABLE "+table+" "+columns)
	const some = 100_000
	for from := 0; from < rows; from += some {
		to := min(from+some, rows)
		numbers := fmt.Sprintf("SELECT g AS n FROM generate_series(%d, %d) AS g", from+1, to)
		day := "TIMESTAMP '2026-01-01 00:00:00' + n * INTERVAL '1 second'"
		total := "(n % 100000) / 100.0"
		switch d.engine {
		case transport.SQLServer:
			numbers = fmt.Sprintf("SELECT value AS n FROM GENERATE_SERIES(CAST(%d AS BIGINT), CAST(%d AS BIGINT))", from+1, to)
			day = "DATEADD(second, n, CAST('2026-01-01' AS datetime2(6)))"
		case transport.ClickHouse:
			numbers = fmt.Sprintf("SELECT toInt64(number) + %d AS n FROM numbers(%d)", from+1, to-from)
			day, total = "toDateTime64('2026-01-01 00:00:00', 6) + toIntervalSecond(n)", "CAST(n % 100000 AS Decimal(12, 2)) / 100"
		case transport.MySQL:
			digit := "(SELECT 0 AS d UNION ALL SELECT 1 UNION ALL SELECT 2 UNION ALL SELECT 3 UNION ALL SELECT 4 UNION ALL SELECT 5 UNION ALL SELECT 6 UNION ALL SELECT 7 UNION ALL SELECT 8 UNION ALL SELECT 9)"
			numbers = fmt.Sprintf("SELECT %d + a.d + 10 * b.d + 100 * c.d + 1000 * e.d + 10000 * f.d AS n FROM %[2]s a, %[2]s b, %[2]s c, %[2]s e, %[2]s f", from+1, digit)
			day = "TIMESTAMP('2026-01-01 00:00:00') + INTERVAL n SECOND"
		}
		d.run(t, fmt.Sprintf("INSERT INTO %s SELECT n, n %% 5000, %s, CASE n %% 3 WHEN 0 THEN 'SP' WHEN 1 THEN 'RS' ELSE NULL END, %s FROM (%s) AS numbers WHERE n <= %d", table, total, day, numbers, to))
	}
}

// sums say whether two tables have the same rows, without looking at each one. They are whole
// numbers, which everybody writes in the same way.
const sums = "SELECT COUNT(*), COUNT(DISTINCT id), CAST(SUM(id) AS DECIMAL(38,0)), CAST(SUM(total * 100) AS DECIMAL(38,0)), COUNT(state), CAST(SUM(id * customer) AS DECIMAL(38,0)) FROM "

func (d *database) sums(t *testing.T, table string) string {
	t.Helper()
	if d.engine == transport.ClickHouse {
		table += " FINAL"
	}
	cells := []string{}
	for _, cell := range d.run(t, sums+table).Rows[0] {
		cells = append(cells, fmt.Sprint(cell))
	}

	return strings.Join(cells, "|")
}

func TestOnlyWhatChangedOfARealDatabase(t *testing.T) {
	for _, d := range databases(t) {
		t.Run(d.name, func(t *testing.T) {
			d.grow(t, "lake_sales", 60_000)
			p := settle(t, d, nil)
			table := p.show(p.make("lake_sales", map[string]any{"mode": "changed", "changedColumn": "updated_at"}))
			if got, want := p.query(sums+"lake_sales"), d.sums(t, "lake_sales"); last(table) != "published" || got != want {
				t.Fatalf("%s: got %s, and not %s", last(table), got, want)
			}
			update := "UPDATE lake_sales SET total = 7, updated_at = '2026-02-01 00:00:00' WHERE id % 1000 = 0"
			if d.engine == transport.ClickHouse { // a row that comes later with the same key takes the place of the one from before
				update = "INSERT INTO lake_sales SELECT id, customer, 7, state, toDateTime64('2026-02-01 00:00:00', 6) FROM lake_sales WHERE id % 1000 = 0"
			}
			d.run(t, update,
				"INSERT INTO lake_sales VALUES (90001, 1, 1, 'SP', '2026-02-01 00:00:00'), (90002, 1, 1, 'SP', '2026-02-01 00:00:00')",
				"INSERT INTO lake_sales VALUES (90003, 1, 1, 'SP', NULL), (90004, 1, 1, NULL, NULL)",
				"DELETE FROM lake_sales WHERE id % 777 = 0")
			// After a week it also looks for what was deleted, and for what has no date.
			p.client.Travel(8 * 24 * time.Hour)
			table = p.copy(table, nil)
			if got, want := p.query(sums+"lake_sales"), d.sums(t, "lake_sales"); last(table) != "published" || got != want {
				t.Fatalf("%s: got %s, and not %s", last(table), got, want)
			}
			runs := data[[]models.LakeRunSummary](t, p.as().Get(tables+"/"+table.ULID+"/runs").AssertOK())
			for _, run := range runs {
				if run.Kind == models.LakeChanged && run.RowsRead > 5000 {
					t.Errorf("it read %d rows to copy 62", run.RowsRead)
				}
			}
		})
	}
}

// Keys that a database orders in one way and compares in another, or that lose digits on the way.
func TestNoPageSkipsARow(t *testing.T) {
	const rows = 60
	for _, d := range databases(t) {
		t.Run(d.name, func(t *testing.T) {
			kinds := []string{"z", "a", "m"}
			tables := map[string]string{
				"lake_big":     "(id BIGINT UNSIGNED PRIMARY KEY, v INT)",
				"lake_decimal": "(id DECIMAL(20,0) PRIMARY KEY, v INT)",
				"lake_kinds":   "(kind ENUM('z','a','m'), id BIGINT UNSIGNED, v INT, PRIMARY KEY (kind, id))",
				"lake_words":   "(kind VARCHAR(10), id DECIMAL(20,0), v INT, PRIMARY KEY (kind, id))",
			}
			switch d.engine {
			case transport.SQLServer:
				// Its order is another one for each kind of text, and for the ones that are not text.
				kinds = []string{"a-b", "ab", "A_b"}
				tables = map[string]string{
					"lake_big":     "(id DECIMAL(20,0) PRIMARY KEY, v INT)",
					"lake_words":   "(kind VARCHAR(10), id DECIMAL(20,0), v INT, PRIMARY KEY (kind, id))",
					"lake_unicode": "(kind NVARCHAR(10), id DECIMAL(20,0), v INT, PRIMARY KEY (kind, id))",
					"lake_guids":   "(id DECIMAL(20,0), v INT, guid UNIQUEIDENTIFIER DEFAULT NEWID() PRIMARY KEY)",
				}
			case transport.ClickHouse:
				// The first one has no order that ends a page, as many rows have the same kind.
				tables = map[string]string{
					"lake_kinds":  "(kind LowCardinality(String), id UInt64, v Int32) ENGINE = MergeTree ORDER BY kind",
					"lake_words":  "(kind String, id UInt64, v Int32) ENGINE = MergeTree ORDER BY (kind, id)",
					"lake_big":    "(id UInt64, v Int32) ENGINE = MergeTree ORDER BY id",
					"lake_heaped": "(id UInt64, v Int32) ENGINE = MergeTree ORDER BY tuple()",
				}
			case transport.Postgres:
				d.run(t, "DROP TABLE IF EXISTS lake_kinds", "DROP TYPE IF EXISTS lake_kind", "CREATE TYPE lake_kind AS ENUM ('z', 'a', 'm')")
				tables["lake_big"] = "(id NUMERIC(20,0) PRIMARY KEY, v INT)"
				tables["lake_kinds"] = "(kind lake_kind, id NUMERIC(20,0), v INT, PRIMARY KEY (kind, id))"
			}
			for name, columns := range tables {
				insert := "INSERT INTO " + name + " (id, v) VALUES "
				if strings.Contains(columns, "kind") {
					insert = "INSERT INTO " + name + " (kind, id, v) VALUES "
				}
				for i := range rows {
					// The same number in floating point, two by two.
					id := strconv.FormatUint(9223372036854775900+uint64(i), 10)
					if i > 0 {
						insert += ", "
					}
					if strings.Contains(columns, "kind") {
						insert += fmt.Sprintf("('%s', %s, %d)", kinds[i%3], id, i)
					} else {
						insert += fmt.Sprintf("(%s, %d)", id, i)
					}
				}
				d.run(t, "DROP TABLE IF EXISTS "+name, "CREATE TABLE "+name+" "+columns, insert)
			}
			p := settle(t, d, map[string]string{"MD_LAKE_PART_ROWS": "7"})
			for name := range tables {
				table := p.finish(p.make(name, nil))
				const count = "SELECT COUNT(*), COUNT(DISTINCT v), SUM(CAST(id AS DECIMAL(38,0))) FROM "
				cells := d.run(t, count+name).Rows[0]
				if got, want := p.query(count+name), fmt.Sprintf("%v|%v|%v", cells...); last(table) != "published" || got != want {
					t.Errorf("%s: %s, with %s, and not %s", name, last(table), got, want)
				}
			}
		})
	}
}

// TestKillingAnythingLosesAndRepeatsNothing has the program that people install, killed again and
// again while it copies, and the engine too. MD_TEST_APP is the program, and MD_TEST_LAKE_KILL
// a command that kills the engine and starts it again.
func TestKillingAnythingLosesAndRepeatsNothing(t *testing.T) {
	program := os.Getenv("MD_TEST_APP")
	if program == "" {
		t.Skip("MD_TEST_APP is the program")
	}
	rows := 1_000_000
	if asked, err := strconv.Atoi(os.Getenv("MD_TEST_LAKE_ROWS")); err == nil {
		rows = asked
	}
	for _, d := range databases(t) {
		t.Run(d.name, func(t *testing.T) {
			d.grow(t, "lake_many", 1000)
			root := os.Getenv("MD_TEST_LAKE")
			settings := map[string]string{
				"DATABASE_URL": "sqlite:" + filepath.Join(t.TempDir(), "app.sqlite"), "QUEUE_CONNECTION": "database", "WORKFLOW_STORE": "database",
				"CACHE_STORE": "database", "MD_LAKE_PART_ROWS": strconv.Itoa(rows / 10),
			}
			environment := append(os.Environ(), "APP_ENV=production", "APP_KEY=base64:MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=",
				"APP_URL=http://localhost", "MD_LAKE_ROOT="+root, "MD_LAKE_SOCKET="+filepath.Join(root, "engine.sock"))
			for name, value := range settings {
				environment = append(environment, name+"="+value)
			}
			log := new(bytes.Buffer)
			command := func(arguments ...string) *exec.Cmd {
				made := exec.Command(program, arguments...)
				made.Env, made.Stdout, made.Stderr = environment, log, log

				return made
			}
			if err := command("migrate", "--force").Run(); err != nil {
				t.Fatalf("%v\n%s", err, log)
			}
			p := settle(t, d, settings)
			table := p.make("lake_many", nil)

			most := int64(0)
			kills := map[string]int{}
			work := func(until func(run *models.LakeRun) bool) {
				t.Helper()
				worker := command("queue:work", "--concurrency=2", "--sleep=1")
				if err := worker.Start(); err != nil {
					t.Fatal(err)
				}
				defer func() {
					most = max(most, memory(worker.Process.Pid))
					worker.Process.Kill()
					worker.Wait()
				}()
				for late := time.Now().Add(5 * time.Minute); ; {
					run, err := model.Query[models.LakeRun]().OrderByDesc("id").First(p.client.Context())
					if err != nil {
						t.Fatal(err)
					}
					if until(&run) {
						return
					}
					if time.Now().After(late) {
						t.Fatalf("it stopped at %s %v with %d rows\n%s", run.Status, run.Error, run.RowsRead, log)
					}
					time.Sleep(20 * time.Millisecond)
				}
			}
			published := func(run *models.LakeRun) bool {
				if run.Status == models.LakeFailed {
					t.Fatalf("it failed: %s\n%s", *run.Error, log)
				}

				return run.Status == models.LakePublished
			}
			work(published)
			before := p.query(sums + "lake_many")
			d.grow(t, "lake_many", rows)
			after := d.sums(t, "lake_many")
			p.as().PostJSON(tables+"/"+table.ULID+"/runs", nil).AssertOK()

			// Somebody looks all the time, and only sees one version or the other.
			seen, stop, looking := map[string]int{}, make(chan struct{}), sync.WaitGroup{}
			looking.Go(func() {
				for {
					select {
					case <-stop:
						return
					case <-time.After(50 * time.Millisecond):
					}
					// While the engine is dead nobody answers, or the one that starts says so.
					if got, err := p.ask(sums + "lake_many"); err == nil && !strings.HasPrefix(got, "refused: The engine") {
						seen[got]++
					}
				}
			})
			// What a killed worker had is taken again after a minute.
			for _, at := range []int64{0, int64(rows / 10), int64(rows / 2)} {
				work(func(run *models.LakeRun) bool { return run.Status == models.LakeReading && run.RowsRead >= at })
				time.Sleep(200 * time.Millisecond)
				kills["reading"]++
				if err := command("workflow:recover").Run(); err != nil {
					t.Fatalf("%v\n%s", err, log)
				}
			}
			work(func(run *models.LakeRun) bool {
				return run.Status == models.LakePublishing || run.Status == models.LakePublished
			})
			kills["publishing"]++
			if restart := os.Getenv("MD_TEST_LAKE_KILL"); restart != "" {
				if said, err := exec.Command("sh", "-c", restart).CombinedOutput(); err != nil {
					t.Fatalf("%v: %s", err, said)
				}
				kills["engine"]++
			}
			if err := command("workflow:recover").Run(); err != nil {
				t.Fatalf("%v\n%s", err, log)
			}
			work(published)
			if got := p.query(sums + "lake_many"); got != after {
				t.Errorf("got %s, and not %s", got, after)
			}
			close(stop)
			looking.Wait()
			t.Logf("whoever looked saw the old version %d times", seen[before])
			for got, times := range seen {
				if got != before && got != after {
					t.Errorf("%d times it was neither the old version nor the new one: %s", times, got)
				}
			}
			if seen[before] == 0 {
				t.Error("nobody saw the old version, so this proves nothing")
			}
			if left, _ := filepath.Glob(filepath.Join(root, p.ana.Organization.ULID, "arrivals", "*", "*")); len(left) > 0 {
				t.Errorf("there are files left: %v", left)
			}
			t.Logf("%s: %d rows, killed %v, and the worker had %d MB at most", d.name, rows, kills, most>>20)
			if most > 300<<20 {
				t.Errorf("the worker had %d MB", most>>20)
			}
		})
	}
}

// memory is the most that a process had, where Linux tells it.
func memory(process int) int64 {
	status, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", process))
	if err != nil {
		return 0
	}
	for line := range strings.Lines(string(status)) {
		if fields := strings.Fields(line); len(fields) > 1 && fields[0] == "VmHWM:" {
			kilobytes, _ := strconv.ParseInt(fields[1], 10, 64)

			return kilobytes << 10
		}
	}

	return 0
}

func TestAPersonIsErasedForGood(t *testing.T) {
	lakes.SayFarewellIn(t, time.Second) // the request does the work of the queue here
	for _, d := range databases(t) {
		if d.engine == transport.ClickHouse {
			continue // it only differs in how the table is made
		}
		t.Run(d.name, func(t *testing.T) {
			d.run(t, "DROP TABLE IF EXISTS lake_people", "CREATE TABLE lake_people (id BIGINT PRIMARY KEY, email VARCHAR(100), cpf VARCHAR(20), words VARCHAR(200))",
				"INSERT INTO lake_people VALUES (1, 'Aaaa.first@example.com', '52998224725', 'x'), (2, 'bia@example.com', '11144477735', 'aaaa.first@example.com called'), (3, 'caio@example.com', '39053344705', 'y')")
			p := settle(t, d, nil)
			table := p.finish(p.make("lake_people", map[string]any{"columns": []any{
				map[string]any{"name": "id", "treatment": "keep"}, map[string]any{"name": "email", "treatment": "keep", "personal": "email"},
				map[string]any{"name": "cpf", "treatment": "code", "personal": "document"}, map[string]any{"name": "words", "treatment": "keep"},
			}}))
			const rows = "SELECT id FROM lake_people ORDER BY id"
			if last(table) != "published" || p.query(rows) != "1\n2\n3" {
				t.Fatalf("%s: %s", last(table), p.query(rows))
			}
			found := data[lakes.Trace](t, p.as().PostJSON("/api/v1/lake/people/search", map[string]any{"values": []string{"aaaa.FIRST@example.com", "529.982.247-25"}}).AssertOK())
			if len(found.Places) != 2 || len(found.Mentions) != 1 || found.Mentions[0].Rows != 1 {
				t.Fatalf("%+v", found)
			}
			erase := func(column, value string) {
				t.Helper()
				p.as().PostJSON(erasures, map[string]any{"values": []string{value}, "places": []any{map[string]any{"tableUlid": table.ULID, "column": column}}}).AssertStatus(http.StatusAccepted)
				if done := data[[]models.LakeErasureSummary](t, p.as().Get(erasures).AssertOK())[0]; done.Status != models.LakeErased || done.Columns[0].Rows != 1 {
					t.Fatalf("%+v", done)
				}
			}
			erase("email", "aaaa.first@example.com")
			erase("cpf", "390.533.447-05")
			if got := p.query(rows); got != "2" {
				t.Errorf("the lake has %q", got)
			}

			// A lake from a backup, which has them again: here it is copied by somebody who does not know.
			ctx := p.client.Context()
			list := p.client.Command("mad-dash:lake-erasures").AssertSuccessful().Stdout
			if count, err := model.Query[models.LakeErasure]().Delete(ctx); err != nil || count != 2 {
				t.Fatal(count, err)
			}
			p.copy(table, map[string]any{"whole": true})
			if got := p.query(rows); got != "1\n2\n3" {
				t.Fatalf("the backup has %q", got)
			}
			file := filepath.Join(t.TempDir(), "list")
			if err := os.WriteFile(file, []byte(list), 0o600); err != nil {
				t.Fatal(err)
			}
			p.client.Command("mad-dash:lake-erase-again --list " + file).AssertSuccessful()
			if got := p.query(rows); got != "2" {
				t.Errorf("after the backup the lake has %q", got)
			}
			p.copy(table, map[string]any{"whole": true})
			if got := p.query(rows); got != "2" {
				t.Errorf("a copy brought back %q", got)
			}
		})
	}
}

// The engine itself takes the column away, whatever a program writes.
func TestAProgramDoesNotReadWhatIsPersonal(t *testing.T) {
	d := databases(t)[0]
	d.run(t, "DROP TABLE IF EXISTS lake_readers", "CREATE TABLE lake_readers (id BIGINT PRIMARY KEY, email VARCHAR(100), city VARCHAR(20))",
		"INSERT INTO lake_readers VALUES (1, 'ana@example.com', 'Recife'), (2, 'bia@example.com', 'Natal')")
	p := settle(t, d, nil)
	if table := p.finish(p.make("lake_readers", nil)); last(table) != "published" {
		t.Fatal(last(table))
	}
	token := data[struct {
		Token string `json:"token"`
	}](t, p.as().PostJSON("/api/v1/mcp/tokens", map[string]any{"name": "Program"}).AssertStatus(http.StatusCreated)).Token
	asks := func(statement string) string {
		return p.client.WithToken(token).PostJSON("/mcp/v1", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{
			"name": "query_lake", "arguments": map[string]any{"sql": statement},
		}}).AssertOK().Body
	}
	for _, statement := range []string{"SELECT * FROM lake_readers", "SELECT r FROM lake_readers r"} {
		if got := asks(statement); !strings.Contains(got, "Recife") || strings.Contains(got, "@example.com") {
			t.Errorf("%s gave %s", statement, got)
		}
	}
	for _, statement := range []string{"SELECT email FROM lake_readers", "SELECT id FROM lake_readers WHERE email LIKE 'a%'", "SELECT max(email) FROM lake_readers"} {
		if got := asks(statement); !strings.Contains(got, `"isError":true`) || strings.Contains(got, "@example.com") {
			t.Errorf("%s gave %s", statement, got)
		}
	}
	if got := p.query("SELECT count(email) FROM lake_readers"); got != "2" {
		t.Errorf("the table has %s", got)
	}

	// What the rehearsal of a backup counts.
	if tables, rows, err := lakes.Verify(p.client.Context()); err != nil || tables != 1 || rows != 2 {
		t.Errorf("%d tables with %d rows, %v", tables, rows, err)
	}
	if _, err := model.Query[models.LakeTable]().Update(p.client.Context(), db.Values{"rows": 3}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := lakes.Verify(p.client.Context()); err == nil || strings.Contains(err.Error(), "lake_readers") {
		t.Errorf("a table that lost a row gives %v", err)
	}
}
