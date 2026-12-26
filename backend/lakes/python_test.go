package lakes_test

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

const switched = "/api/v1/organizations/current/python"

// box answers as ../../runner, by a word in the code, and remembers what it got. The real one is
// tested there.
type box struct {
	mu  sync.Mutex
	got []string
}

func (b *box) last() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.got) == 0 {
		return ""
	}

	return b.got[len(b.got)-1]
}

func (b *box) run(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	b.mu.Lock()
	b.got = append(b.got, string(body))
	b.mu.Unlock()
	head, _, _ := strings.Cut(string(body), "\n")
	if strings.Contains(head, "broken") {
		fmt.Fprintln(w, `{"columns":[{"name":"id","type":"BIGINT"}]}`)
		fmt.Fprintln(w, `{"row":{"id":1}}`)
		fmt.Fprintln(w, `{"failure":{"code":"code","message":"KeyError: 'Ana'","line":3,"said":"looking at Ana"}}`)

		return
	}
	fmt.Fprintln(w, `{"columns":[{"name":"id","type":"BIGINT"},{"name":"city","type":"VARCHAR"}]}`)
	fmt.Fprintln(w, `{"row":{"id":1,"city":"Recife"}}`)
	fmt.Fprintln(w, `{"row":{"id":2,"city":"Natal"}}`)
	fmt.Fprintln(w, `{"done":{"rows":2,"ms":7,"said":"two rows"}}`)
}

func openWithPython(t *testing.T) (*shop, *box) {
	t.Helper()
	folder, err := os.MkdirTemp("/tmp", "box")
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("unix", filepath.Join(folder, "s"))
	if err != nil {
		t.Fatal(err)
	}
	b := &box{}
	server := &http.Server{Handler: http.HandlerFunc(b.run)}
	go server.Serve(listener)
	t.Cleanup(func() {
		server.Close()
		os.RemoveAll(folder)
	})

	return open(t, map[string]string{"MD_RUNNER_SOCKET": filepath.Join(folder, "s")}), b
}

func (s *shop) code(change map[string]any) map[string]any {
	wish := map[string]any{"dataSourceUlid": s.home().ULID, "name": "cities", "label": "Cities", "mode": "whole", "code": "def transform(orders): return orders", "reads": []string{"orders"}}
	for name, value := range change {
		wish[name] = value
	}

	return wish
}

func TestATableIsMadeByPython(t *testing.T) {
	s, box := openWithPython(t)
	s.make(nil)
	owner := s.as(s.ana)
	refusedWith(t, owner.PostJSON(made, s.code(nil)), http.StatusUnprocessableEntity, "python_off")
	owner.PutJSON(switched, map[string]any{"enabled": true}).AssertOK()

	cities := s.generated(data[models.TransformSummary](t, owner.PostJSON(made, s.code(nil)).AssertStatus(http.StatusCreated)))
	if ended(cities) != "published" || *cities.Rows != 2 || cities.Code == nil || cities.LastRun.Output == nil || *cities.LastRun.Output != "two rows" {
		t.Fatalf("%s: %+v", ended(cities), cities)
	}
	s.holds("cities", "city", "Natal Recife")
	// What was hidden in the copy is only there as it is in the lake, and what says who somebody is, not at all.
	head, rows, _ := strings.Cut(box.last(), "\n")
	var asked struct {
		Inputs []struct {
			Name    string
			Columns []struct{ Name, Type string }
		}
	}
	if err := json.Unmarshal([]byte(head), &asked, json.MatchCaseInsensitiveNames(true)); err != nil || len(asked.Inputs) != 1 || asked.Inputs[0].Name != "orders" {
		t.Fatalf("it was asked %s (%v)", head, err)
	}
	open := map[string]bool{}
	for _, field := range s.row("orders").Fields.V {
		open[field.Name] = field.Open != ""
	}
	for _, column := range asked.Inputs[0].Columns {
		if open[column.Name] {
			t.Errorf("the code got %s, which is personal", column.Name)
		}
	}
	if !strings.Contains(rows, `"id":1`) || !strings.HasSuffix(rows, "null\n") {
		t.Errorf("the rows were %s", rows)
	}

	// The table stays as it was when the code fails, and only who sees the transform reads why.
	broken := s.code(map[string]any{"code": "broken"})
	owner.PutJSON(made+"/"+cities.ULID, broken).AssertOK()
	if cities = s.generated(cities); ended(cities) != "failed transform.code_failed" || cities.LastRun.Output == nil || *cities.LastRun.Output != "3: KeyError: 'Ana'\n\nlooking at Ana" {
		t.Errorf("%s: %+v", ended(cities), cities.LastRun)
	}
	s.holds("cities", "city", "Natal Recife")
	trail := s.as(s.ana).Get("/api/v1/organizations/current/audit").AssertOK().Body
	if strings.Contains(trail, "KeyError") || strings.Contains(trail, "broken") || !strings.Contains(trail, "python_changed") {
		t.Errorf("the trail has %s", trail)
	}

	// Turned off, nothing runs, not even what ran before.
	owner.PutJSON(switched, map[string]any{"enabled": false}).AssertOK()
	before := len(box.got)
	refusedWith(t, owner.PostJSON(made+"/"+cities.ULID+"/runs", map[string]any{}), http.StatusUnprocessableEntity, "python_off")
	if len(box.got) != before {
		t.Error("the code ran with Python off")
	}
}

func TestOnlyAPersonWritesPython(t *testing.T) {
	s, box := openWithPython(t)
	s.make(nil)
	owner := s.as(s.ana)
	refusedWith(t, s.as(s.eva).PutJSON(switched, map[string]any{"enabled": true}), http.StatusForbidden, "auth.forbidden")
	owner.PutJSON(switched, map[string]any{"enabled": true}).AssertOK()
	if s.as(s.bia).Get("/api/v1/organizations/current/python").AssertOK(); strings.Contains(s.as(s.bia).Get(switched).Body, `"enabled":true`) {
		t.Error("it was turned on in another organization")
	}
	cities := data[models.TransformSummary](t, owner.PostJSON(made, s.code(nil)).AssertStatus(http.StatusCreated))

	key := data[struct {
		Key string `json:"key"`
	}](t, owner.PostJSON("/api/v1/organizations/current/api-keys", map[string]any{"name": "Server", "role": "admin"}).AssertStatus(http.StatusCreated)).Key
	server := s.client.WithToken(key)
	schedule := s.schedule(map[string]any{"tags": []string{}, "schedule": nil}).ULID
	before := len(box.got)
	trial := map[string]any{"dataSourceUlid": s.home().ULID, "code": "x", "reads": []string{"orders"}}
	for name, response := range map[string]int{
		"creates":   server.PostJSON(made, s.code(map[string]any{"name": "other"})).Status,
		"changes":   server.PutJSON(made+"/"+cities.ULID, s.code(map[string]any{"code": "other"})).Status,
		"runs":      server.PostJSON(made+"/"+cities.ULID+"/runs", map[string]any{}).Status,
		"restores":  server.PostJSON(made+"/"+cities.ULID+"/versions/1/restore", map[string]any{}).Status,
		"schedules": server.PostJSON(times+"/"+schedule+"/runs", map[string]any{}).Status,
		"tries":     server.PostJSON(made+"/try", trial).Status,
		"proposes":  server.PostJSON(intentions, map[string]any{"transformUlid": cities.ULID, "sql": "SELECT id FROM orders"}).Status,
		"turns":     server.PutJSON(switched, map[string]any{"enabled": true}).Status,
	} {
		if response != http.StatusForbidden {
			t.Errorf("a key %s it, with %d", name, response)
		}
	}
	// Somebody who may not make tables, and somebody of another organization.
	refusedWith(t, s.as(s.eva).PostJSON(made+"/try", trial), http.StatusForbidden, "auth.forbidden")
	s.as(s.bia).PostJSON(made+"/try", trial).AssertStatus(http.StatusNotFound)
	if len(box.got) != before {
		t.Errorf("the code ran %d times", len(box.got)-before)
	}
	owner.PostJSON(times+"/"+schedule+"/runs", map[string]any{}).AssertOK()
	if len(box.got) != before+1 {
		t.Errorf("a person started the schedule, and the code ran %d times", len(box.got)-before)
	}
}

func TestTheVersionsOfATableKeepItsCode(t *testing.T) {
	s, box := openWithPython(t)
	s.make(nil)
	owner := s.as(s.ana)
	owner.PutJSON(switched, map[string]any{"enabled": true}).AssertOK()
	cities := data[models.TransformSummary](t, owner.PostJSON(made, s.code(nil)).AssertStatus(http.StatusCreated))
	where := made + "/" + cities.ULID
	owner.PutJSON(where, s.code(map[string]any{"code": "another"})).AssertOK()
	owner.PostJSON(where+"/versions/1/restore", map[string]any{}).AssertOK()
	if cities = s.generated(cities); *cities.Code != "def transform(orders): return orders" || strings.Join(cities.Reads, " ") != "orders" || !strings.Contains(box.last(), *cities.Code) {
		t.Errorf("it went back to %+v, and ran %s", cities, box.last())
	}

	// Nobody knew the columns when the check was chosen.
	owner.PutJSON(where, s.code(map[string]any{"checks": []map[string]any{{"kind": "filled", "columns": []string{"country"}, "holds": true}}})).AssertOK()
	owner.PostJSON(where+"/runs", map[string]any{}).AssertOK()
	if cities = s.generated(cities); ended(cities) != "failed transform.column_missing" {
		t.Errorf("without the column of a check: %s", ended(cities))
	}
}

func TestACodeIsTriedBeforeItIsKept(t *testing.T) {
	s, box := openWithPython(t)
	s.make(nil)
	owner := s.as(s.ana)
	owner.PutJSON(switched, map[string]any{"enabled": true}).AssertOK()
	try := func(code string, reads ...string) string {
		return owner.PostJSON(made+"/try", map[string]any{"dataSourceUlid": s.home().ULID, "code": code, "reads": reads}).Body
	}
	for body, wanted := range map[string]string{
		try("x", "orders"):      `"rows":[[1,"Recife"],[2,"Natal"]],"count":2,"ms":7,"said":"two rows","failure":null`,
		try("broken", "orders"): `"rows":[],"count":0,"ms":0,"said":"looking at Ana","failure":{"code":"transform.code_failed","message":"KeyError: 'Ana'","line":3}`,
		try("x", "nowhere"):     `"reason":"table"`,
	} {
		if !strings.Contains(body, wanted) {
			t.Errorf("got %s, without %s", body, wanted)
		}
	}
	count, err := db.Table("transforms").Count(s.client.Context())
	if err != nil || count != 0 {
		t.Errorf("trying kept %d tables (%v)", count, err)
	}
	if !strings.Contains(box.last(), `"name":"orders"`) {
		t.Errorf("it got %s", box.last())
	}
}

func TestWhatACodePrintedGoesWithTheErasedPerson(t *testing.T) {
	s, _ := openWithPython(t)
	table := s.show(s.make(nil))
	s.as(s.ana).PutJSON(switched, map[string]any{"enabled": true}).AssertOK()
	s.as(s.ana).PostJSON(made, s.code(nil)).AssertStatus(http.StatusCreated)
	first := func() *string {
		run, err := model.Query[models.TransformRun]().OrderBy("id").First(s.client.Context())
		if err != nil {
			t.Fatal(err)
		}

		return run.Output
	}
	if first() == nil {
		t.Fatal("it printed nothing")
	}
	s.erase(table, "cpf", "529.982.247-25")
	if said := first(); said != nil {
		t.Errorf("what was printed before is still there: %s", *said)
	}
}

func TestAnInstallationWithoutARunnerSaysSo(t *testing.T) {
	s := open(t, nil)
	s.make(nil)
	s.as(s.ana).PutJSON(switched, map[string]any{"enabled": true}).AssertOK()
	refusedWith(t, s.as(s.ana).PostJSON(made, s.code(nil)), http.StatusUnprocessableEntity, "python_missing")
	if body := s.as(s.ana).Get(made + "/limits").AssertOK().Body; !strings.Contains(body, `"python":{"installed":false,"enabled":true}`) {
		t.Errorf("got %s", body)
	}
}
