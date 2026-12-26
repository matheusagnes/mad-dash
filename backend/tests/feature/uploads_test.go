package feature_test

import (
	"bytes"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	_ "modernc.org/sqlite"

	"app/models"
	"app/tests"
)

const sending = "/api/v1/uploads/"

// sent is what the dialog of the studio sends: a file and its fields.
type sent struct {
	name, content, table, mode string
	fields                     map[string]string
}

func (s sent) to(t *testing.T, client *laraveltest.Client, as tests.Person, what string) *webtest.Response {
	t.Helper()

	return s.at(t, client, as, sending+what)
}

func (s sent) at(t *testing.T, client *laraveltest.Client, as tests.Person, address string) *webtest.Response {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	file, err := form.CreateFormFile("file", s.name)
	if err != nil {
		t.Fatal(err)
	}
	file.Write([]byte(s.content))
	for name, value := range s.fields {
		form.WriteField(name, value)
	}
	form.WriteField("table", s.table)
	form.WriteField("mode", s.mode)
	form.Close()
	request, err := http.NewRequest(http.MethodPost, address, &body)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", form.FormDataContentType())

	return client.WithToken(as.Token).Do(request)
}

// reviewed asks for the preview and gives the same file with its token.
func (s sent) reviewed(t *testing.T, client *laraveltest.Client, as tests.Person) sent {
	t.Helper()
	var preview struct {
		Data struct {
			Token string `json:"reviewToken"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(s.to(t, client, as, "preview").AssertOK().Body), &preview); err != nil {
		t.Fatal(err)
	}

	return s.with("reviewToken", preview.Data.Token)
}

func (s sent) with(name, value string) sent {
	fields := map[string]string{name: value}
	for name, value := range s.fields {
		if fields[name] == "" {
			fields[name] = value
		}
	}
	s.fields = fields

	return s
}

func csv(table, mode, content string) sent {
	return sent{name: "sales.csv", content: content, table: table, mode: mode}
}

// inFile runs statements in the file of an organization, as the jobs that make copies do.
func inFile(t *testing.T, root string, of tests.Person, statements ...string) string {
	t.Helper()
	file, err := sql.Open("sqlite", filepath.Join(root, "uploads", "org_"+strings.ToLower(of.Organization.ULID)+".sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	for _, statement := range statements[:len(statements)-1] {
		if _, err := file.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	var value any
	if err := file.QueryRow(statements[len(statements)-1]).Scan(&value); err != nil {
		t.Fatal(err)
	}

	return fmt.Sprint(value)
}

func uploadedSource(t *testing.T, client *laraveltest.Client, of tests.Person) string {
	t.Helper()
	found, err := db.Table("data_sources").WhereEq("organization_id", of.Organization.ID).WhereEq("name", "Uploads").WhereNull("deleted_at").
		OrderByDesc("id").Pluck[string](client.Context(), "ulid")
	if err != nil || len(found) == 0 {
		t.Fatal("no connection to the uploads", err)
	}

	return found[0]
}

func TestAReviewIsOnlyGoodForWhatWasSeen(t *testing.T) {
	root := t.TempDir()
	client := tests.New(t, map[string]string{"MD_SQLITE_ROOT": root})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	stale := func(why string, file sent, as tests.Person) {
		t.Helper()
		answer := file.to(t, client, as, "spreadsheet")
		refused(t, answer, http.StatusUnprocessableEntity, "validation.failed")
		if !strings.Contains(answer.Body, "stale_review") {
			t.Errorf("%s: %s", why, answer.Body)
		}
	}

	file := csv("sales", "create", "id,total\n1,10\n").reviewed(t, client, ana)
	if _, err := os.Stat(filepath.Join(root, "uploads")); !os.IsNotExist(err) {
		t.Error("a preview wrote something:", err)
	}
	other := file
	other.content = "id,total\n1,99\n"
	stale("another file", other, ana)
	other = file
	other.table = "orders"
	stale("another table", other, ana)
	stale("other types", file.with("types", `["text","integer"]`), ana)
	stale("another organization", file, bia)
	stale("no such review", file.with("reviewToken", strings.Repeat("0", 64)), ana)
	refused(t, csv("sales", "create", "a\n1\n").to(t, client, ana, "spreadsheet"), http.StatusUnprocessableEntity, "validation.failed")
	if kept[models.UploadImport](t, client) != 0 {
		t.Error("something was imported")
	}

	contains(t, file.to(t, client, ana, "spreadsheet").AssertStatus(http.StatusCreated).Body, `"rowCount":1`)
	stale("the same again", file, ana)
	first := csv("sales", "replace", "id,total\n1,20\n").reviewed(t, client, ana)
	second := csv("sales", "replace", "id,total\n1,30\n").reviewed(t, client, ana)
	first.to(t, client, ana, "spreadsheet").AssertStatus(http.StatusCreated)
	stale("after another import with as many rows", second, ana)
	if got := inFile(t, root, ana, "select total from sales"); got != "20" {
		t.Errorf("the total is %s", got)
	}
}

func TestOfTwoImportsOfTheSameReviewOneIsMade(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_SQLITE_ROOT": t.TempDir()})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	file := csv("sales", "create", "id\n1\n").reviewed(t, client, ana)
	var all sync.WaitGroup
	statuses := make([]int, 12)
	for i := range statuses {
		all.Go(func() { statuses[i] = file.to(t, client, ana, "spreadsheet").Status })
	}
	all.Wait()
	made := 0
	for _, status := range statuses {
		if status == http.StatusCreated {
			made++
		} else if status != http.StatusUnprocessableEntity {
			t.Errorf("got %v", statuses)
		}
	}
	if made != 1 || kept[models.UploadImport](t, client) != 1 || kept[models.DataSource](t, client) != 1 {
		t.Errorf("got %v", statuses)
	}
}

func TestWhoSendsSpreadsheets(t *testing.T) {
	root := t.TempDir()
	client := tests.New(t, map[string]string{"MD_SQLITE_ROOT": root})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	file := csv("sales", "create", "customer,total\nQuiet,10\n")
	for _, what := range []string{"preview", "csv"} {
		refused(t, file.to(t, client, leo, what), http.StatusForbidden, "auth.forbidden")
	}
	file.to(t, client, eva, "csv").AssertStatus(http.StatusCreated)
	again := csv("sales", "replace", "customer\nOther\n")
	token := again.reviewed(t, client, eva)
	source := uploadedSource(t, client, ana)

	nothing := func(as tests.Person, status int, code string) {
		t.Helper()
		refused(t, client.WithToken(as.Token).Get(sending+"history"), status, code)
		for what, file := range map[string]sent{"preview": again, "spreadsheet": token, "csv": again} {
			refused(t, file.to(t, client, as, what), status, code)
		}
		if got := inFile(t, root, ana, "select customer from sales"); got != "Quiet" {
			t.Errorf("the table was changed: %s", got)
		}
	}
	nothing(leo, http.StatusForbidden, "auth.forbidden")

	// Another organization has its own tables, and does not hear of these.
	contains(t, again.to(t, client, bia, "preview").AssertOK().Body, `"existing":null,"canImport":false`)
	contains(t, client.WithToken(bia.Token).Get(sending+"history").AssertOK().Body, `"data":[]`)
	file.to(t, client, bia, "csv").AssertStatus(http.StatusCreated)
	theirs := filepath.Join(root, "uploads", "org_"+strings.ToLower(ana.Organization.ULID)+".sqlite")
	refused(t, client.WithToken(bia.Token).PostJSON("/api/v1/datasources", map[string]any{"name": "x", "engine": "sqlite", "database": theirs}),
		http.StatusUnprocessableEntity, "datasource.invalid")
	owner.PostJSON("/api/v1/datasources", map[string]any{"name": "x", "engine": "sqlite", "database": theirs}).AssertStatus(http.StatusCreated)

	owner.PutJSON("/api/v1/datasources/"+source+"/access", map[string]any{"restricted": true}).AssertOK()
	nothing(eva, http.StatusNotFound, "resource.not_found")
	owner.PutJSON("/api/v1/datasources/"+source+"/access", map[string]any{
		"restricted": true, "userIds": []string{eva.User.ULID}, "userPermissions": map[string]string{eva.User.ULID: "view"},
	}).AssertOK()
	client.WithToken(eva.Token).Get(sending + "history").AssertOK()
	refused(t, again.to(t, client, eva, "csv"), http.StatusForbidden, "auth.forbidden")
}

// The tables stay in the file when their connection goes to the trash. Another connection
// to them would open what was closed.
func TestDeletingARestrictedConnectionDoesNotOpenItsTables(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_SQLITE_ROOT": t.TempDir()})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	owner := client.WithToken(ana.Token)
	csv("salaries", "create", "name,total\nAna,10\n").to(t, client, ana, "csv").AssertStatus(http.StatusCreated)
	source := uploadedSource(t, client, ana)
	owner.PutJSON("/api/v1/datasources/"+source+"/access", map[string]any{"restricted": true}).AssertOK()
	owner.Delete("/api/v1/datasources/" + source).AssertNoContent()

	refused(t, csv("sales", "create", "a\n1\n").to(t, client, eva, "csv"), http.StatusForbidden, "auth.forbidden")
	contains(t, client.WithToken(eva.Token).Get(sending+"history").AssertOK().Body, `"data":[]`)
	contains(t, csv("sales", "create", "a\n1\n").to(t, client, ana, "csv").AssertStatus(http.StatusCreated).Body, `"restricted":true`)
	contains(t, client.WithToken(eva.Token).Get("/api/v1/datasources").AssertOK().Body, `"data":[]`)
}

func TestAnImportChangesOnlyItsTable(t *testing.T) {
	root := t.TempDir()
	client := tests.New(t, map[string]string{"MD_SQLITE_ROOT": root})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	csv("sales", "create", "region,total\nNorth,10\n").to(t, client, ana, "csv").AssertStatus(http.StatusCreated)
	csv("goals", "create", "goal\n7\n").to(t, client, ana, "csv").AssertStatus(http.StatusCreated)
	inFile(t, root, ana, "create table mat_x (v)", "insert into mat_x values (5)", "create view looked as select 1 as v", "select 1")
	widget := ulidOf(t, owner.PostJSON(widgets, map[string]any{
		"name": "Total", "kind": "sql", "dataSourceUlid": uploadedSource(t, client, ana),
		"spec": map[string]any{
			"sql": "select region, total from sales", "map": map[string]any{"labelCol": "region", "valueCol": "total"}, "display": map[string]any{"type": "bar"},
		},
	}).AssertStatus(http.StatusCreated).Body)
	shows := func(total string) {
		t.Helper()
		contains(t, owner.Get(widgets+"/"+widget+"/render").AssertOK().Body, `"value":`+total)
	}
	shows("10")

	// What cannot be read leaves everything as it was, answers included.
	for _, broken := range []string{"region,total\nNorth,10,3\n", "region,total\n\"North,10\n", "", "region,total\n\xff,1\n"} {
		refused(t, csv("sales", "replace", broken).to(t, client, ana, "csv"), http.StatusUnprocessableEntity, "validation.failed")
	}
	imports := kept[models.UploadImport](t, client)
	if status := csv("looked", "replace", "a\n1\n").to(t, client, ana, "csv").Status; status != http.StatusInternalServerError {
		t.Errorf("a view was replaced: %d", status)
	}
	if kept[models.UploadImport](t, client) != imports {
		t.Error("an import that was not made is in the history")
	}
	shows("10")

	// Neither does an import that cannot be recorded.
	never := []string{"CREATE TRIGGER never BEFORE INSERT ON upload_imports BEGIN SELECT RAISE(ABORT, 'no'); END", "DROP TRIGGER never"}
	if tests.Server() != "" {
		never = []string{"ALTER TABLE upload_imports ADD CONSTRAINT never CHECK (false) NOT VALID", "ALTER TABLE upload_imports DROP CONSTRAINT never"}
	}
	if _, err := db.Exec(client.Context(), never[0]); err != nil {
		t.Fatal(err)
	}
	if status := csv("sales", "replace", "region,total\nNorth,200\n").to(t, client, ana, "csv").Status; status != http.StatusInternalServerError {
		t.Errorf("got %d", status)
	}
	if _, err := db.Exec(client.Context(), never[1]); err != nil {
		t.Fatal(err)
	}
	if got := inFile(t, root, ana, "select total from sales"); got != "10" {
		t.Errorf("the table has %s", got)
	}
	shows("10")

	// An answer that was kept is of the table of before.
	csv("sales", "replace", "region,total\nNorth,300\n").to(t, client, ana, "csv").AssertStatus(http.StatusCreated)
	shows("300")
	if got := inFile(t, root, ana, "select (select goal from goals) || (select v from mat_x)"); got != "75" {
		t.Errorf("the other tables have %s", got)
	}
}

func TestNothingInAFileIsTakenForSQL(t *testing.T) {
	root := t.TempDir()
	client := tests.New(t, map[string]string{"MD_SQLITE_ROOT": root})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	for _, table := range []string{`a"b`, "a;drop table x", "Sales", "mat_x", "rollup_x", "sqlite_x", "../x", "x\n", "", strings.Repeat("a", 41)} {
		refused(t, csv(table, "create", "a\n1\n").to(t, client, ana, "csv"), http.StatusUnprocessableEntity, "validation.failed")
	}
	body := csv("sales", "create", "\"a\"\"); drop table sales; --\",Ação,Ação,1st,,select\n'); drop table sales; --,2,3,4,5,6\n").
		to(t, client, ana, "csv").AssertStatus(http.StatusCreated).Body
	for _, name := range []string{"a_drop_table_sales", "acao", "acao_2", "c_1st", "column_5", "select"} {
		contains(t, body, `"name":"`+name+`"`)
	}
	if got := inFile(t, root, ana, `select a_drop_table_sales || acao_2 || "select" from sales`); got != "'); drop table sales; --36" {
		t.Errorf("got %s", got)
	}
	for name, reason := range map[string]string{"sales.png": `"mimes:csv,txt,xlsx,xls,ods"`, "sales": `"mimes:csv,txt,xlsx,xls,ods"`, "sales.xml": `"mimes:csv,txt,xlsx,xls,ods"`, "sales.xls": `"reason":"invalid_file"`} {
		file := csv("other", "create", "a\n1\n")
		file.name = name
		contains(t, file.to(t, client, ana, "csv").AssertStatus(http.StatusUnprocessableEntity).Body, reason)
	}
}

func TestTheSizeOfAnUpload(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_SQLITE_ROOT": t.TempDir(), "MD_UPLOAD_MAX_KB": "20480", "MD_UPLOAD_MAX_COLUMNS": "2"})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	line := strings.Repeat("a", 1<<20) + "\n"
	csv("large", "create", "a\n"+strings.Repeat(line, 19)).to(t, client, ana, "csv").AssertStatus(http.StatusCreated)
	contains(t, csv("larger", "create", "a\n"+strings.Repeat(line, 20)).to(t, client, ana, "csv").AssertStatus(http.StatusUnprocessableEntity).Body, `"max:20480"`)
	csv("largest", "create", "a\n"+strings.Repeat(line, 22)).to(t, client, ana, "csv").AssertStatus(http.StatusRequestEntityTooLarge)
	contains(t, csv("wide", "create", "a,b,c\n").to(t, client, ana, "csv").AssertStatus(http.StatusUnprocessableEntity).Body, "too_many_columns")
}

// SQLite answers 500 columns, and a table with more would only fail when somebody reads it.
func TestATableIsNeverWiderThanWhatCanBeRead(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_SQLITE_ROOT": t.TempDir(), "MD_UPLOAD_MAX_COLUMNS": "2000"})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	header := strings.TrimSuffix(strings.Repeat("a,", 501), ",")
	refusal := csv("wide", "create", header+"\n").to(t, client, ana, "csv").AssertStatus(http.StatusUnprocessableEntity).Body
	contains(t, refusal, "too_many_columns")
	contains(t, refusal, `"limit":500`)
	csv("widest", "create", header[2:]+"\n"+header[2:]+"\n").to(t, client, ana, "csv").AssertStatus(http.StatusCreated)
	source, err := model.Query[models.DataSource]().First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	client.WithToken(ana.Token).PostJSON("/api/v1/datasources/"+source.ULID+"/query", map[string]any{"sql": "SELECT * FROM widest"}).AssertOK()
}

// Without a directory for SQLite any path may be stored, even of a file that comes later.
func TestNobodyWaitsForTheFileOfAnotherOrganization(t *testing.T) {
	here := t.TempDir()
	t.Chdir(here)
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	member := client.WithToken(ana.Token)

	const kept = "storage/app/mad-dash/uploads"
	file := func(of tests.Person) string { return "org_" + strings.ToLower(of.Organization.ULID) + ".sqlite" }
	theirs := filepath.Join(here, kept, file(bia))
	outside := t.TempDir()
	for name, to := range map[string]string{"folder": here, "file": theirs, "inside": filepath.Join(here, "storage")} {
		if err := os.Symlink(to, filepath.Join(outside, name)); err != nil {
			t.Fatal(err)
		}
	}
	paths := map[string]string{
		"whole":           theirs,
		"relative":        filepath.Join(kept, file(bia)),
		"another case":    filepath.Join(here, kept, strings.ToUpper(file(bia))),
		"its journal":     theirs + "-wal",
		"through a link":  filepath.Join(outside, "folder", kept, file(bia)),
		"above a link":    outside + "/inside/../" + kept + "/" + file(bia),
		"back and forth":  here + "/storage/../" + kept + "/./" + file(bia),
		"deeper in there": filepath.Join(here, kept, "x", "y.sqlite"),
	}
	create := func(path string) *webtest.Response {
		return member.PostJSON("/api/v1/datasources", map[string]any{"name": "x", "engine": "sqlite", "database": path})
	}
	for what, path := range paths {
		if what != "above a link" { // it is another place, with nothing in it
			refused(t, create(path), http.StatusUnprocessableEntity, "datasource.invalid")
		}
	}
	create(filepath.Join(here, "later.sqlite")).AssertStatus(http.StatusCreated)

	// However it was stored, it is not read.
	paths["a link to it"] = filepath.Join(outside, "file")
	stored := map[string]string{}
	for what, path := range paths {
		stored[what] = "/api/v1/datasources/" + connect(t, client, ana, func(s *models.DataSource) { s.Database, s.ReadOnly = &path, false }).ULID
	}
	csv("secrets", "create", "a\n42\n").to(t, client, bia, "csv").AssertStatus(http.StatusCreated)
	for what, path := range paths {
		if what != "above a link" {
			refused(t, create(path), http.StatusUnprocessableEntity, "datasource.invalid")
		}
		query := member.PostJSON(stored[what]+"/query", map[string]any{"sql": "SELECT a FROM secrets"})
		schema, test := member.Get(stored[what]+"/schema"), member.PostJSON(stored[what]+"/test", nil)
		if what == "above a link" {
			refused(t, query, http.StatusBadGateway, "datasource.unreachable")
			continue
		}
		refused(t, query, http.StatusUnprocessableEntity, "datasource.invalid")
		refused(t, schema, http.StatusUnprocessableEntity, "datasource.invalid")
		if strings.Contains(test.Body, `"ok":true`) {
			t.Errorf("%s: %s", what, test.Body)
		}
	}

	// Deleting the connection does not delete what is there.
	deeper := paths["deeper in there"]
	if err := errors.Join(os.Mkdir(filepath.Dir(deeper), 0o700), os.WriteFile(deeper, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	for _, url := range stored {
		member.Delete(url).AssertStatus(http.StatusNoContent)
		member.Delete(binned("datasource", url)).AssertStatus(http.StatusNoContent)
	}
	if _, err := os.Stat(deeper); err != nil {
		t.Error(err)
	}
	ulid := uploadedSource(t, client, bia)
	contains(t, client.WithToken(bia.Token).PostJSON("/api/v1/datasources/"+ulid+"/query", map[string]any{"sql": "SELECT a FROM secrets"}).AssertOK().Body, "42")

	csv("mine", "create", "a\n7\n").to(t, client, ana, "csv").AssertStatus(http.StatusCreated)
	create(filepath.Join(outside, "folder", kept, file(ana))).AssertStatus(http.StatusCreated)
}

func TestRowsAreAddedOnlyWhereTheyFit(t *testing.T) {
	root := t.TempDir()
	client := tests.New(t, map[string]string{"MD_SQLITE_ROOT": root})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	csv("sales", "create", "code,total,day\nA1,1.5,2026-01-01\n").to(t, client, ana, "csv").AssertStatus(http.StatusCreated)
	has := func(want string) {
		t.Helper()
		if got := inFile(t, root, ana, "select count(*) || ' ' || sum(total) || ' ' || group_concat(code) from sales"); got != want {
			t.Errorf("the table has %s, not %s", got, want)
		}
	}

	// A code that looks like a number stays a text, and the columns may come in another order.
	csv("sales", "append", "day,code,total\n2026-01-02,007,2\n").to(t, client, ana, "csv").AssertStatus(http.StatusCreated)
	has("2 3.5 A1,007")

	for name, content := range map[string]string{
		"no column":     "code,total\nB1,1\n",
		"one more":      "code,total,day,city\nB1,1,2026-01-03,Rio\n",
		"another type":  "code,total,day\nB1,1,2026-01-03\nB2,many,2026-01-04\n",
		"another day":   "code,total,day\nB1,1,soon\n",
		"half of a row": "code,total,day\nB1,1,2026-01-03\nB2,1,2026-01-03,9\n",
	} {
		refused(t, csv("sales", "append", content).to(t, client, ana, "csv"), http.StatusUnprocessableEntity, "validation.failed")
		if has("2 3.5 A1,007"); t.Failed() {
			t.Fatal(name)
		}
	}
	refused(t, csv("nothing", "append", "a\n1\n").to(t, client, ana, "csv"), http.StatusUnprocessableEntity, "validation.failed")

	// The studio says what is wrong before, and that a file went there already.
	contains(t, csv("sales", "append", "code,total,city\nB1,1,Rio\n").to(t, client, ana, "preview").AssertOK().Body,
		`"canImport":false,"missingColumns":["day"],"extraColumns":["city"]`)
	again := csv("sales", "append", "day,code,total\n2026-01-02,007,2\n")
	contains(t, again.to(t, client, ana, "preview").AssertOK().Body, `"repeated":true`)
	again.reviewed(t, client, ana).to(t, client, ana, "spreadsheet").AssertStatus(http.StatusCreated)
	has("3 5.5 A1,007,007")

	vic := tests.Join(t, client, "vic@example.com", models.Viewer, &ana.Organization)
	refused(t, again.to(t, client, vic, "csv"), http.StatusForbidden, "auth.forbidden")
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	refused(t, again.to(t, client, bia, "csv"), http.StatusUnprocessableEntity, "validation.failed")
}

func TestDeletingATableThatSomebodySent(t *testing.T) {
	root := t.TempDir()
	client := tests.New(t, map[string]string{"MD_SQLITE_ROOT": root})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	contains(t, owner.Get(sending+"tables").AssertOK().Body, `"data":[]`)
	csv("orders", "create", "region,total\nsouth,1\n").to(t, client, ana, "csv").AssertStatus(http.StatusCreated)
	csv("orders", "append", "region,total\nnorth,2\n").to(t, client, ana, "csv").AssertStatus(http.StatusCreated)
	csv("unused", "create", "a\nsecret value\n").to(t, client, ana, "csv").AssertStatus(http.StatusCreated)
	csv("unused", "create", "a\n1\n").to(t, client, bia, "csv").AssertStatus(http.StatusCreated)
	inFile(t, root, ana, "create table mat_copy (a)", "select 1")

	source, err := model.Query[models.DataSource]().WhereEq("ulid", uploadedSource(t, client, ana)).First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	url, _ := modeled(t, client, ana, source, sales())
	folder := ulidOf(t, owner.PostJSON("/api/v1/collections", map[string]any{"name": "Closed"}).AssertStatus(http.StatusCreated).Body)
	owner.PatchJSON(url, map[string]any{"collectionUlid": folder}).AssertOK()
	owner.PutJSON("/api/v1/collections/"+folder+"/access", map[string]any{"restricted": true}).AssertOK()

	list := client.WithToken(eva.Token).Get(sending + "tables").AssertOK().Body
	contains(t, list, `"name":"orders","rowCount":2,`)
	contains(t, list, `"usedBy":{"items":[],"hidden":1}`) // there is a model that she does not know of
	contains(t, list, `"name":"unused","rowCount":1,`)
	lacks(t, list, "mat_copy")
	contains(t, owner.Get(sending+"tables").AssertOK().Body, `"name":"Sales"`)

	remove := func(as tests.Person, table string) *webtest.Response {
		return client.WithToken(as.Token).Delete(sending + "tables/" + table)
	}
	refused(t, client.WithToken(leo.Token).Get(sending+"tables"), http.StatusForbidden, "auth.forbidden")
	refused(t, remove(leo, "unused"), http.StatusForbidden, "auth.forbidden")
	refused(t, remove(bia, "orders"), http.StatusNotFound, "resource.not_found")
	refused(t, remove(ana, "mat_copy"), http.StatusNotFound, "resource.not_found")
	refused(t, remove(eva, "orders"), http.StatusConflict, "uploads.table_in_use")
	owner.PutJSON("/api/v1/datasources/"+source.ULID+"/access", map[string]any{
		"restricted": true, "userIds": []string{eva.User.ULID}, "userPermissions": map[string]string{eva.User.ULID: "view"},
	}).AssertOK()
	refused(t, remove(eva, "unused"), http.StatusForbidden, "auth.forbidden")
	if got := inFile(t, root, ana, "select count(*) from orders, unused"); got != "2" {
		t.Errorf("something was deleted: %s", got)
	}

	remove(ana, "unused").AssertNoContent()
	remove(bia, "unused").AssertNoContent()
	refused(t, remove(ana, "unused"), http.StatusNotFound, "resource.not_found")
	path := filepath.Join(root, "uploads", "org_"+strings.ToLower(ana.Organization.ULID)+".sqlite")
	for _, file := range []string{path, path + "-wal"} {
		if left, err := os.ReadFile(file); err == nil && strings.Contains(string(left), "secret value") {
			t.Errorf("%s still has the rows", filepath.Base(file))
		}
	}
	lacks(t, owner.Get(sending+"history").AssertOK().Body, "unused")
	lacks(t, owner.Get("/api/v1/datasources/"+source.ULID+"/schema").AssertOK().Body, "unused")

	ask := map[string]any{"sql": "SELECT region FROM orders"}
	owner.PostJSON("/api/v1/datasources/"+source.ULID+"/query", ask).AssertOK()
	remove(ana, "orders?anyway=1").AssertNoContent()
	if status := owner.PostJSON("/api/v1/datasources/"+source.ULID+"/query", ask).Status; status == http.StatusOK {
		t.Error("the answer of a table that is gone was kept")
	}
	deleted := lines(t, client, ana, "action=uploaded_table_deleted")
	if len(deleted) != 2 || deleted[0].Details["table"] != "orders" || deleted[0].Details["rows"] != float64(2) {
		t.Errorf("%+v", deleted)
	}
	csv("orders", "create", "region,total\nwest,1\n").to(t, client, ana, "csv").AssertStatus(http.StatusCreated)
}
