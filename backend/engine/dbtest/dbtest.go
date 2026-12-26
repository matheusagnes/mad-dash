// Package dbtest gives tests the databases that they ask the same questions to.
package dbtest

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"app/engine/lake"
	"app/engine/sqlgen"
	"app/engine/sqltext"
	"app/engine/transport"
)

// Database is one to ask the same questions to.
type Database struct {
	Name, Engine, Variable string
	// Types of the columns that are not spelled the same everywhere.
	Boolean, Datetime, Moment string
	Storage                   string // after the columns of a table
	// Tolerance is for divisions and averages only. MySQL gives them four decimals more
	// than the dividend has, so 2 / 3 is 0.6667.
	Tolerance float64
	// Old: its version has no windows, nor statistics.
	Old bool
}

// All starts with the one the others are compared to. The variables hold
// scheme://user:password@host:port/database, and one without its variable is left out.
var All = []Database{
	{Name: "sqlite", Engine: sqlgen.SQLite, Boolean: "boolean", Datetime: "datetime", Moment: "datetime", Tolerance: 1e-9},
	{Name: "postgres", Engine: sqlgen.PostgreSQL, Variable: "MD_TEST_POSTGRES",
		Boolean: "boolean", Datetime: "timestamp", Moment: "timestamptz", Tolerance: 1e-9},
	{Name: "mysql", Engine: sqlgen.MySQL, Variable: "MD_TEST_MYSQL",
		Boolean: "boolean", Datetime: "datetime(6)", Moment: "datetime(6)", Tolerance: 1e-4},
	{Name: "mariadb", Engine: sqlgen.MySQL, Variable: "MD_TEST_MARIADB",
		Boolean: "boolean", Datetime: "datetime(6)", Moment: "datetime(6)", Tolerance: 1e-4},
	{Name: "clickhouse", Engine: sqlgen.ClickHouse, Variable: "MD_TEST_CLICKHOUSE", Storage: " engine = Memory",
		Boolean: "boolean", Datetime: "DateTime64(6, 'UTC')", Moment: "DateTime64(6, 'UTC')", Tolerance: 1e-9},
	{Name: "sqlserver", Engine: sqlgen.SQLServer, Variable: "MD_TEST_SQLSERVER",
		Boolean: "bit", Datetime: "datetime2", Moment: "datetime2", Tolerance: 1e-5},
	// A PostgreSQL with redshift.sql in it, or a real one.
	{Name: "redshift", Engine: sqlgen.Redshift, Variable: "MD_TEST_REDSHIFT",
		Boolean: "boolean", Datetime: "timestamp", Moment: "timestamptz", Tolerance: 1e-9},
	{Name: "trino", Engine: sqlgen.Trino, Variable: "MD_TEST_TRINO",
		Boolean: "boolean", Datetime: "timestamp(6)", Moment: "timestamp(6) with time zone", Tolerance: 1e-9},
	{Name: "spark", Engine: sqlgen.Spark, Variable: "MD_TEST_SPARK", Storage: " USING parquet",
		Boolean: "boolean", Datetime: "timestamp", Moment: "timestamp", Tolerance: 1e-9},
	{Name: "mongodb", Engine: sqlgen.MongoDB, Variable: "MD_TEST_MONGODB",
		Boolean: "boolean", Datetime: "datetime", Moment: "datetime", Tolerance: 1e-9},
	{Name: "vertica", Engine: sqlgen.Vertica, Variable: "MD_TEST_VERTICA",
		Boolean: "boolean", Datetime: "timestamp", Moment: "timestamptz", Tolerance: 1e-9},
	{Name: "sybase", Engine: sqlgen.Sybase, Variable: "MD_TEST_SYBASE",
		Boolean: "smallint", Datetime: "bigdatetime", Moment: "bigdatetime", Tolerance: 1e-5, Old: true}, // a bit is never null
	{Name: "druid", Engine: sqlgen.Druid, Variable: "MD_TEST_DRUID",
		Boolean: "bigint", Datetime: "varchar(30)", Moment: "varchar(30)", Tolerance: 1e-9},
	// The oldest and the newest of each, because an ERP stays for many years in the one it has.
	{Name: "oracle", Engine: sqlgen.Oracle, Variable: "MD_TEST_ORACLE",
		Boolean: "number(1)", Datetime: "timestamp", Moment: "timestamp with time zone", Tolerance: 1e-9},
	{Name: "oracle23", Engine: sqlgen.Oracle, Variable: "MD_TEST_ORACLE23",
		Boolean: "number(1)", Datetime: "date", Moment: "timestamp with time zone", Tolerance: 1e-9},
	{Name: "firebird25", Engine: sqlgen.Firebird, Variable: "MD_TEST_FIREBIRD25",
		Boolean: "smallint", Datetime: "timestamp", Moment: "timestamp", Tolerance: 1e-9, Old: true},
	{Name: "firebird", Engine: sqlgen.Firebird, Variable: "MD_TEST_FIREBIRD",
		Boolean: "boolean", Datetime: "timestamp", Moment: "timestamp", Tolerance: 1e-9},
	{Name: "firebird5", Engine: sqlgen.Firebird, Variable: "MD_TEST_FIREBIRD5",
		Boolean: "boolean", Datetime: "timestamp", Moment: "timestamp with time zone", Tolerance: 1e-9},
	// The variable has the folder of an engine that is running, with its socket in engine.sock.
	{Name: "lake", Engine: sqlgen.Lake, Variable: "MD_TEST_LAKE",
		Boolean: "boolean", Datetime: "timestamp", Moment: "timestamptz", Tolerance: 1e-9},
}

// Source is how to reach it. The one of SQLite is an empty file.
func (d Database) Source(t *testing.T) transport.Source {
	t.Helper()
	if d.Variable == "" {
		path := filepath.Join(t.TempDir(), "shop.sqlite")
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}

		return transport.Source{Engine: d.Engine, Database: path}
	}
	text := os.Getenv(d.Variable)
	if text == "" {
		t.Skip("needs " + d.Variable)
	}
	if d.Engine == sqlgen.Lake {
		return transport.Source{Engine: d.Engine, Host: filepath.Join(text, "engine.sock"), Database: fmt.Sprintf("%026d", time.Now().UnixNano()), ReadOnly: true}
	}
	address, err := url.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(address.Port())
	password, _ := address.User.Password()

	return transport.Source{
		Engine: d.Engine, Host: address.Hostname(), Port: port, Database: strings.TrimPrefix(address.Path, "/"),
		Username: address.User.Username(), Password: password,
		PlainText: address.Scheme == "http", AnyCertificate: d.Engine == sqlgen.SQLServer,
	}
}

// Table makes one that is gone after the test. The columns are as in SQL, and each one says that
// it takes null, which ClickHouse leaves out otherwise.
func (d Database) Table(t *testing.T, pools *transport.Pools, source transport.Source, name, columns string, rows [][]any) {
	t.Helper()
	types := d.types(columns)
	rows = slices.Clone(rows)
	for i := range rows {
		rows[i] = slices.Clone(rows[i])
		for j, cell := range rows[i] {
			if cell != nil && types[j] == "timestamptz" {
				rows[i][j] = fmt.Sprint(cell, "+00") // whatever the zone of the session is
			}
		}
	}
	if d.Engine == sqlgen.Lake {
		d.deliver(t, source, name, columns, rows)

		return
	}
	if d.Engine == sqlgen.Druid {
		d.ingest(t, source, name, columns, rows)

		return
	}
	if d.Engine == sqlgen.MongoDB {
		names := columnNames(columns)
		documents := make([]bson.D, len(rows))
		for i, row := range rows {
			for j, cell := range row {
				documents[i] = append(documents[i], bson.E{Key: names[j], Value: document(types[j], cell)})
			}
		}
		Documents(t, source, name, documents)

		return
	}
	run := func(ctx context.Context, query string, args ...any) {
		query, args = d.Native(query, args)
		if _, err := pools.Run(ctx, source, query, args...); err != nil {
			t.Fatalf("%v\n%s\n%v", err, query, args)
		}
	}
	drop := "DROP TABLE IF EXISTS " + name
	if d.Engine == sqlgen.Sybase {
		drop = "DROP TABLE " + name
	}
	if d.upper() {
		drop = `DROP TABLE "` + name + `"`
	}
	t.Cleanup(func() {
		if _, err := pools.Run(context.Background(), source, drop); err != nil {
			t.Errorf("the table %s stays behind: %v", name, err)
		}
	})
	if d.upper() || d.Engine == sqlgen.Vertica || d.Engine == sqlgen.Sybase {
		// Every column takes null in most of them, and a statement has the values of one row.
		names := columnNames(columns)
		for i, kind := range types {
			names[i] = `"` + names[i] + `" ` + kind
			if d.Engine == sqlgen.Sybase {
				names[i] += " null"
			}
		}
		run(t.Context(), `CREATE TABLE "`+name+`" (`+strings.Join(names, ", ")+")")
		insert := `INSERT INTO "` + name + `" VALUES (?` + strings.Repeat(", ?", len(rows[0])-1) + ")"
		if d.Engine == sqlgen.Oracle { // its driver takes the values of the bare statement for lists of them
			insert = "BEGIN " + insert + "; END;"
		}
		for _, row := range rows {
			if d.Datetime == "date" {
				row = withoutFractions(row)
			}
			run(t.Context(), insert, row...)
		}

		return
	}
	if d.strict() { // which take no such words
		columns = strings.NewReplacer(" null", "", "numeric(", "decimal(").Replace(columns)
	}
	run(t.Context(), "CREATE TABLE "+name+" ("+columns+")"+d.Storage)
	for part := range slices.Chunk(rows, 50) {
		written := make([]string, len(part))
		for i, row := range part {
			marks := make([]string, len(row))
			for j, value := range row {
				marks[j] = d.mark(types[j], value)
			}
			written[i] = "(" + strings.Join(marks, ", ") + ")"
		}
		run(t.Context(), "INSERT INTO "+name+" VALUES "+strings.Join(written, ", "), slices.Concat(part...)...)
	}
}

// Documents writes a collection of MongoDB, that is gone after the test.
func Documents(t *testing.T, source transport.Source, name string, documents []bson.D) {
	t.Helper()
	asked := options.Client().SetHosts([]string{net.JoinHostPort(source.Host, strconv.Itoa(source.Port))}).SetDirect(true).
		SetAuth(options.Credential{Username: source.Username, Password: source.Password, AuthSource: "admin"})
	client, err := mongo.Connect(asked)
	if err != nil {
		t.Fatal(err)
	}
	collection := client.Database(source.Database).Collection(name)
	t.Cleanup(func() {
		if err := errors.Join(collection.Drop(context.Background()), client.Disconnect(context.Background())); err != nil {
			t.Errorf("the collection %s stays behind: %v", name, err)
		}
	})
	if _, err := collection.InsertMany(t.Context(), documents); err != nil {
		t.Fatal(err)
	}
}

// document is a value as a program that uses MongoDB would store it.
func document(kind string, cell any) any {
	text, ok := cell.(string)
	if !ok {
		return cell
	}
	for _, layout := range []string{time.DateOnly, time.DateTime} {
		if at, err := time.Parse(layout, text); err == nil && strings.HasPrefix(kind, "date") {
			return at
		}
	}
	if number, err := bson.ParseDecimal128(text); err == nil && (strings.HasPrefix(kind, "numeric") || strings.HasPrefix(kind, "decimal")) {
		return number
	}

	return cell
}

func (d Database) types(columns string) []string {
	types := strings.Split(strings.TrimSuffix(columns, " null"), " null, ")
	for i, column := range types {
		_, types[i], _ = strings.Cut(column, " ")
	}

	return types
}

func columnNames(columns string) []string {
	names := strings.Split(strings.TrimSuffix(columns, " null"), " null, ")
	for i, column := range names {
		names[i], _, _ = strings.Cut(column, " ")
	}

	return names
}

// upper: names are kept in upper case, so the ones of the tests are in quotes to stay as the
// models have them.
func (d Database) upper() bool { return d.Engine == sqlgen.Oracle || d.Engine == sqlgen.Firebird }

// strict: a text is never stored as a date, and a column does not say that it takes null.
func (d Database) strict() bool { return d.Engine == sqlgen.Trino || d.Engine == sqlgen.Spark }

// mark is where a value goes.
func (d Database) mark(kind string, value any) string {
	if text, ok := value.(string); ok && d.strict() && !strings.HasPrefix(kind, "varchar") {
		if _, err := time.Parse(time.DateOnly, text); err == nil {
			return "cast(? as date)"
		}
		if _, err := time.Parse(time.DateTime, text); err == nil {
			return "cast(? as " + d.Datetime + ")"
		}
	}

	return "?"
}

// withoutFractions is a row for the DATE of Oracle, which has whole seconds.
func withoutFractions(row []any) []any {
	row = slices.Clone(row)
	for i, value := range row {
		if text, ok := value.(string); ok {
			if at, err := time.Parse(time.DateTime, text); err == nil {
				row[i] = at.Format(time.DateTime)
			}
		}
	}

	return row
}

// Handwritten quotes the names of a statement that a person wrote, because the tables of the
// tests have names in lower case where nobody would have them.
func (d Database) Handwritten(query string) (string, error) {
	if d.Engine == sqlgen.Druid { // the dates of the tests are texts in it
		return dates.ReplaceAllStringFunc(query, func(name string) string {
			table, column, _ := strings.Cut(name, ".")

			return "time_parse(" + table + `."` + strings.Trim(column, `"`) + `")`
		}), nil
	}
	if !d.upper() {
		return query, nil
	}
	pieces, err := sqltext.Split(query, d.Engine)
	if err != nil {
		return "", err
	}
	var written strings.Builder
	for _, piece := range pieces {
		if piece.Kind == sqltext.Code {
			// After a parenthesis it is the unit of a function.
			piece.Text = strings.ReplaceAll(names.ReplaceAllString(piece.Text, `$1"$2"`), `("day"`, "(day")
		}
		written.WriteString(piece.Text)
	}

	return written.String(), nil
}

var names = regexp.MustCompile(`(\b[a-z]\.)?\b(md[0-9a-z]+_[a-z]+|id|status|total|country|customer_id|day|sold_at)\b`)

var dates = regexp.MustCompile(`"[a-z_]+"\."(day|sold_at|moment)"|\bo\.(day|sold_at)\b`)

// ingest is for Druid, where writing is a job and the rows are there some seconds after it.
func (d Database) ingest(t *testing.T, source transport.Source, name, columns string, rows [][]any) {
	t.Helper()
	address := "http://" + net.JoinHostPort(source.Host, strconv.Itoa(source.Port))
	ask := func(method, path string, body, answer any) {
		t.Helper()
		written, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		request, err := http.NewRequest(method, address+path, bytes.NewReader(written))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/json")
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		got, err := io.ReadAll(response.Body)
		if err != nil || response.StatusCode >= 300 {
			t.Fatalf("%s %s: %s %s %v", method, path, response.Status, got, err)
		}
		if answer != nil {
			if err := json.Unmarshal(got, answer); err != nil {
				t.Fatalf("%s: %v", got, err)
			}
		}
	}
	names := columnNames(columns)
	var data strings.Builder
	for _, row := range rows {
		object := map[string]any{}
		for i, cell := range row {
			switch cell {
			case true:
				cell = 1
			case false:
				cell = 0
			}
			object[names[i]] = cell
		}
		line, err := json.Marshal(object)
		if err != nil {
			t.Fatal(err)
		}
		data.Write(append(line, '\n'))
	}
	from, err := json.Marshal(map[string]string{"type": "inline", "data": data.String()})
	if err != nil {
		t.Fatal(err)
	}
	typed := make([]string, len(names))
	for i, kind := range d.types(columns) {
		is := "BIGINT"
		switch {
		case strings.HasPrefix(kind, "varchar"), strings.HasPrefix(kind, "date"):
			is = "VARCHAR"
		case strings.HasPrefix(kind, "numeric"):
			is = "DOUBLE"
		}
		names[i] = `"` + names[i] + `"`
		typed[i] = names[i] + " " + is
	}
	var job struct {
		TaskID string `json:"taskId"`
	}
	ask(http.MethodPost, "/druid/v2/sql/task", map[string]any{
		"query": fmt.Sprintf(`REPLACE INTO "%s" OVERWRITE ALL SELECT TIMESTAMP '2000-01-01 00:00:00' AS __time, %s FROM TABLE(EXTERN('%s', '{"type":"json"}')) EXTEND (%s) PARTITIONED BY ALL`,
			name, strings.Join(names, ", "), strings.ReplaceAll(string(from), "'", "''"), strings.Join(typed, ", ")),
		"context": map[string]any{"maxNumTasks": 2, "waitUntilSegmentsLoad": true},
	}, &job)
	t.Cleanup(func() { ask(http.MethodDelete, "/druid/coordinator/v1/datasources/"+name, nil, nil) })
	for started := time.Now(); ; time.Sleep(time.Second) {
		var state struct {
			Status struct {
				Status string `json:"status"`
				Error  string `json:"errorMsg"`
			} `json:"status"`
		}
		ask(http.MethodGet, "/druid/indexer/v1/task/"+job.TaskID+"/status", nil, &state)
		if state.Status.Status == "SUCCESS" {
			return
		}
		if state.Status.Status == "FAILED" || time.Since(started) > 3*time.Minute {
			t.Fatalf("the table %s: %+v", name, state)
		}
	}
}

// deliver is for the lake, where no query can write.
func (d Database) deliver(t *testing.T, source transport.Source, name, columns string, rows [][]any) {
	t.Helper()
	const run, part = "test", "part.json.gz"
	root := filepath.Dir(source.Host)
	client := lake.Dial(root, source.Host)
	t.Cleanup(func() {
		if err := client.Delete(context.WithoutCancel(t.Context()), source.Database); err != nil {
			t.Errorf("the lake of %s stays behind: %v", name, err)
		}
	})
	folder := client.Arrivals(source.Database, run+name)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	delivery := &lake.Delivery{Run: run + name, Table: name, Mode: lake.ModeReplace, Files: []string{part}, Key: []string{}, Checks: []lake.Check{}}
	names := columnNames(columns)
	var kept []lake.Column
	for i, native := range d.types(columns) {
		kind, _ := lake.TypeOf(transport.Postgres, native)
		kept = append(kept, lake.Column{Name: names[i], Type: kind, Treatment: lake.Keep})
		delivery.Columns = append(delivery.Columns, lake.Field{Name: names[i], Type: kind})
	}
	file, err := lake.Create(filepath.Join(folder, part), kept, &lake.Hider{})
	if err != nil {
		t.Fatal(err)
	}
	defer file.Discard()
	for _, row := range rows {
		for i, cell := range row {
			if number, ok := cell.(int); ok {
				row[i] = int64(number)
			}
		}
		if err := file.Add(row); err != nil {
			t.Fatal(err)
		}
	}
	if err := file.Done(); err != nil {
		t.Fatal(err)
	}
	if receipt, err := client.Deliver(t.Context(), source.Database, delivery); err != nil || !receipt.Published {
		t.Fatalf("the table %s: %+v, %v", name, receipt, err)
	}
}

// Native writes the ? marks and their values the way the transport wants them.
func (d Database) Native(query string, args []any) (string, []any) {
	const inText = "\x00" // a ? that is part of a pattern
	if pieces, err := sqltext.Split(query, d.Engine); err == nil {
		var written strings.Builder
		for _, piece := range pieces {
			if piece.Kind != sqltext.Code {
				piece.Text = strings.ReplaceAll(piece.Text, "?", inText)
			}
			written.WriteString(piece.Text)
		}
		query = written.String()
	}
	parts := strings.Split(query, "?")
	named := make([]any, len(args))
	for i, arg := range args {
		mark := "?"
		named[i] = arg
		switch d.Engine {
		case sqlgen.PostgreSQL, sqlgen.Redshift, sqlgen.MotherDuck:
			mark = fmt.Sprintf("$%d", i+1)
		case sqlgen.SQLServer:
			mark = fmt.Sprintf("@p%d", i+1)
		case sqlgen.Oracle:
			mark = fmt.Sprintf(":%d", i+1)
		case sqlgen.Spark, sqlgen.Databricks:
			mark = fmt.Sprintf(":md_p%d", i+1)
		case sqlgen.ClickHouse:
			kind, text := "Nullable(String)", fmt.Sprint(arg)
			switch arg := arg.(type) {
			case nil:
				text = `\N`
			case string:
				kind, text = "String", strings.ReplaceAll(arg, `\`, `\\`)
			case bool:
				kind = "Bool"
			case int, int64:
				kind = "Int64"
			case float64:
				kind = "Float64"
			}
			mark, named[i] = fmt.Sprintf("{p%d:%s}", i+1, kind), sql.Named(fmt.Sprintf("p%d", i+1), text)
		}
		parts[i] += mark
	}

	return strings.ReplaceAll(strings.Join(parts, ""), inText, "?"), named
}
