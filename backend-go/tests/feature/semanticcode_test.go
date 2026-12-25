package feature_test

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/web"
	"go.laravel.com/webtest"

	"app/engine/modelcode"
	"app/models"
	"app/permissions"
	"app/semantic"
	"app/tenant"
	"app/tests"
)

const code = "/api/v1/semantic-code/"

// salesFile is the model of sales as a file. What is in extra goes at the end.
func salesFile(slug, extra string) string {
	return `version: 1
model: ` + slug + `
name: Sales
source: shop
status: draft
primary: o
tables:
  - {alias: o, table: orders}
fields:
  - {name: region, type: string, table: o, column: region}
  - {name: total, type: number, table: o, column: total}
metrics:
  - {name: revenue, agg: sum, field: total}
` + extra
}

const everyDay = "materialization: {mode: table, schedule: {kind: daily, hour: 5, timezone: UTC}}\n"

// send uploads files in a zip.
func send(t *testing.T, client *laraveltest.Client, as tests.Person, url string, files modelcode.Files, prune string) *webtest.Response {
	t.Helper()
	packed, err := files.Pack()
	if err != nil {
		t.Fatal(err)
	}

	return sendBytes(t, client, as, url, packed, prune)
}

func sendBytes(t *testing.T, client *laraveltest.Client, as tests.Person, url string, contents []byte, prune string) *webtest.Response {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	file, err := form.CreateFormFile("file", "models.zip")
	if err != nil {
		t.Fatal(err)
	}
	file.Write(contents)
	if prune != "" {
		form.WriteField("prune", prune)
	}
	form.Close()
	request, err := http.NewRequest(http.MethodPost, code+url, &body)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", form.FormDataContentType())

	return client.WithToken(as.Token).Do(request)
}

func dataset(t *testing.T, client *laraveltest.Client, slug string) models.Dataset {
	t.Helper()
	found, err := model.Query[models.Dataset]().WhereEq("slug", slug).First(client.Context())
	if err != nil {
		t.Fatal(slug, err)
	}

	return found
}

func TestModelsGoFromOneOrganizationToAnother(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	connect(t, client, ana, nil)
	connect(t, client, bia, func(source *models.DataSource) { source.Name = "SHOP" })
	mine := modelcode.Files{"models/sales.yaml": salesFile("sales", "description: Old\ncollection: north-region\n"+everyDay)}

	contains(t, send(t, client, ana, "import", mine, "").AssertOK().Body, `"created":1`)
	created := dataset(t, client, "sales")
	if created.OrganizationID != ana.Organization.ID || created.CreatedBy == nil || *created.CreatedBy != ana.User.ID {
		t.Errorf("got %+v", created)
	}
	contains(t, client.WithToken(ana.Token).Get("/api/v1/datasets").AssertOK().Body, `"name":"North Region"`)
	contains(t, *created.Materialization, `"hour":5`)

	archive := client.WithToken(ana.Token).Get(code + "archive").AssertOK()
	files, err := modelcode.Unpack([]byte(archive.Body))
	if err != nil || len(files) != 2 {
		t.Fatalf("got %v (%v)", files, err)
	}
	contains(t, send(t, client, ana, "plan", files, "").AssertOK().Body, `"unchanged":1`)
	contains(t, send(t, client, bia, "import", files, "").AssertOK().Body, `"applied":true`)
	if again := client.WithToken(bia.Token).Get(code + "archive").AssertOK(); again.Body != archive.Body {
		t.Error("the files of a copy are not the files of the original")
	}
	contains(t, client.WithToken(ana.Token).Get("/api/v1/datasets").AssertOK().Body, `"total":1`)
}

func TestFilesShowOnlyWhatTheMemberMaySee(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	source := connect(t, client, ana, nil)
	modeled(t, client, ana, source, sales())
	files := modelcode.Files{"sales.yaml": salesFile("sales", "")}

	contains(t, send(t, client, eva, "plan", files, "").AssertOK().Body, `"unchanged":1`)
	refused(t, send(t, client, eva, "import", files, ""), http.StatusForbidden, "auth.forbidden")

	client.WithToken(ana.Token).PutJSON("/api/v1/datasources/"+source.ULID+"/access", map[string]any{"restricted": true}).AssertOK()
	for range 2 {
		archive := client.WithToken(eva.Token).Get(code + "archive").AssertOK()
		if inside, err := modelcode.Unpack([]byte(archive.Body)); err != nil || len(inside) != 1 {
			t.Errorf("got %v (%v)", inside, err)
		}
		plan := send(t, client, eva, "plan", files, "1").AssertOK().Body
		contains(t, plan, `"reason":"unknown_source","available":[]`)
		contains(t, plan, `"removed":0`)

		// Neither does a deleted model become known.
		client.WithToken(ana.Token).Delete("/api/v1/datasets/" + dataset(t, client, "sales").ULID)
	}

	connect(t, client, eva, func(source *models.DataSource) { source.Name = "Mine" })
	taken := modelcode.Files{"sales.yaml": strings.Replace(salesFile("sales", ""), "source: shop", "source: mine", 1)}
	contains(t, send(t, client, eva, "plan", taken, "").AssertOK().Body, `"reason":"slug_taken"`)
}

func TestAnImportIsAllOrNothing(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	connect(t, client, ana, nil)
	send(t, client, ana, "import", modelcode.Files{"old.yaml": salesFile("old", "")}, "").AssertOK()
	files := modelcode.Files{
		"good.yaml":  salesFile("good", "collection: fresh\n"),
		"wrong.yaml": strings.Replace(salesFile("wrong", ""), "field: total", "field: totl", 1),
	}

	answer := send(t, client, ana, "import", files, "1")
	refused(t, answer, http.StatusUnprocessableEntity, "validation.failed")
	answer.AssertNothingReported()
	contains(t, answer.Body, `"suggestion":"total"`)
	client.AssertDatabaseCount("datasets", 1)
	client.AssertDatabaseCount("collections", 0)
	client.AssertDatabaseHas("datasets", db.Values{"slug": "old", "deleted_at": nil})

	files["wrong.yaml"] = salesFile("right", "")
	contains(t, send(t, client, ana, "import", files, "0").AssertOK().Body, `"unmanaged":1`)
	client.AssertDatabaseHas("datasets", db.Values{"slug": "old", "deleted_at": nil})
	contains(t, send(t, client, ana, "import", files, "1").AssertOK().Body, `"removed":1`)
	client.AssertDatabaseHas("datasets", db.Values{"slug": "old", "deleted_by": ana.User.ID})
}

// Somebody creates a model after the plan was made and before it is applied.
func TestAPlanThatIsLateChangesNothing(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	connect(t, client, ana, nil)
	ctx := tenant.WithMembership(client.Context(), &models.Membership{Organization: &ana.Organization, Role: models.Owner})
	may, err := permissions.Of(ctx)
	if err != nil {
		t.Fatal(err)
	}
	late, err := semantic.ReadCode(ctx, may)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := late.Plan(modelcode.Files{"a.yaml": salesFile("a", "collection: fresh\n"), "b.yaml": salesFile("b", "")}, false)
	if err != nil {
		t.Fatal(err)
	}
	send(t, client, ana, "import", modelcode.Files{"b.yaml": salesFile("b", "")}, "").AssertOK()

	if err := late.Apply(ctx, plan); web.StatusOf(err) != http.StatusConflict {
		t.Errorf("got %v", err)
	}
	client.AssertDatabaseCount("datasets", 1)
	client.AssertDatabaseCount("collections", 0)
}

func TestWhatIsInTheTrashStopsAFile(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	connect(t, client, ana, nil)
	filed := modelcode.Files{"sales.yaml": salesFile("sales", "collection: old\n")}
	send(t, client, ana, "import", filed, "").AssertOK()
	folder, err := model.Query[models.Collection]().First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Update(client.Context(), &folder, db.Values{"deleted_at": time.Now()}); err != nil {
		t.Fatal(err)
	}

	contains(t, send(t, client, ana, "import", filed, "").AssertOK().Body, `"unchanged":1`) // where it already was
	filed["other.yaml"] = salesFile("other", "collection: old\n")
	contains(t, send(t, client, ana, "plan", filed, "").AssertOK().Body, `"reason":"collection_in_trash"`)

	send(t, client, ana, "import", modelcode.Files{"other.yaml": salesFile("other", "")}, "1").AssertOK()
	contains(t, send(t, client, ana, "plan", modelcode.Files{"sales.yaml": salesFile("sales", "")}, "").AssertOK().Body, `"reason":"slug_in_trash"`)
}

func TestAnImportKeepsTheCopyThatIsStillGood(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	connect(t, client, ana, nil)
	apply := func(extra string) models.Dataset {
		t.Helper()
		send(t, client, ana, "import", modelcode.Files{"sales.yaml": salesFile("sales", extra)}, "").AssertOK()

		return dataset(t, client, "sales")
	}
	stored := apply(everyDay)
	made := strings.Replace(*stored.Materialization, `"idle"`, `"ok"`, 1)
	made = strings.Replace(made, `"token":null`, `"token":"t1"`, 1)
	if err := model.Update(client.Context(), &stored, db.Values{"materialization": made, "verified_at": time.Now()}); err != nil {
		t.Fatal(err)
	}

	later := apply(strings.Replace(everyDay, "hour: 5", "hour: 6", 1) + "description: Said\n")
	contains(t, *later.Materialization, `"hour":6`)
	contains(t, *later.Materialization, `"token":"t1"`)
	if later.Version != 1 || !later.Stands() {
		t.Errorf("no definition changed, and got version %d, verified %v", later.Version, later.Stands())
	}

	other := apply(everyDay + "joins: []\ncollection: null\n") // the same thing in other words
	contains(t, *other.Materialization, `"token":"t1"`)

	files := modelcode.Files{"sales.yaml": strings.NewReplacer("agg: sum", "agg: avg", "draft", "active").
		Replace(salesFile("sales", strings.Replace(everyDay, "hour: 5", "hour: 7", 1)))}
	send(t, client, ana, "import", files, "").AssertOK()
	changed := dataset(t, client, "sales")
	contains(t, *changed.Materialization, `"hour":7`)
	contains(t, *changed.Materialization, `"token":null`)
	if changed.Version != 2 || changed.Stands() || changed.Status != "active" {
		t.Errorf("got version %d, verified %v, %s", changed.Version, changed.Stands(), changed.Status)
	}

	off := apply("")
	contains(t, *off.Materialization, `"mode":"off"`)
	contains(t, *off.Materialization, `"token":null`)
}

func TestFilesThatAreNotModels(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_UPLOAD_MAX_KB": "1"})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)

	refused(t, sendBytes(t, client, ana, "plan", []byte("not a zip"), ""), http.StatusUnprocessableEntity, "validation.failed")
	large := sendBytes(t, client, ana, "plan", make([]byte, 1025), "")
	contains(t, large.Body, `"details":{"file":["max:1"]}`)
	contains(t, sendBytes(t, client, ana, "plan", make([]byte, 1024), "").Body, "unreadable_archive")
	contains(t, sendBytes(t, client, ana, "plan", nil, "maybe").Body, `"prune":["boolean"]`)
	contains(t, client.WithToken(ana.Token).PostJSON(code+"plan", map[string]any{"file": "models.zip"}).Body, `"file":["file"`)
	contains(t, client.WithToken(ana.Token).PostJSON(code+"plan", nil).Body, `"file":["required"]`)
}

func TestModelsAsFilesFromTheConsole(t *testing.T) {
	client := tests.New(t, nil)
	directory := t.TempDir()
	in := filepath.Join(directory, "in")
	write := func(name, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(directory, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(directory, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("in/models/sales.yaml", salesFile("sales", "collection: new\n"))

	client.CommandArgs([]string{"mad-dash:import", in}).AssertExitCode(2).AssertErrorOutputContains("There is no organization yet.")
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	connect(t, client, ana, nil)
	client.CommandArgs([]string{"mad-dash:import", in, "--dry-run"}).AssertSuccessful().AssertOutputContains("1 created")
	client.AssertDatabaseCount("datasets", 0)
	client.CommandArgs([]string{"mad-dash:import", in}).AssertSuccessful().AssertErrorOutputContains("Applied: 1 created")
	if created := dataset(t, client, "sales"); created.CreatedBy != nil || created.OrganizationID != ana.Organization.ID {
		t.Errorf("got %+v", created)
	}

	tests.Join(t, client, "bia@example.com", models.Owner, nil)
	client.CommandArgs([]string{"mad-dash:import", in}).AssertExitCode(2).AssertErrorOutputContains("work-of-ana-example-com, work-of-bia-example-com")
	client.CommandArgs([]string{"mad-dash:import", in, "--org=nobody"}).AssertExitCode(2)
	client.CommandArgs([]string{"mad-dash:import", in + "x", "--org=" + ana.Organization.Slug}).AssertExitCode(2)

	out := filepath.Join(directory, "out")
	write("out/models/sales.yaml", "# owned by the team of data\nversion: 1\n")
	write("out/models/gone.yaml", "version: 1\n")
	client.CommandArgs([]string{"mad-dash:export", "--org=" + ana.Organization.Slug}).AssertExitCode(2)
	client.CommandArgs([]string{"mad-dash:export", "--org=" + ana.Organization.Slug, "--out=" + out}).AssertSuccessful().
		AssertOutputContains("models/sales.yaml").AssertErrorOutputContains("models/gone.yaml was not written now")
	written, err := os.ReadFile(filepath.Join(out, "models", "sales.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	contains(t, string(written), "# owned by the team of data\nversion: 1\nmodel: sales\n")
	client.CommandArgs([]string{"mad-dash:export", "--org=" + ana.Organization.Slug, "--out=" + out, "--model=salles"}).
		AssertFailed().AssertErrorOutputContains(`there is no model "salles"`)

	write("in/models/sales.yaml", strings.Replace(salesFile("sales", ""), "field: total", "field: totl", 1))
	client.CommandArgs([]string{"mad-dash:validate", in}).AssertExitCode(1).AssertErrorOutputContains("models/sales.yaml: Metric 'revenue'")
	client.CommandArgs([]string{"mad-dash:validate", in, "--engine=oracle"}).AssertExitCode(2)
	client.CommandArgs([]string{"mad-dash:import", in, "--org=" + ana.Organization.Slug}).AssertExitCode(1).AssertOutputContains("conflict")
	write("in/models/sales.yaml", salesFile("other", ""))
	client.CommandArgs([]string{"mad-dash:validate", in, "--json"}).AssertSuccessful().AssertOutputContains(`"warnings": 1`)

	prune := []string{"mad-dash:import", in, "--org=" + ana.Organization.Slug, "--prune"}
	question := "Some models have no file and go to the trash. Continue?"
	client.CommandArgs(prune, laraveltest.Answer(question, "no")).AssertExitCode(1)
	client.AssertDatabaseHas("datasets", db.Values{"slug": "sales", "deleted_at": nil})
	client.CommandArgs(prune).AssertSuccessful().AssertErrorOutputContains("1 created, 0 updated, 1 moved to the trash")
	if gone := dataset(t, client, "sales"); gone.DeletedAt == nil || gone.DeletedBy != nil {
		t.Errorf("got %+v", gone)
	}
}
