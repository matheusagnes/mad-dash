package lakes_test

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"database/sql"
	"encoding/json/v2"
	"fmt"
	"io"
	"maps"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"
	"go.laravel.com/workflow"

	_ "modernc.org/sqlite"

	"app/audit"
	"app/engine/lake"
	"app/lakes"
	"app/models"
	"app/tenant"
	"app/tests"
)

// engine is the least that ../../lake does, in memory. What it promises is tested there, and
// with the real one in real_test.go.
type engine struct {
	root string

	mu       sync.Mutex
	tables   map[string][]map[string]any // by organization/table
	columns  map[string][]lake.Field     // of the last delivery of each one
	receipts map[string]*lake.Receipt
	past     map[string]version // by organization/table/run
	got      []lake.Delivery
	tidied   []lake.Tidying
	cleared  int
	dropped  []string
	signs    []string // that were looked for
	moved    []string // organization/place
	emptied  []string
	lost     []string // tables without some of their files, until all of their rows come
	// refuse is answered to the next deliveries, one each.
	refuse []lake.Failure
	// during is what happens while the next delivery is on its way.
	during func()

	questions int
	broken    string // what a question that fails has in its text
}

type version struct {
	rows    []map[string]any
	columns []lake.Field
}

func start(t *testing.T) (*engine, map[string]string) {
	t.Helper()
	// The name of a socket cannot be long.
	folder, err := os.MkdirTemp("/tmp", "lake")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(folder) })
	e := &engine{root: filepath.Join(folder, "root"), tables: map[string][]map[string]any{}, columns: map[string][]lake.Field{}, receipts: map[string]*lake.Receipt{}, past: map[string]version{}}
	listener, err := net.Listen("unix", filepath.Join(folder, "s"))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthy", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"temporary":{"limit":2048,"free":4096,"enough":true}}`)
	})
	mux.HandleFunc("POST /lakes/{lake}/order", e.order)
	mux.HandleFunc("POST /lakes/{lake}/query", e.query)
	server := &httptest.Server{Listener: listener, Config: &http.Server{Handler: mux}}
	server.Start()
	t.Cleanup(server.Close)

	return e, map[string]string{"MD_LAKE_SOCKET": filepath.Join(folder, "s"), "MD_LAKE_ROOT": e.root}
}

func (e *engine) order(w http.ResponseWriter, r *http.Request) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var order struct {
		Deliver *lake.Delivery `json:"deliver"`
		Tidy    *lake.Tidying  `json:"tidy"`
		Drop    string         `json:"drop"`
		Clear   bool           `json:"clear"`
		Look    *lake.Erasure  `json:"look"`
		Erase   *lake.Erasure  `json:"erase"`
		Move    string         `json:"move"`
		Empty   bool           `json:"empty"`
		Lost    bool           `json:"lost"`
	}
	if err := json.UnmarshalRead(r.Body, &order); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)

		return
	}
	home := r.PathValue("lake")
	if during := e.during; during != nil && order.Deliver != nil {
		e.during = nil
		during()
	}
	var answer any
	switch {
	case order.Tidy != nil:
		e.tidied = append(e.tidied, *order.Tidy)
		if order.Tidy.Versions == 0 {
			clear(e.past)
		}
	case order.Clear:
		e.cleared++
	case (order.Move != "" || order.Empty) && len(e.refuse) > 0:
		w.WriteHeader(http.StatusServiceUnavailable)
		answer, e.refuse = e.refuse[0], e.refuse[1:]
	case order.Move != "":
		e.moved = append(e.moved, home+"/"+order.Move)
		answer = lake.Moved{Moved: true, Tables: 1}
	case order.Empty:
		e.emptied = append(e.emptied, home)
	case order.Lost:
		answer = append([]string{}, e.lost...)
	case order.Deliver != nil && slices.Contains(e.lost, order.Deliver.Table) && (order.Deliver.Mode != lake.ModeReplace || len(order.Deliver.Of) > 0):
		w.WriteHeader(http.StatusUnprocessableEntity)
		answer = lake.Failure{Code: lake.Lost, Message: "a file is not there"}
	case order.Look != nil:
		answer = e.erase(home, order.Look.Signs, false)
	case order.Erase != nil && len(e.refuse) == 0:
		answer = e.erase(home, order.Erase.Signs, true)
	case order.Drop != "":
		e.dropped = append(e.dropped, order.Drop)
		delete(e.tables, home+"/"+order.Drop)
	case len(e.refuse) > 0:
		w.WriteHeader(http.StatusUnprocessableEntity)
		answer, e.refuse = e.refuse[0], e.refuse[1:]
	case order.Deliver.Mode == lake.ModeBack:
		if version, ok := e.past[home+"/"+order.Deliver.Table+"/"+order.Deliver.Version]; ok {
			at := home + "/" + order.Deliver.Table
			e.got = append(e.got, *order.Deliver)
			e.tables[at], e.columns[at] = version.rows, version.columns
			e.past[at+"/"+order.Deliver.Run] = version
			answer = &lake.Receipt{Published: true, Rows: int64(len(version.rows)), Bytes: 10}
		} else {
			w.WriteHeader(http.StatusUnprocessableEntity)
			answer = lake.Failure{Code: lake.Gone, Message: "it is gone"}
		}
	default:
		if receipt := e.deliver(home, order.Deliver); receipt != nil {
			answer = receipt
		} else {
			w.WriteHeader(http.StatusUnprocessableEntity)
			answer = lake.Failure{Code: lake.Repeated}
		}
	}
	json.MarshalWrite(w, answer)
}

func (e *engine) erase(home string, signs []lake.Sign, gone bool) *lake.Erased {
	found := &lake.Erased{Rows: make([]int64, len(signs)), Left: map[string]int64{}}
	for _, sign := range signs {
		e.signs = append(e.signs, sign.Value)
	}
	for at, rows := range e.tables {
		table := strings.TrimPrefix(at, home+"/")
		e.tables[at] = slices.DeleteFunc(rows, func(row map[string]any) bool {
			is := false
			for i, sign := range signs {
				if sign.Table == table && row[sign.Column] != nil && strings.ToLower(strings.TrimSpace(fmt.Sprint(row[sign.Column]))) == sign.Value {
					found.Rows[i]++
					is = true
				}
			}

			return is && gone
		})
		found.Left[table] = int64(len(e.tables[at]))
	}

	return found
}

func (e *engine) deliver(home string, d *lake.Delivery) *lake.Receipt {
	if done := e.receipts[d.Run]; done != nil {
		again := *done
		again.Repeated = true

		return &again
	}
	e.got = append(e.got, *d)
	e.lost = slices.DeleteFunc(e.lost, func(name string) bool { return name == d.Table })
	folder := filepath.Join(e.root, home, "arrivals", d.Run)
	var arrived []map[string]any
	for _, name := range d.Files {
		file, err := os.Open(filepath.Join(folder, name))
		if err != nil {
			panic(err)
		}
		plain, err := gzip.NewReader(file)
		if err != nil {
			panic(err)
		}
		lines := bufio.NewScanner(plain)
		for lines.Scan() {
			var row map[string]any
			if err := json.Unmarshal(lines.Bytes(), &row); err != nil {
				panic(err)
			}
			arrived = append(arrived, row)
		}
		file.Close()
	}
	keyOf := func(row map[string]any) string {
		text := ""
		for _, name := range d.Key {
			text += fmt.Sprint(row[name], "|")
		}

		return text
	}
	if d.Strict {
		seen := map[string]bool{}
		for _, row := range arrived {
			if seen[keyOf(row)] || slices.ContainsFunc(d.Key, func(name string) bool { return row[name] == nil }) {
				return nil
			}
			seen[keyOf(row)] = true
		}
	}
	at := home + "/" + d.Table
	had, now := e.tables[at], arrived
	if d.Mode == lake.ModeReplace && len(d.Of) > 0 {
		now = append(slices.DeleteFunc(slices.Clone(had), func(row map[string]any) bool {
			for name, value := range d.Of {
				if row[name] != value {
					return false
				}
			}

			return true
		}), arrived...)
	}
	if d.Mode == lake.ModeWindow {
		had = slices.DeleteFunc(slices.Clone(had), func(row map[string]any) bool {
			at := fmt.Sprint(row[d.Period.Column])

			return at >= d.Period.From && at < d.Period.To
		})
	}
	if d.Mode == lake.ModeUpdate || d.Mode == lake.ModeKeep || d.Mode == lake.ModeWindow {
		come := map[string]map[string]any{}
		for _, row := range arrived {
			come[keyOf(row)] = row
		}
		now = nil
		for _, row := range had {
			if latest, ok := come[keyOf(row)]; ok && d.Mode != lake.ModeKeep {
				now = append(now, latest)
				delete(come, keyOf(row))
			} else if ok == (d.Mode == lake.ModeKeep) {
				now = append(now, row)
			}
		}
		if d.Mode != lake.ModeKeep {
			now = slices.AppendSeq(now, maps.Values(come))
		}
	}
	missing := int64(0)
	if d.Missing != "" {
		missing = e.missing(home, d, had, arrived, keyOf)
	}
	receipt := &lake.Receipt{Published: true, Missing: missing, Rows: int64(len(now)), Arrived: int64(len(arrived)), Bytes: 10}
	for _, check := range d.Checks {
		ok, found := true, int64(0)
		switch check.Kind {
		case "drop":
			ok = int64(len(had)-len(now))*100 <= int64(len(had))*check.Limit
		case "rows":
			found = int64(len(now))
			ok = found >= check.Limit
		case "filled":
			for _, row := range now {
				if slices.ContainsFunc(check.Columns, func(name string) bool { return row[name] == nil }) {
					found++
				}
			}
			ok = found == 0
		}
		receipt.Checks = append(receipt.Checks, lake.Checked{ID: check.ID, OK: ok, Found: found})
		receipt.Published = receipt.Published && (ok || !check.Holds || d.Anyway)
	}
	if receipt.Published {
		e.tables[at], e.columns[at], e.receipts[d.Run] = now, d.Columns, receipt
		e.past[at+"/"+d.Run] = version{now, d.Columns}
		os.RemoveAll(folder)
	}

	return receipt
}

// has are the values of a column of a published table, in order.
// missing leaves the keys that are not in the table, as the real one does.
func (e *engine) missing(home string, d *lake.Delivery, had, arrived []map[string]any, keyOf func(map[string]any) string) (count int64) {
	there, newest := map[string]bool{}, ""
	for _, row := range had {
		there[keyOf(row)] = true
		if at, ok := row[d.Newest].(string); ok {
			newest = max(newest, at)
		}
	}
	folder := filepath.Join(e.root, home, "arrivals", d.Missing)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		panic(err)
	}
	file, err := os.Create(filepath.Join(folder, lake.MissingFile))
	if err != nil {
		panic(err)
	}
	defer file.Close()
	lines := gzip.NewWriter(file)
	defer lines.Close()
	for _, row := range arrived {
		if at, ok := row[d.Newest].(string); there[keyOf(row)] || ok && at > newest {
			continue
		}
		count++
		key := map[string]string{}
		for _, name := range d.Key {
			key[name] = fmt.Sprint(row[name])
		}
		text, _ := json.Marshal(key)
		lines.Write(append(text, '\n'))
	}

	return count
}

func (e *engine) has(home, table, column string) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	values := []string{}
	for _, row := range e.tables[home+"/"+table] {
		values = append(values, fmt.Sprint(row[column]))
	}
	slices.Sort(values)

	return strings.Join(values, " ")
}

// files are the ones that are on the way.
func (e *engine) files() []string {
	found, _ := filepath.Glob(filepath.Join(e.root, "*", "arrivals", "*", "*"))

	return found
}

// shop is an organization with a database that can be copied.
type shop struct {
	t             *testing.T
	client        *laraveltest.Client
	engine        *engine
	ana, eva, bia tests.Person
	source        models.DataSource
}

const (
	tables  = "/api/v1/lake/tables"
	created = `CREATE TABLE orders (id INTEGER PRIMARY KEY, customer TEXT, email TEXT, cpf TEXT, total DECIMAL(10,2), photo BLOB, updated_at DATETIME);
		INSERT INTO orders VALUES
			(1, 'Ana', 'ana@example.com', '529.982.247-25', 10.5, x'00', '2026-01-01 10:00:00'),
			(2, 'Bia', 'bia@example.com', '111.444.777-35', 20, NULL, '2026-01-02 10:00:00'),
			(3, NULL, NULL, '390.533.447-05', NULL, NULL, '2026-01-03 10:00:00');
		CREATE TABLE notes (words TEXT); INSERT INTO notes VALUES ('one'), ('two')`
)

func open(t *testing.T, variables map[string]string) *shop {
	t.Helper()
	e, settings := start(t)
	settings["MD_SQLITE_ROOT"] = filepath.Dir(t.TempDir())
	settings["MD_SESSION_IDLE_MINUTES"] = "100000" // some tests take weeks
	maps.Copy(settings, variables)
	client := tests.New(t, settings)
	client.TravelTo(time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC))
	s := &shop{t: t, client: client, engine: e}
	s.ana = tests.Join(t, client, "ana@example.com", models.Owner, nil)
	s.eva = tests.Join(t, client, "eva@example.com", models.Editor, &s.ana.Organization)
	s.bia = tests.Join(t, client, "bia@example.com", models.Owner, nil)
	s.source = s.database(s.ana, "Shop")

	return s
}

func (s *shop) database(of tests.Person, name string) models.DataSource {
	s.t.Helper()
	source := models.DataSource{
		OrganizationID: of.Organization.ID, Name: name, Engine: "sqlite", Mode: "direct", ReadOnly: true, Status: "unknown",
		Database: new(filepath.Join(s.t.TempDir(), "shop.sqlite")),
	}
	if err := model.Create(s.client.Context(), &source); err != nil {
		s.t.Fatal(err)
	}
	s.exec(source, created)

	return source
}

func (s *shop) exec(source models.DataSource, statement string) {
	s.t.Helper()
	file, err := sql.Open("sqlite", *source.Database)
	if err != nil {
		s.t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.Exec(statement); err != nil {
		s.t.Fatal(err)
	}
}

func (s *shop) as(person tests.Person) *laraveltest.Client { return s.client.WithToken(person.Token) }

// wish copies the orders, only what changed.
func (s *shop) wish(change map[string]any) map[string]any {
	column := func(name, treatment string) map[string]any {
		return map[string]any{"name": name, "treatment": treatment}
	}
	wish := map[string]any{
		"dataSourceUlid": s.source.ULID, "sourceTable": "orders", "label": "Orders", "mode": "changed", "changedColumn": "updated_at",
		"columns": []any{column("id", "keep"), column("customer", "keep"), column("email", "mask"), column("cpf", "code"), column("total", "keep"), column("updated_at", "keep")},
	}
	maps.Copy(wish, change)

	return wish
}

func data[T any](t *testing.T, response *webtest.Response) T {
	t.Helper()
	var body struct {
		Data T `json:"data"`
	}
	if err := json.Unmarshal([]byte(response.Body), &body); err != nil {
		t.Fatalf("%v: %s", err, response.Body)
	}

	return body.Data
}

func (s *shop) make(change map[string]any) models.LakeTableSummary {
	s.t.Helper()

	return data[models.LakeTableSummary](s.t, s.as(s.ana).PostJSON(tables, s.wish(change)).AssertStatus(http.StatusCreated))
}

func (s *shop) show(table models.LakeTableSummary) models.LakeTableSummary {
	s.t.Helper()

	return data[models.LakeTableSummary](s.t, s.as(s.ana).Get(tables+"/"+table.ULID).AssertOK())
}

func (s *shop) copy(table models.LakeTableSummary, body map[string]any) models.LakeTableSummary {
	s.t.Helper()
	s.client.Travel(time.Minute)

	return data[models.LakeTableSummary](s.t, s.as(s.ana).PostJSON(tables+"/"+table.ULID+"/runs", body).AssertOK())
}

func (s *shop) has(column, want string) {
	s.t.Helper()
	if got := s.engine.has(s.ana.Organization.ULID, "orders", column); got != want {
		s.t.Errorf("the lake has %s %q, and not %q", column, got, want)
	}
}

// last has the status of the last run, and why it failed.
func last(table models.LakeTableSummary) string {
	if table.LastRun == nil {
		return "none"
	}
	if table.LastRun.Error != nil {
		return table.LastRun.Status + " " + *table.LastRun.Error
	}

	return table.LastRun.Status
}

func (s *shop) is(table models.LakeTableSummary, want string) {
	s.t.Helper()
	if got := last(s.show(table)); got != want {
		s.t.Errorf("the last run is %q, and not %q", got, want)
	}
}

// wake goes on with the runs that wait for a moment, as the worker does.
func wake(t *testing.T, client *laraveltest.Client) {
	t.Helper()
	client.Travel(2 * time.Second)
	ctx := client.Context()
	found, err := workflow.Runs(ctx, workflow.Filter{Status: workflow.Waiting})
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range found {
		if err := workflow.From(ctx).Advance(ctx, one.ID, nil); err != nil {
			t.Fatal(err)
		}
	}
}

func (s *shop) wake() {
	s.t.Helper()
	wake(s.t, s.client)
}

func TestATableIsCopiedAndThenOnlyWhatChanged(t *testing.T) {
	s := open(t, nil)
	table := s.show(s.make(nil))
	if table.Name != "orders" || last(table) != "published" || *table.Rows != 3 || !slices.Equal(table.Key, []string{"id"}) || table.PublishedAt == nil {
		t.Fatalf("%s: %+v", last(table), table)
	}
	s.has("id", "1 2 3")
	s.has("total", "10.5 20 <nil>")

	s.exec(s.source, `INSERT INTO orders (id, customer, updated_at) VALUES (4, 'Caio', '2026-01-04 10:00:00');
		UPDATE orders SET customer = 'Beatriz', updated_at = '2026-01-04 11:00:00' WHERE id = 2;
		UPDATE orders SET customer = 'nobody says' WHERE id = 1; DELETE FROM orders WHERE id = 3`)
	table = s.show(s.copy(table, nil))
	if last(table) != "published" || table.LastRun.Kind != models.LakeChanged && table.LastRun.Kind != models.LakeKeys {
		t.Fatalf("%s: %+v", last(table), table.LastRun)
	}
	// What was deleted is only noticed by looking at the keys, which is once a week.
	s.has("customer", "<nil> Ana Beatriz Caio")
	s.exec(s.source, `UPDATE orders SET updated_at = '2026-01-05 10:00:00' WHERE id = 4`)
	s.client.Travel(8 * 24 * time.Hour)
	s.copy(table, nil)
	s.has("customer", "Ana Beatriz Caio")
	// And whoever wants everything again asks for it.
	s.copy(table, map[string]any{"whole": true})
	s.has("customer", "Beatriz Caio nobody says")
	if files := s.engine.files(); len(files) != 0 {
		t.Errorf("there are files left: %v", files)
	}

	modes := []string{}
	for _, delivery := range s.engine.got {
		modes = append(modes, delivery.Mode)
	}
	if got := strings.Join(modes, " "); got != "replace update update keep replace" {
		t.Errorf("the deliveries were %s", got)
	}
}

// Whoever writes straight in the database often leaves the date of change empty.
func TestARowWithoutADateArrivesWithinAWeek(t *testing.T) {
	for what, change := range map[string]map[string]any{
		"by its key": nil,
		// With the codes of the lake nothing is found in the database, so everything comes again.
		"with a key that is a code": {"columns": []any{
			map[string]any{"name": "id", "treatment": "code", "personal": "document"}, map[string]any{"name": "customer", "treatment": "keep"}, map[string]any{"name": "updated_at", "treatment": "keep"},
		}},
	} {
		t.Run(what, func(t *testing.T) {
			s := open(t, map[string]string{"MD_LAKE_PART_ROWS": "2"})
			finish := func(table models.LakeTableSummary) {
				t.Helper()
				for range 30 {
					s.wake()
				}
				s.is(table, "published")
			}
			table := s.make(change)
			finish(table)
			s.exec(s.source, `INSERT INTO orders (id, customer, updated_at) VALUES (10, 'nobody', NULL), (11, 'noone', NULL), (12, 'none', NULL); DELETE FROM orders WHERE customer = 'Ana'`)
			s.copy(table, nil)
			finish(table)
			s.has("customer", "<nil> Ana Bia")

			s.client.Travel(8 * 24 * time.Hour)
			s.copy(table, nil)
			finish(table)
			s.has("customer", "<nil> Bia nobody none noone")
			if files := s.engine.files(); len(files) > 0 {
				t.Errorf("there are files left: %v", files)
			}
			runs := data[[]models.LakeRunSummary](t, s.as(s.ana).Get(tables+"/"+table.ULID+"/runs").AssertOK())
			if i := slices.IndexFunc(runs, func(run models.LakeRunSummary) bool { return run.Kind == models.LakeKeys }); i < 0 || runs[i].Receipt.Missing != 3 {
				t.Errorf("nobody said how many were missing: %+v", runs)
			}
		})
	}
}

func TestASpreadsheetIsCopied(t *testing.T) {
	s := open(t, nil)
	send := func(what, token string) *webtest.Response {
		t.Helper()
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		file, err := form.CreateFormFile("file", "sales.csv")
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprint(file, "Cidade,Valor\nSão Paulo,10.5\nRecife,20\n")
		for name, value := range map[string]string{"table": "sales", "mode": "create", "reviewToken": token} {
			form.WriteField(name, value)
		}
		form.Close()
		request, err := http.NewRequest(http.MethodPost, "/api/v1/uploads/"+what, &body)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", form.FormDataContentType())

		return s.as(s.ana).Do(request)
	}
	preview := data[struct {
		Token string `json:"reviewToken"`
	}](t, send("preview", "").AssertOK())
	send("spreadsheet", preview.Token).AssertStatus(http.StatusCreated)
	source, err := model.Query[models.DataSource]().WhereEq("name", "Uploads").First(s.client.Context())
	if err != nil {
		t.Fatal(err)
	}

	offer := data[lakes.Offer](t, s.as(s.ana).Get("/api/v1/lake/datasources/"+source.ULID+"/table?table=sales").AssertOK())
	var columns []any
	for _, column := range offer.Columns {
		columns = append(columns, map[string]any{"name": column.Name, "treatment": "keep"})
	}
	table := s.make(map[string]any{"dataSourceUlid": source.ULID, "sourceTable": "sales", "label": "Sales", "mode": "whole", "changedColumn": nil, "columns": columns})
	s.is(table, "published")
	if got := s.engine.has(s.ana.Organization.ULID, table.Name, offer.Columns[0].Name); got != "Recife São Paulo" {
		t.Errorf("the lake has %q", got)
	}
}

func TestNothingPersonalGetsToTheDisk(t *testing.T) {
	s := open(t, nil)
	offer := data[lakes.Offer](t, s.as(s.eva).Get("/api/v1/lake/datasources/"+s.source.ULID+"/table?table=orders").AssertOK())
	found := map[string]string{}
	for _, column := range offer.Columns {
		found[column.Name] = string(column.Personal) + "/" + string(column.Treatment)
	}
	want := map[string]string{"id": "/", "customer": "/", "email": "email/leave_out", "cpf": "document/leave_out", "total": "/", "updated_at": "/"}
	if !maps.Equal(found, want) || !slices.Equal(offer.Left, []string{"photo"}) || !slices.Equal(offer.Key, []string{"id"}) || offer.Marks[0] != "updated_at" {
		t.Errorf("the offer is %+v", offer)
	}

	// Whoever is not an administrator cannot copy it as it is, even by saying that it is nothing.
	column := func(name, treatment string) map[string]any {
		return map[string]any{"name": name, "treatment": treatment}
	}
	open := map[string]any{"mode": "whole", "columns": []any{column("id", "keep"), column("cpf", "keep")}}
	s.as(s.eva).PostJSON(tables, s.wish(open)).AssertStatus(http.StatusForbidden)
	open["columns"].([]any)[1].(map[string]any)["personal"] = ""
	s.as(s.eva).PostJSON(tables, s.wish(open)).AssertStatus(http.StatusForbidden)
	if len(s.engine.got) != 0 {
		t.Fatal("it was copied")
	}

	// What would tell too much even in part is for nobody, or only for administrators.
	secret := func(personal, treatment string) map[string]any {
		said := column("cpf", treatment)
		said["personal"] = personal

		return s.wish(map[string]any{"mode": "whole", "columns": []any{column("id", "keep"), said}})
	}
	s.as(s.ana).PostJSON(tables, secret("health", "mask")).AssertStatus(http.StatusUnprocessableEntity)
	s.as(s.ana).PostJSON(tables, secret("secret", "mask")).AssertStatus(http.StatusUnprocessableEntity)
	s.as(s.eva).PostJSON(tables, secret("secret", "code")).AssertStatus(http.StatusForbidden)

	// A delivery that fails leaves its file, where the values can be looked for.
	s.engine.refuse = []lake.Failure{{Code: lake.Busy}}
	table := s.make(nil)
	files := s.engine.files()
	if len(files) != 1 {
		t.Fatalf("the files are %v", files)
	}
	file, err := os.Open(files[0])
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	plain, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	var text strings.Builder
	if _, err := io.Copy(&text, plain); err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"529.982.247-25", "52998224725", "ana@example.com", "bia@"} {
		if strings.Contains(text.String(), secret) {
			t.Errorf("the file has %s", secret)
		}
	}
	for _, kept := range []string{"a***@example.com", `"customer":"Ana"`} {
		if !strings.Contains(text.String(), kept) {
			t.Errorf("the file does not have %s: %s", kept, text.String())
		}
	}

	// One that is not wanted any more takes the versions from before with it.
	s.client.Travel(time.Minute)
	s.wake()
	s.is(table, "published")
	stricter := s.wish(nil)
	stricter["columns"] = stricter["columns"].([]any)[:2]
	stricter["columns"] = append(stricter["columns"].([]any), column("updated_at", "keep"))
	s.as(s.ana).PutJSON(tables+"/"+table.ULID, stricter).AssertOK()
	s.is(table, "published")
	if len(s.engine.tidied) != 1 || s.engine.tidied[0].Versions != 0 {
		t.Errorf("the past was not forgotten: %+v", s.engine.tidied)
	}
	s.has("email", "<nil> <nil> <nil>")
}

func TestATableTakesSeveralParts(t *testing.T) {
	s := open(t, map[string]string{"MD_LAKE_PART_ROWS": "100"})
	s.exec(s.source, `WITH RECURSIVE n(i) AS (SELECT 4 UNION ALL SELECT i + 1 FROM n WHERE i < 1000)
		INSERT INTO orders (id, customer, total, updated_at) SELECT i, 'c' || i, i / 10.0, datetime('2026-01-01', '+' || (i / 7) || ' seconds') FROM n`)
	table := s.make(nil)
	s.is(table, "reading")
	parts := 0
	for ; last(s.show(table)) == "reading"; parts++ {
		if parts == 3 {
			// Rows of a part that is over do not come again, and new ones do not stop it.
			s.exec(s.source, `UPDATE orders SET customer = 'again', updated_at = '2026-01-09 10:00:00' WHERE id = 5; DELETE FROM orders WHERE id = 6`)
		}
		if parts > 20 {
			t.Fatal("it never ends")
		}
		s.wake()
	}
	table = s.show(table)
	if last(table) != "published" || *table.Rows != 1000 || parts < 8 {
		t.Fatalf("%s after %d parts: %+v", last(table), parts, table)
	}
	s.copy(table, nil)
	for last(s.show(table)) == "reading" {
		s.wake()
	}
	if !strings.Contains(s.engine.has(s.ana.Organization.ULID, "orders", "customer"), "again") {
		t.Error("what changed during the first copy was lost")
	}
}

func TestAPartThatFailsIsReadAgain(t *testing.T) {
	s := open(t, map[string]string{"MD_LAKE_PART_ROWS": "2"})
	table := s.make(map[string]any{"mode": "whole", "changedColumn": nil})
	s.is(table, "reading")
	s.exec(s.source, "ALTER TABLE orders RENAME TO away")
	s.wake()
	s.is(table, "reading query.failed")
	s.client.Travel(time.Minute)
	s.wake()
	s.is(table, "failed lake.source_changed")
	if files := s.engine.files(); len(files) != 0 {
		t.Errorf("there are files left: %v", files)
	}

	s.exec(s.source, "ALTER TABLE away RENAME TO orders")
	table = s.copy(table, nil)
	// Half of the rows would have the column, and half of them would not.
	s.exec(s.source, "ALTER TABLE orders DROP COLUMN total")
	s.wake()
	s.client.Travel(time.Minute)
	s.wake()
	s.is(table, "failed lake.source_changed")
	if len(s.engine.got) != 0 {
		t.Errorf("it was published: %+v", s.engine.got)
	}
}

func TestTheDateOfChangeGoesAway(t *testing.T) {
	s := open(t, nil)
	table := s.make(nil)
	s.exec(s.source, "ALTER TABLE orders DROP COLUMN updated_at")
	table = s.copy(table, nil)
	s.is(table, "reading query.failed")
	s.client.Travel(time.Minute)
	s.wake()
	s.is(table, "failed lake.source_changed")
	s.has("id", "1 2 3")
}

func TestAPersonDecidesAboutWhatACheckHeld(t *testing.T) {
	s := open(t, nil)
	table := s.make(map[string]any{"mode": "whole", "changedColumn": nil})
	s.exec(s.source, "DELETE FROM orders WHERE id > 1")
	held := s.show(s.copy(table, nil))
	if last(held) != "held" || len(s.engine.files()) != 1 {
		t.Fatalf("%s with %v", last(held), s.engine.files())
	}
	s.has("id", "1 2 3")
	run := tables + "/" + table.ULID + "/runs/" + held.LastRun.ULID
	s.as(s.ana).PostJSON(run+"/publish", nil).AssertOK()
	s.is(table, "published")
	s.has("id", "1")
	s.as(s.ana).PostJSON(run+"/publish", nil).AssertStatus(http.StatusConflict)
	s.as(s.ana).PostJSON(run+"/discard", nil).AssertStatus(http.StatusConflict)

	s.exec(s.source, "DELETE FROM orders")
	held = s.show(s.copy(table, nil))
	s.as(s.ana).PostJSON(tables+"/"+table.ULID+"/runs/"+held.LastRun.ULID+"/discard", nil).AssertOK()
	s.is(table, "discarded")
	s.has("id", "1")
	if files := s.engine.files(); len(files) != 0 {
		t.Errorf("there are files left: %v", files)
	}
	// One that is better takes the place of the one that waits.
	s.show(s.copy(table, nil))
	s.exec(s.source, "INSERT INTO orders (id) VALUES (7), (8)")
	s.copy(table, nil)
	s.has("id", "7 8")
	if files := s.engine.files(); len(files) != 0 {
		t.Errorf("there are files left: %v", files)
	}
}

// Whose numbers everybody reads, and what of people is in them, is a choice that has a name.
func TestTheTrailTellsWhoChoseWhatIsCopied(t *testing.T) {
	s := open(t, nil)
	table := s.make(map[string]any{"mode": "whole", "changedColumn": nil, "checks": []any{map[string]any{"kind": "drop", "limit": 10, "holds": true}}})
	s.copy(table, nil)
	s.exec(s.source, "DELETE FROM orders WHERE id = 1")
	for _, decision := range []string{"discard", "publish"} {
		held := s.show(s.copy(table, nil))
		s.is(held, "held")
		s.as(s.ana).PostJSON(tables+"/"+table.ULID+"/runs/"+held.LastRun.ULID+"/"+decision, nil).AssertOK()
	}
	at := tables + "/" + table.ULID
	s.as(s.eva).PutJSON(at, s.wish(map[string]any{"label": "What was sold", "columns": []any{map[string]any{"name": "id", "treatment": "keep"}, map[string]any{"name": "updated_at", "treatment": "keep"}}})).
		AssertOK()
	s.as(s.ana).PutJSON(at, s.wish(map[string]any{"columns": []any{
		map[string]any{"name": "id", "treatment": "keep"}, map[string]any{"name": "updated_at", "treatment": "keep"},
		map[string]any{"name": "customer", "treatment": "keep", "personal": "document"},
	}})).AssertOK()
	s.as(s.eva).PutJSON(at, s.wish(map[string]any{"label": ""})).AssertStatus(http.StatusUnprocessableEntity)
	s.as(s.ana).Delete(at).AssertStatus(http.StatusNoContent)

	events, err := model.Query[models.AuditEvent]().WhereEq("subject_kind", audit.LakeTable).OrderBy("id").Get(s.client.Context())
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, event := range events {
		details := ""
		if event.Details != nil {
			details = " " + *event.Details
		}
		who, _, _ := strings.Cut(*event.UserName, "@")
		got = append(got, fmt.Sprint(who, " ", event.Action, " ", *event.SubjectName, details))
	}
	want := []string{
		`ana lake_table_added Orders {"columns":6,"personal":0}`, "ana lake_copy_discarded Orders", "ana lake_copy_published Orders",
		`eva lake_table_changed What was sold {"columns":2,"personal":0}`, `ana lake_table_changed Orders {"columns":3,"personal":1}`,
		"ana lake_table_removed Orders",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nand not\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestTheScheduleAsksOnce(t *testing.T) {
	s := open(t, nil)
	table := s.make(map[string]any{"schedule": map[string]any{"kind": "interval", "minutes": 15}})
	count := func() int {
		t.Helper()
		found, err := model.Query[models.LakeRun]().Count(s.client.Context())
		if err != nil {
			t.Fatal(err)
		}

		return found
	}
	tick := func() {
		t.Helper()
		if err := lakes.Tick(s.client.Context()); err != nil {
			t.Fatal(err)
		}
	}
	before := count()
	tick()
	if count() != before {
		t.Error("it was asked before its time")
	}
	// The server was stopped for three hours: it runs once, and with two servers too.
	s.client.Travel(3 * time.Hour)
	tick()
	tick()
	if got := count(); got != before+1 {
		t.Errorf("%d runs, and not %d", got, before+1)
	}
	s.is(table, "published")

	daily := s.wish(map[string]any{"schedule": map[string]any{"kind": "daily", "hour": 3, "timezone": "America/Sao_Paulo"}})
	changed := data[models.LakeTableSummary](t, s.as(s.ana).PutJSON(tables+"/"+table.ULID, daily).AssertOK())
	if changed.NextAt == nil || !strings.HasPrefix(*changed.NextAt, "2026-01-11T06:00:00") {
		t.Errorf("the next one is at %v", changed.NextAt)
	}
	for what, schedule := range map[string]any{
		"too often": map[string]any{"kind": "interval", "minutes": 5}, "no zone": map[string]any{"kind": "daily", "hour": 3, "timezone": "Mars"}, "nothing": map[string]any{},
	} {
		if status := s.as(s.ana).PutJSON(tables+"/"+table.ULID, s.wish(map[string]any{"schedule": schedule})).Status; status != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d", what, status)
		}
	}
}

func TestADatabaseIsReadOneTableAtATimeAndInItsHours(t *testing.T) {
	s := open(t, map[string]string{"MD_LAKE_PART_ROWS": "2"})
	pace := "/api/v1/lake/datasources/" + s.source.ULID + "/pace"
	first := s.make(map[string]any{"mode": "whole", "changedColumn": nil})
	second := s.make(map[string]any{"mode": "whole", "changedColumn": nil})
	if second.Name != "orders_2" {
		t.Errorf("the second is called %s", second.Name)
	}
	s.is(first, "reading")
	s.is(second, "waiting")
	s.as(s.ana).PostJSON(tables+"/"+first.ULID+"/runs", nil).AssertStatus(http.StatusConflict)

	// The hours end in the middle: it goes on from there when they come again.
	s.as(s.ana).PutJSON(pace, map[string]any{"rowsPerSecond": 0, "hours": map[string]any{"from": 22, "to": 6, "timezone": "UTC"}}).AssertOK()
	s.wake()
	s.is(first, "waiting")
	s.is(second, "waiting")
	if files := s.engine.files(); len(files) != 1 {
		t.Errorf("the files are %v", files)
	}
	s.client.TravelTo(time.Date(2026, 1, 10, 22, 0, 0, 0, time.UTC))
	for range 6 {
		if err := lakes.Tick(s.client.Context()); err != nil {
			t.Fatal(err)
		}
		s.wake()
	}
	s.is(first, "published")
	s.is(second, "published")
	if got := len(s.engine.got[0].Files); got != 2 {
		t.Errorf("the first has %d files", got)
	}
	for _, wrong := range []map[string]any{
		{"rowsPerSecond": -1}, {"rowsPerSecond": 1, "hours": map[string]any{"from": 3, "to": 3, "timezone": "UTC"}}, {"rowsPerSecond": 1, "hours": map[string]any{"from": 3, "to": 4, "timezone": "Mars"}},
	} {
		s.as(s.ana).PutJSON(pace, wrong).AssertStatus(http.StatusUnprocessableEntity)
	}
}

func TestACopyStops(t *testing.T) {
	s := open(t, map[string]string{"MD_LAKE_PART_ROWS": "2"})
	table := s.make(map[string]any{"mode": "whole", "changedColumn": nil})
	run := s.show(table).LastRun
	s.as(s.ana).PutJSON(tables+"/"+table.ULID, s.wish(map[string]any{"mode": "whole", "changedColumn": nil, "columns": []any{map[string]any{"name": "id", "treatment": "keep"}}})).
		AssertStatus(http.StatusConflict)
	s.as(s.ana).PostJSON(tables+"/"+table.ULID+"/runs/"+run.ULID+"/cancel", nil).AssertOK()
	s.wake()
	s.is(table, "cancelled")
	s.as(s.ana).PostJSON(tables+"/"+table.ULID+"/runs/"+run.ULID+"/cancel", nil).AssertStatus(http.StatusConflict)
	if len(s.engine.got) != 0 || len(s.engine.files()) != 0 {
		t.Errorf("%d deliveries, and the files %v", len(s.engine.got), s.engine.files())
	}

	s.copy(table, nil)
	s.as(s.ana).Delete(tables + "/" + table.ULID).AssertStatus(http.StatusNoContent)
	s.wake()
	s.as(s.ana).Get(tables + "/" + table.ULID).AssertStatus(http.StatusNotFound)
	if len(s.engine.got) != 0 || len(s.engine.files()) != 0 {
		t.Errorf("%d deliveries, and the files %v", len(s.engine.got), s.engine.files())
	}
}

func TestTheLimitsOfACopy(t *testing.T) {
	whole := map[string]any{"mode": "whole", "changedColumn": nil}
	t.Run("rows", func(t *testing.T) {
		s := open(t, map[string]string{"MD_LAKE_MAX_ROWS": "2"})
		s.is(s.make(whole), "failed lake.too_many_rows")
	})
	t.Run("types", func(t *testing.T) {
		s := open(t, nil)
		s.engine.refuse = []lake.Failure{{Code: lake.Changed}}
		s.is(s.make(whole), "failed lake.types_changed")
	})
	t.Run("without a key", func(t *testing.T) {
		s := open(t, nil)
		notes := map[string]any{"sourceTable": "notes", "columns": []any{map[string]any{"name": "words", "treatment": "keep"}}}
		s.as(s.ana).PostJSON(tables, s.wish(notes)).AssertStatus(http.StatusUnprocessableEntity)
		maps.Copy(notes, whole)
		s.is(s.make(notes), "published")
		if got := s.engine.has(s.ana.Organization.ULID, "notes", "words"); got != "one two" {
			t.Errorf("got %s", got)
		}
	})
	t.Run("no lake", func(t *testing.T) {
		s := open(t, map[string]string{"MD_LAKE_SOCKET": ""})
		s.as(s.ana).PostJSON(tables, s.wish(nil)).AssertStatus(http.StatusServiceUnavailable)
		if body := s.as(s.ana).Get("/api/v1/lake").AssertOK().Body; !strings.Contains(body, `"enabled":false`) {
			t.Error(body)
		}
	})
}

func TestWhoMayCopy(t *testing.T) {
	s := open(t, nil)
	table := s.make(nil)
	run := s.show(table).LastRun.ULID
	leo := tests.Join(t, s.client, "leo@example.com", models.Viewer, &s.ana.Organization)
	at := tables + "/" + table.ULID
	asks := map[string]func(*laraveltest.Client) *webtest.Response{
		"offer": func(c *laraveltest.Client) *webtest.Response {
			return c.Get("/api/v1/lake/datasources/" + s.source.ULID + "/table?table=orders")
		},
		"pace": func(c *laraveltest.Client) *webtest.Response {
			return c.Get("/api/v1/lake/datasources/" + s.source.ULID + "/pace")
		},
		"slower": func(c *laraveltest.Client) *webtest.Response {
			return c.PutJSON("/api/v1/lake/datasources/"+s.source.ULID+"/pace", map[string]any{"rowsPerSecond": 5})
		},
		"store":  func(c *laraveltest.Client) *webtest.Response { return c.PostJSON(tables, s.wish(nil)) },
		"show":   func(c *laraveltest.Client) *webtest.Response { return c.Get(at) },
		"update": func(c *laraveltest.Client) *webtest.Response { return c.PutJSON(at, s.wish(nil)) },
		"settle": func(c *laraveltest.Client) *webtest.Response {
			return c.PostJSON(at+"/changes", map[string]any{"column": "total", "decision": "remove"})
		},
		"back": func(c *laraveltest.Client) *webtest.Response { return c.PostJSON(at+"/runs/"+run+"/back", nil) },
		"period": func(c *laraveltest.Client) *webtest.Response {
			return c.Get(at + "/period?column=updated_at&from=2026-01-01&to=2026-01-02")
		},
		"again": func(c *laraveltest.Client) *webtest.Response {
			return c.PostJSON(at+"/runs", map[string]any{"period": map[string]any{"column": "updated_at", "from": "2026-01-01", "to": "2026-01-02"}})
		},
		"runs":    func(c *laraveltest.Client) *webtest.Response { return c.Get(at + "/runs") },
		"start":   func(c *laraveltest.Client) *webtest.Response { return c.PostJSON(at+"/runs", nil) },
		"cancel":  func(c *laraveltest.Client) *webtest.Response { return c.PostJSON(at+"/runs/"+run+"/cancel", nil) },
		"publish": func(c *laraveltest.Client) *webtest.Response { return c.PostJSON(at+"/runs/"+run+"/publish", nil) },
		"discard": func(c *laraveltest.Client) *webtest.Response { return c.PostJSON(at+"/runs/"+run+"/discard", nil) },
		"delete":  func(c *laraveltest.Client) *webtest.Response { return c.Delete(at) },
	}
	for name, ask := range asks {
		if code := ask(s.as(leo)).Status; code != http.StatusForbidden {
			t.Errorf("a reader gets %d of %s", code, name)
		}
		if code := ask(s.as(s.bia)).Status; code != http.StatusNotFound {
			t.Errorf("another organization gets %d of %s", code, name)
		}
	}
	if body := s.as(s.bia).Get(tables).AssertOK().Body; body != `{"data":[]}` {
		t.Error(body)
	}
	s.as(s.eva).Delete(at).AssertStatus(http.StatusForbidden)
	s.as(s.eva).Get(at).AssertOK()

	// A source that Eva does not see has no copies for her either.
	s.as(s.ana).PutJSON("/api/v1/datasources/"+s.source.ULID+"/access", map[string]any{"restricted": true, "grants": []any{}}).AssertOK()
	s.as(s.eva).Get(at).AssertStatus(http.StatusNotFound)
	if body := s.as(s.eva).Get(tables).AssertOK().Body; body != `{"data":[]}` {
		t.Error(body)
	}
	s.as(s.eva).PostJSON(tables, s.wish(nil)).AssertStatus(http.StatusNotFound)
	s.as(s.eva).PostJSON(at+"/runs", nil).AssertStatus(http.StatusNotFound)
}

// A copy has every row, so it is made by who reads all of them.
func TestASourceWithRulesForItsRowsIsCopiedByAnAdministrator(t *testing.T) {
	s := open(t, nil)
	table := s.make(nil)
	if err := model.Update(s.client.Context(), &s.source, db.Values{"row_security_enabled": true}); err != nil {
		t.Fatal(err)
	}
	s.as(s.eva).PostJSON(tables, s.wish(nil)).AssertStatus(http.StatusForbidden)
	s.as(s.eva).PostJSON(tables+"/"+table.ULID+"/runs", nil).AssertStatus(http.StatusNotFound)
	s.as(s.eva).Get(tables + "/" + table.ULID).AssertStatus(http.StatusNotFound)
	s.is(s.copy(table, nil), "published")
	// The schedule does not ask who it is, and finds out in the run.
	if _, err := model.Query[models.LakeTable]().WhereEq("ulid", table.ULID).Update(s.client.Context(), db.Values{"next_at": time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)}); err != nil {
		t.Fatal(err)
	}
	if err := lakes.Tick(s.client.Context()); err != nil {
		t.Fatal(err)
	}
	s.is(table, "published")
	if len(s.engine.got) != 3 {
		t.Errorf("%d deliveries", len(s.engine.got))
	}
}

func TestTheCatalogOfALakeIsNotADatabaseOfACustomer(t *testing.T) {
	s := open(t, map[string]string{"MD_SQLITE_ROOT": ""})
	s.make(nil)
	path := filepath.Join(s.engine.root, s.bia.Organization.ULID, "published", "catalog.sqlite")
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o640); err != nil {
		t.Fatal(err)
	}
	s.as(s.ana).PostJSON("/api/v1/datasources", map[string]any{"name": "Theirs", "engine": "sqlite", "database": path}).AssertStatus(http.StatusUnprocessableEntity)
}

func TestTidyDeletesWhatNobodyHas(t *testing.T) {
	s := open(t, nil)
	table := s.make(nil)
	home := filepath.Join(s.engine.root, s.ana.Organization.ULID)
	gone := filepath.Join(s.engine.root, "01KDC0000000000000000000ZZ")
	for _, folder := range []string{filepath.Join(home, "arrivals", "an-old-run"), gone, filepath.Join(s.engine.root, "something else")} {
		if err := os.MkdirAll(folder, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := lakes.Tidy(s.client.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, "arrivals", "an-old-run")); err == nil {
		t.Error("the files of a run that is not there any more stay")
	}
	if _, err := os.Stat(gone); err == nil {
		t.Error("the lake of an organization that is not there any more stays")
	}
	if _, err := os.Stat(filepath.Join(s.engine.root, "something else")); err != nil {
		t.Error("it deleted what is not a lake")
	}
	if len(s.engine.tidied) != 1 || s.engine.tidied[0].Tables == nil || !slices.Equal(*s.engine.tidied[0].Tables, []string{"orders"}) {
		t.Errorf("it was tidied with %+v", s.engine.tidied)
	}

	s.as(s.ana).Delete(tables + "/" + table.ULID).AssertStatus(http.StatusNoContent)
	if err := lakes.Tidy(s.client.Context()); err != nil {
		t.Fatal(err)
	}
	if s.engine.cleared != 1 || len(s.engine.tidied) != 2 || s.engine.tidied[1].Tables != nil {
		t.Errorf("without tables it was tidied with %+v, and cleared %d times", s.engine.tidied, s.engine.cleared)
	}
}

// The catalog knows which files are in the bucket: without it nobody could delete them.
func TestALakeInABucketIsEmptiedBeforeItsFolderIsDeleted(t *testing.T) {
	s := open(t, nil)
	const home = "01KDC0000000000000000000ZZ"
	folder := filepath.Join(s.engine.root, home)
	if err := os.MkdirAll(folder, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "stored"), []byte("1234"), 0o640); err != nil {
		t.Fatal(err)
	}
	if size, err := lake.Dial(s.engine.root, "").Size(home); err != nil || size != 1238 {
		t.Errorf("it has %d bytes (%v)", size, err)
	}
	s.engine.refuse = []lake.Failure{{Code: lake.Store, Message: "The store of the files did not answer."}}
	if err := lakes.Tidy(s.client.Context()); err == nil {
		t.Error("nobody is told that the files are still there")
	}
	if _, err := os.Stat(folder); err != nil {
		t.Fatal("the folder went away, and the files in the bucket stay for ever")
	}
	if err := lakes.Tidy(s.client.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(folder); err == nil || !slices.Equal(s.engine.emptied, []string{home}) {
		t.Errorf("it is still there, and %v were emptied", s.engine.emptied)
	}
}

// As after a backup of before is restored: the catalog knows files that the bucket does not have.
func TestATableThatLostFilesIsCopiedAgain(t *testing.T) {
	runs := func(s *shop, table models.LakeTableSummary) (all []string) {
		t.Helper()
		found, err := tenant.Unscoped[models.LakeRun]("a test").OrderBy("id").Get(s.client.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, run := range found {
			said := run.Kind + " " + run.Status
			if run.Error != nil {
				said += " " + *run.Error
			}
			all = append(all, said)
		}

		return all
	}
	t.Run("noticed at night", func(t *testing.T) {
		s := open(t, nil)
		table := s.make(map[string]any{"rhythm": nil})
		s.engine.lost = []string{"orders"}
		if err := lakes.Tidy(s.client.Context()); err != nil {
			t.Fatal(err)
		}
		s.wake()
		if got := runs(s, table); !slices.Equal(got, []string{"whole published", "whole published"}) || len(s.engine.lost) > 0 {
			t.Errorf("the runs are %v, and %v lost files", got, s.engine.lost)
		}
		if err := lakes.Tidy(s.client.Context()); err != nil {
			t.Fatal(err)
		}
		if got := runs(s, table); len(got) != 2 {
			t.Errorf("it was copied again without a reason: %v", got)
		}
	})
	t.Run("noticed by a copy of what changed", func(t *testing.T) {
		s := open(t, nil)
		table := s.make(nil)
		s.engine.lost = []string{"orders"}
		s.exec(s.source, `INSERT INTO orders (id, customer, updated_at) VALUES (4, 'Caio', '2026-01-04 10:00:00')`)
		s.copy(table, nil)
		s.wake()
		if got := runs(s, table); !slices.Equal(got, []string{"whole published", "changed failed lake.files_lost", "whole published"}) {
			t.Errorf("the runs are %v", got)
		}
		s.has("id", "1 2 3 4")
	})
}

func TestMovingGoesOnAfterALakeThatFails(t *testing.T) {
	s := open(t, nil)
	first, second := "01KDC0000000000000000000AA", "01KDC0000000000000000000BB"
	for _, home := range []string{first, second, "something else"} {
		if err := os.MkdirAll(filepath.Join(s.engine.root, home), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	var told []string
	s.engine.refuse = []lake.Failure{{Code: lake.Store, Message: "The store of the files did not answer."}}
	err := lakes.Move(s.client.Context(), lake.ToStore, func(home string, moved *lake.Moved) { told = append(told, home) })
	if err == nil || !strings.Contains(err.Error(), first) {
		t.Errorf("it says %v", err)
	}
	if !slices.Contains(told, second) || slices.Contains(told, first) || slices.Contains(s.engine.moved, "something else/store") {
		t.Errorf("%v moved, and it told of %v", s.engine.moved, told)
	}
	// The files of the place of before are deleted at once.
	if len(s.engine.tidied) != len(told) {
		t.Errorf("%d were tidied after %d moved", len(s.engine.tidied), len(told))
	}
}
