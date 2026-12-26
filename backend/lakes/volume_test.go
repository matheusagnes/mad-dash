package lakes_test

import (
	"bytes"
	"cmp"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"app/engine/transport"
	"app/models"
)

// TestVolume tells what a large table costs, from PostgreSQL to a spreadsheet, with the program and
// the engine that people install. The numbers are in docs/lake.md. MD_TEST_VOLUME_ROWS is how many
// rows, and MD_TEST_APP the program.
func TestVolume(t *testing.T) {
	rows, _ := strconv.Atoi(os.Getenv("MD_TEST_VOLUME_ROWS"))
	if rows == 0 {
		t.Skip("MD_TEST_VOLUME_ROWS is how many rows")
	}
	all := databases(t)
	at := slices.IndexFunc(all, func(d *database) bool { return d.engine == transport.Postgres })
	if at < 0 {
		t.Fatal("MD_TEST_POSTGRES is where the rows come from")
	}
	d := all[at]
	d.sell(t, rows)
	weight := d.run(t, "SELECT pg_total_relation_size('lake_volume') / 1048576").Rows[0][0]
	t.Logf("%d rows of 20 columns, which have %v MB in PostgreSQL", rows, weight)

	v := install(t, d)
	table := v.make("lake_volume", map[string]any{"mode": "changed", "changedColumn": "updated_at"})
	v.copied("the whole table", table, rows)
	v.copied("the table of customers", v.make("lake_buyers", nil), buyers)

	d.run(t, "UPDATE lake_volume SET total = total + 1, updated_at = TIMESTAMP '2026-06-01 00:00:00' WHERE id % 100 = 0")
	v.as().PostJSON(tables+"/"+table.ULID+"/runs", nil).AssertOK()
	v.copied("1% that changed", table, rows)

	lake := v.lake()
	for _, one := range []struct{ name, sql string }{
		{"the sum of each month", "SELECT date_trunc('month', sold_at) AS month, SUM(total) AS total FROM lake_volume GROUP BY 1 ORDER BY 1"},
		{"a filter", "SELECT COUNT(*) AS sales, SUM(total) AS total FROM lake_volume WHERE state = 'SP' AND status = 'paid' AND sold_at >= TIMESTAMP '2025-01-01 00:00:00'"},
		{"the first ten", "SELECT product, SUM(total) AS total FROM lake_volume GROUP BY product ORDER BY 2 DESC, 1 LIMIT 10"},
		{"how many are different", "SELECT COUNT(DISTINCT customer_id) AS customers FROM lake_volume"},
		{"a join", "SELECT b.segment, SUM(v.total) AS total FROM lake_volume v JOIN lake_buyers b ON b.id = v.customer_id GROUP BY 1 ORDER BY 1"},
	} {
		times := make([]time.Duration, 5)
		for i := range times {
			started := time.Now()
			v.as().PostJSON("/api/v1/datasources/"+lake+"/query", map[string]any{"sql": one.sql}).AssertOK()
			times[i] = time.Since(started)
		}
		first := times[0]
		slices.Sort(times)
		started := time.Now()
		d.run(t, one.sql)
		t.Logf("%s: median %v, and %v the first time. PostgreSQL took %v", one.name, brief(times[len(times)/2]), brief(first), brief(time.Since(started)))
	}
	t.Logf("the reader had %d MB", seen()["read"]>>20)

	v.export(lake, "xlsx", "SELECT * FROM lake_volume")
	v.export(lake, "csv", "SELECT * FROM lake_volume")
	v.export(lake, "pdf", "SELECT id, sold_at, city, status, quantity, total FROM lake_volume")
}

func brief(d time.Duration) time.Duration { return d.Round(time.Millisecond) }

const buyers = 100_000

// sell gives a table with the kinds of column that a shop has.
func (d *database) sell(t *testing.T, rows int) {
	t.Helper()
	d.run(t, "DROP TABLE IF EXISTS lake_volume", "DROP TABLE IF EXISTS lake_buyers",
		"CREATE TABLE lake_buyers (id INT PRIMARY KEY, segment TEXT, opened_on DATE)",
		fmt.Sprintf("INSERT INTO lake_buyers SELECT n, (ARRAY['retail', 'wholesale', 'online', 'public'])[1 + n %% 4], DATE '2020-01-01' + n %% 1500 FROM generate_series(1, %d) AS n", buyers),
		`CREATE TABLE lake_volume (id BIGINT PRIMARY KEY, customer_id INT, product INT, store INT, channel TEXT, status TEXT, state VARCHAR(2), city TEXT,
			quantity INT, price DECIMAL(12,2), discount DECIMAL(12,2), shipping DECIMAL(12,2), total DECIMAL(12,2), cost DECIMAL(12,2), weight DOUBLE PRECISION,
			gift BOOLEAN, note TEXT, reference TEXT, sold_at TIMESTAMP(6), updated_at TIMESTAMP(6))`)
	const some = 500_000
	for from := 0; from < rows; from += some {
		// What is multiplied by a large prime looks as if it had no order.
		d.run(t, fmt.Sprintf(`INSERT INTO lake_volume SELECT n, 1 + n * 7919 %% %d, 1 + n * 104729 %% 5000, 1 + n %% 40,
			(ARRAY['store', 'site', 'phone'])[1 + n %% 3], (ARRAY['paid', 'paid', 'paid', 'open', 'returned'])[1 + n %% 5],
			(ARRAY['SP', 'RJ', 'MG', 'RS', 'PR', 'SC', 'BA'])[1 + n %% 7], 'City ' || n * 31 %% 800,
			1 + n %% 9, (n * 6151 %% 90000) / 100.0, (n %% 700) / 100.0, (n %% 3000) / 100.0, (n * 6151 %% 90000) * (1 + n %% 9) / 100.0, (n * 6151 %% 60000) / 100.0,
			(n %% 10007) / 7.0, n %% 11 = 0, CASE WHEN n %% 4 = 0 THEN 'Deliver after ' || n %% 12 || ' and call before' END, md5(n::text),
			TIMESTAMP '2023-01-01' + n * 86400000 / %d * INTERVAL '1 second', TIMESTAMP '2023-01-02' + n * 86400000 / %[2]d * INTERVAL '1 second'
			FROM generate_series(%d::bigint, %d::bigint) AS n`, buyers, rows, from+1, min(from+some, rows)))
	}
	d.run(t, "ANALYZE lake_volume", "ANALYZE lake_buyers")
}

// installed is a place whose queue is worked by the program that people install.
type installed struct {
	*place
	d           *database
	environment []string
	log         bytes.Buffer
}

func install(t *testing.T, d *database) *installed {
	t.Helper()
	root, folder := os.Getenv("MD_TEST_LAKE"), t.TempDir()
	settings := map[string]string{
		"DATABASE_URL": "sqlite:" + filepath.Join(folder, "app.sqlite"), "QUEUE_CONNECTION": "database", "WORKFLOW_STORE": "database",
		"CACHE_STORE": "database", "MD_SQLITE_ROOT": folder, "MD_TYPST_PATH": os.Getenv("MD_TYPST_PATH"),
	}
	v := &installed{d: d, environment: append(os.Environ(), "APP_ENV=production", "APP_KEY=base64:MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=",
		"APP_URL=http://localhost", "MD_LAKE_ROOT="+root, "MD_LAKE_SOCKET="+filepath.Join(root, "engine.sock"))}
	for name, value := range settings {
		v.environment = append(v.environment, name+"="+value)
	}
	if err := v.command("migrate", "--force").Run(); err != nil {
		t.Fatalf("%v\n%s", err, &v.log)
	}
	v.place = settle(t, d, settings)

	return v
}

func (v *installed) command(arguments ...string) *exec.Cmd {
	made := exec.Command(os.Getenv("MD_TEST_APP"), arguments...)
	made.Env, made.Stdout, made.Stderr = v.environment, &v.log, &v.log

	return made
}

// work has a worker until something is done, and tells what it took.
func (v *installed) work(what string, done func() bool) {
	v.t.Helper()
	folder := filepath.Join(os.Getenv("MD_TEST_LAKE"), v.ana.Organization.ULID, "arrivals")
	started, most, arrived := time.Now(), map[string]int64{}, int64(0)
	worker := v.command("queue:work", "--concurrency=2", "--sleep=1")
	if err := worker.Start(); err != nil {
		v.t.Fatal(err)
	}
	defer func() {
		worker.Process.Kill()
		worker.Wait()
	}()
	for !done() {
		if time.Since(started) > 45*time.Minute {
			v.t.Fatalf("%s did not end\n%s", what, &v.log)
		}
		time.Sleep(200 * time.Millisecond)
		for role, had := range seen() {
			most[role] = max(most[role], had)
		}
		most["the server"] = max(most["the server"], memory(worker.Process.Pid))
		arrived = max(arrived, weigh(folder))
	}
	took := brief(time.Since(started))
	var parts []string
	for _, role := range slices.Sorted(maps.Keys(most)) {
		parts = append(parts, fmt.Sprintf("%s %d MB", role, most[role]>>20))
	}
	v.t.Logf("%s: %v. Memory: %s. On the way: %d MB", what, took, strings.Join(parts, ", "), arrived>>20)
	if most["the server"] > 300<<20 {
		v.t.Errorf("the server had %d MB for %s", most["the server"]>>20, what)
	}
}

func (v *installed) copied(what string, table models.LakeTableSummary, rows int) {
	v.t.Helper()
	v.work(what, func() bool {
		table = v.show(table)
		switch table.LastRun.Status {
		case models.LakePublished:
			return true
		case models.LakeFailed, models.LakeHeld:
			v.t.Fatalf("%s: %+v\n%s", what, table.LastRun, &v.log)
		}

		return false
	})
	if *table.Rows != int64(rows) {
		v.t.Fatalf("%s: %d rows, and not %d", what, *table.Rows, rows)
	}
	if table.SourceTable == "lake_volume" {
		const same = "SELECT COUNT(*), CAST(SUM(id) AS DECIMAL(38,0)), CAST(SUM(total * 100) AS DECIMAL(38,0)), COUNT(note), COUNT(DISTINCT city) FROM lake_volume"
		cells := v.d.run(v.t, same).Rows[0]
		if got, want := v.query(same), fmt.Sprintf("%v|%v|%v|%v|%v", cells...); got != want {
			v.t.Errorf("%s: got %s, and not %s", what, got, want)
		}
	}
	v.t.Logf("it read %d rows, and the lake has %d MB", table.LastRun.RowsRead, weigh(filepath.Join(os.Getenv("MD_TEST_LAKE"), v.ana.Organization.ULID, "published"))>>20)
}

func (v *installed) lake() string {
	v.t.Helper()
	for _, source := range data[[]models.DataSourceSummary](v.t, v.as().Get("/api/v1/datasources").AssertOK()) {
		if source.Engine == models.LakeEngine {
			return source.ULID
		}
	}
	v.t.Fatal("there is no data source for the lake")

	return ""
}

func (v *installed) export(lake, format, statement string) {
	v.t.Helper()
	card := data[struct {
		ULID string `json:"ulid"`
	}](v.t, v.as().PostJSON("/api/v1/widgets", map[string]any{"name": format, "kind": "sql", "dataSourceUlid": lake, "spec": map[string]any{
		"sql": statement, "display": map[string]any{"type": "table"},
	}}).AssertStatus(http.StatusCreated)).ULID
	file := data[models.ExportSummary](v.t, v.as().PostJSON("/api/v1/widgets/"+card+"/exports", map[string]any{"format": format}).AssertStatus(http.StatusAccepted))
	v.work("a file in "+format, func() bool {
		file = data[models.ExportSummary](v.t, v.as().Get("/api/v1/exports/"+file.ULID).AssertOK())

		return file.Status == models.ExportReady || file.Status == models.ExportFailed
	})
	if file.Status != models.ExportReady {
		v.t.Errorf("%s: %+v\n%s", format, file, &v.log)
	}
	v.t.Logf("%s has %d rows and %d MB", format, file.Rows, file.Bytes>>20)
}

// seen is the most memory that each process of the engine had, by its role, and Typst.
func seen() map[string]int64 {
	most := map[string]int64{}
	found, _ := filepath.Glob("/proc/[0-9]*/cmdline")
	for _, path := range found {
		written, err := os.ReadFile(path)
		if err != nil {
			continue // it ended
		}
		words := strings.Split(string(written), "\x00")
		process, _ := strconv.Atoi(filepath.Base(filepath.Dir(path)))
		switch filepath.Base(words[0]) {
		case "mad-lake":
			role := cmp.Or(words[1], "serve")
			most[role] = max(most[role], memory(process))
		case "typst":
			most["typst"] = max(most["typst"], memory(process))
		}
	}

	return most
}

// weigh is what the files of a folder have. The ones that go away while it looks do not count.
func weigh(folder string) (total int64) {
	_ = filepath.WalkDir(folder, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return nil
		}
		if file, err := entry.Info(); err == nil {
			total += file.Size()
		}

		return nil
	})

	return total
}
