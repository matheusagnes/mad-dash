package feature_test

import (
	"crypto/rand"
	stdmaps "maps"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/contentcode"
	"app/engine/modelcode"
	"app/models"
	"app/tests"
)

const contentCode = "/api/v1/content-code/"

type contentPlan struct {
	Entries           []struct{ Kind, Key, Status string }
	Counts            map[string]int
	CanApply, Applied bool
	Published         int
	Review, Commit    string
}

// written makes one thing of each kind and gives them as files.
func inFiles(t *testing.T, client *laraveltest.Client, as tests.Person, source models.DataSource) modelcode.Files {
	t.Helper()
	owner := client.WithToken(as.Token)
	_, dataset := modeled(t, client, as, source, sales())
	collection := ulidOf(t, owner.PostJSON("/api/v1/collections", map[string]any{"name": "North"}).AssertStatus(http.StatusCreated).Body)
	card := drawn(t, client, as, dataset)
	owner.PatchJSON(widgets+"/"+card, map[string]any{"collectionUlid": collection}).AssertOK()
	board := arranged(t, client, as, "Sales", card)
	owner.PostJSON("/api/v1/snippets", map[string]any{"name": "recent", "sql": "total > 1"}).AssertStatus(http.StatusCreated)
	owner.PostJSON("/api/v1/glossary", map[string]any{"name": "Revenue", "definition": "What was paid.\nWithout taxes."}).AssertStatus(http.StatusCreated)
	line := ulidOf(t, owner.PostJSON("/api/v1/timelines", map[string]any{"name": "Prices", "icon": "flag", "color": "#112233"}).AssertStatus(http.StatusCreated).Body)
	owner.PostJSON("/api/v1/timelines/"+line+"/events", map[string]any{"title": "New prices", "at": "2026-02-03", "allDay": true}).AssertStatus(http.StatusCreated)
	owner.PostJSON(board+"/publish", nil).AssertOK()

	return asFiles(t, client, as)
}

func asFiles(t *testing.T, client *laraveltest.Client, as tests.Person) modelcode.Files {
	t.Helper()

	return data[struct{ Files modelcode.Files }](t, client.WithToken(as.Token).Get(contentCode+"files").AssertOK()).Files
}

func planFiles(t *testing.T, client *laraveltest.Client, as tests.Person, body map[string]any) contentPlan {
	t.Helper()

	return data[contentPlan](t, client.WithToken(as.Token).PostJSON(contentCode+"plan", body).AssertOK())
}

func TestTheContentGoesToAnotherOrganization(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	password := "the-password-" + rand.Text()
	source := connect(t, client, ana, func(source *models.DataSource) { source.Password = &password })
	connect(t, client, bia, nil)
	files := inFiles(t, client, ana, source)

	for _, name := range []string{
		"collections/north.yaml", "models/sales.yaml", "snippets/recent.yaml", "glossary/terms.yaml", "timelines/prices.yaml",
		"cards/revenue.yaml", "dashboards/sales.yaml",
	} {
		if files[name] == "" {
			t.Errorf("there is no %s in %v", name, slices.Sorted(stdmaps.Keys(files)))
		}
	}
	whole := strings.Join(slices.Collect(stdmaps.Values(files)), "\n")
	for _, secret := range []string{password, *source.Database, source.ULID, "ana@example.com"} {
		if strings.Contains(whole, secret) {
			t.Errorf("the files have %q", secret)
		}
	}
	if again := asFiles(t, client, ana); !stdmaps.Equal(again, files) {
		t.Error("two exports with nothing changed are not the same")
	}
	archive := client.WithToken(ana.Token).Get(contentCode + "archive").AssertOK()
	if inside, err := contentcode.Set.Unpack([]byte(archive.Body)); err != nil || !stdmaps.Equal(inside, files) {
		t.Errorf("the archive has other files (%v)", err)
	}
	if plan := planFiles(t, client, ana, map[string]any{"files": files}); plan.Counts["unchanged"] != len(plan.Entries) || !plan.CanApply {
		t.Errorf("a plan of the same files says %+v", plan.Counts)
	}

	plan := planFiles(t, client, bia, map[string]any{"files": files})
	if plan.Counts["created"] != len(plan.Entries) || !plan.CanApply {
		t.Fatalf("got %+v", plan.Counts)
	}
	other := client.WithToken(bia.Token)
	applied := data[contentPlan](t, other.PostJSON(contentCode+"import", map[string]any{"files": files, "review": plan.Review, "publish": true}).AssertOK())
	if !applied.Applied || applied.Published != 1 {
		t.Errorf("got %+v", applied)
	}
	if copied := asFiles(t, client, bia); !stdmaps.Equal(copied, files) {
		for name := range files {
			if copied[name] != files[name] {
				t.Errorf("%s is\n%s\nand was\n%s", name, copied[name], files[name])
			}
		}
	}
	// It works there, and nothing of it is shared.
	card := client.WithToken(bia.Token).Get(widgets).AssertOK().Body
	contains(t, other.Get(widgets+"/"+firstULID(t, card)+"/render").AssertOK().Body, `"type":"bar"`)
	refused(t, client.WithToken(ana.Token).Get(widgets+"/"+firstULID(t, card)), http.StatusNotFound, "resource.not_found")
	client.AssertDatabaseHas("audit_events", db.Values{"organization_id": bia.Organization.ID, "action": models.ContentApplied})
}

func firstULID(t *testing.T, list string) string {
	t.Helper()
	_, after, found := strings.Cut(list, `"ulid":"`)
	if !found {
		t.Fatalf("no ulid in %s", list)
	}

	return after[:26]
}

func TestAChangeInAFileIsOneChangeInAPlan(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	files := inFiles(t, client, ana, connect(t, client, ana, nil))

	// Only what is sent is looked at, and what it names may be here already.
	renamed := modelcode.Files{"cards/revenue.yaml": strings.Replace(files["cards/revenue.yaml"], "name: Revenue", "name: Income", 1)}
	plan := planFiles(t, client, ana, map[string]any{"files": renamed})
	if plan.Counts["updated"] != 1 || plan.Counts["unmanaged"] == 0 || plan.Counts["removed"] != 0 {
		t.Errorf("got %+v", plan.Counts)
	}

	// What somebody reviewed is what is applied.
	owner.PostJSON("/api/v1/snippets", map[string]any{"name": "late", "sql": "1 = 1"}).AssertStatus(http.StatusCreated)
	card := firstULID(t, owner.Get(widgets).Body)
	owner.PatchJSON(widgets+"/"+card, map[string]any{"description": "Changed meanwhile"}).AssertOK()
	stale := owner.PostJSON(contentCode+"import", map[string]any{"files": renamed, "review": plan.Review})
	contains(t, stale.Body, `"reason":"review_stale"`)
	refused(t, stale, http.StatusConflict, "version.conflict")

	// One wrong file stops them all.
	broken := stdmaps.Clone(renamed)
	broken["cards/lost.yaml"] = "version: 1\ncard: lost\nname: Lost\nkind: model\nmodel: nobody\nspec: {}\n"
	plan = planFiles(t, client, ana, map[string]any{"files": broken})
	if plan.CanApply || plan.Counts["conflict"] != 1 {
		t.Errorf("got %+v", plan.Counts)
	}
	refused(t, owner.PostJSON(contentCode+"import", map[string]any{"files": broken}), http.StatusUnprocessableEntity, "validation.failed")
	contains(t, owner.Get(widgets+"/"+card).AssertOK().Body, `"name":"Revenue"`)

	// Pruning is only what somebody asked for, and it may be brought back.
	delete(files, "snippets/recent.yaml")
	owner.PostJSON(contentCode+"import", map[string]any{"files": files}).AssertOK()
	contains(t, owner.Get("/api/v1/snippets").AssertOK().Body, `"recent"`)
	owner.PostJSON(contentCode+"import", map[string]any{"files": files, "prune": true}).AssertOK()
	if list := owner.Get("/api/v1/snippets").AssertOK().Body; strings.Contains(list, `"recent"`) || strings.Contains(list, `"late"`) {
		t.Errorf("they are still in %s", list)
	}
}

func TestCollectionsInsideOfOthersGoTogether(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	const folders = "/api/v1/collections"
	// By their names, the one inside is made before the one around it.
	around := ulidOf(t, owner.PostJSON(folders, map[string]any{"name": "Zone", "official": true}).AssertStatus(http.StatusCreated).Body)
	owner.PostJSON(folders, map[string]any{"name": "Area", "parentUlid": around}).AssertStatus(http.StatusCreated)
	owner.PostJSON(folders+"/mine", nil).AssertOK()
	files := asFiles(t, client, ana)
	contains(t, files["collections/area.yaml"], "parent: zone")
	contains(t, files["collections/zone.yaml"], "official: true")

	other := client.WithToken(bia.Token)
	other.PostJSON(contentCode+"import", map[string]any{"files": files}).AssertOK()
	if copied := asFiles(t, client, bia); !reflect.DeepEqual(copied, files) {
		t.Errorf("got %v instead of %v", copied, files)
	}
	if plan := planFiles(t, client, bia, map[string]any{"files": files}); plan.Counts["unchanged"] != len(files) {
		t.Errorf("the same files again are %+v", plan.Counts)
	}

	for name, sent := range map[string]modelcode.Files{
		"unknown_reference": {"collections/a.yaml": "version: 1\ncollection: a\nname: A\nparent: nowhere\n"},
		"too_deep": {
			"collections/a.yaml": "version: 1\ncollection: a\nname: A\nparent: b\n", "collections/b.yaml": "version: 1\ncollection: b\nname: B\nparent: a\n",
		},
	} {
		if plan := planFiles(t, client, bia, map[string]any{"files": sent}); plan.CanApply {
			t.Errorf("%s may be applied: %+v", name, plan.Entries)
		}
		contains(t, other.PostJSON(contentCode+"plan", map[string]any{"files": sent}).AssertOK().Body, `"reason":"`+name+`"`)
	}
}

// Who reviews a plan knows that a file takes something to where more people see it.
func TestAFileThatOpensSomethingSaysSo(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	owner := client.WithToken(ana.Token)
	files := inFiles(t, client, ana, connect(t, client, ana, nil))
	const folders = "/api/v1/collections"
	closed := ulidOf(t, owner.PostJSON(folders, map[string]any{"name": "Board"}).AssertStatus(http.StatusCreated).Body)
	owner.PutJSON(folders+"/"+closed+"/access", map[string]any{"restricted": true}).AssertOK()
	owner.PostJSON(folders, map[string]any{"name": "Papers", "parentUlid": closed}).AssertStatus(http.StatusCreated)
	card := firstULID(t, owner.Get(widgets).Body)
	owner.PatchJSON(widgets+"/"+card, map[string]any{"collectionUlid": closed}).AssertOK()

	in := func(collection string) modelcode.Files {
		return modelcode.Files{"cards/revenue.yaml": strings.Replace(files["cards/revenue.yaml"], "collection: north", "collection: "+collection, 1)}
	}
	fresh := in("fresh")
	fresh["collections/fresh.yaml"] = "version: 1\ncollection: fresh\nname: Fresh\n"
	kept := in("fresh")
	kept["collections/fresh.yaml"] = fresh["collections/fresh.yaml"] + "parent: papers\n"
	for name, test := range map[string]struct {
		files modelcode.Files
		opens bool
	}{
		"to one that everybody sees": {in("north"), true}, "to a new one": {fresh, true},
		"inside of the closed one": {in("papers"), false}, "to a new one inside of it": {kept, false},
	} {
		body := owner.PostJSON(contentCode+"plan", map[string]any{"files": test.files}).AssertOK().Body
		if says := strings.Contains(body, `"access_opens"`) && strings.Contains(body, `"file":"cards/revenue.yaml"`); says != test.opens {
			t.Errorf("%s: %s", name, body)
		}
	}
	client.AssertDatabaseMissing("audit_events", db.Values{"action": models.AccessChanged, "subject_name": "Revenue"})
	owner.PostJSON(contentCode+"import", map[string]any{"files": in("north")}).AssertOK()
	client.AssertDatabaseHas("audit_events", db.Values{"action": models.AccessChanged, "subject_name": "Revenue"})
}

func TestOnlyAdministratorsWorkWithFiles(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	people := map[string]tests.Person{
		"an editor": tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization),
		"a reader":  tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization),
	}
	count := 0
	eachRoute(t, "/api/v1/content-code/", func(name, method, address string) {
		count++
		for who, person := range people {
			request, _ := http.NewRequest(method, address, nil)
			if answer := client.WithToken(person.Token).Do(request); answer.Status != http.StatusForbidden {
				t.Errorf("%s answers %d to %s", name, answer.Status, who)
			}
		}
	})
	if count != 10 {
		t.Errorf("%d routes", count)
	}

	// A key for everything else does not take the content out.
	content := limited(t, client, ana, models.Admin, "content:write", "models:write", "widgets:write", "dashboards:write")
	refused(t, client.WithToken(content.Key).Get(contentCode+"files"), http.StatusForbidden, "auth.forbidden")
	client.WithToken(limited(t, client, ana, models.Admin, "code:read").Key).Get(contentCode + "files").AssertOK()
}

func TestFilesOfSomebodyElseAreOnlyText(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	for name, body := range map[string]string{
		"an alias that grows": "version: 1\ncollection: a\nname: &a [x,x]\ndescription: [*a,*a]\n",
		"another version":     "version: 9\ncollection: a\nname: A\n",
		"a key nobody knows":  "version: 1\ncollection: a\nname: A\nowner: ana\n",
		"no slug":             "version: 1\ncollection: ../a\nname: A\n",
	} {
		plan := planFiles(t, client, ana, map[string]any{"files": modelcode.Files{"collections/a.yaml": body}})
		if plan.CanApply {
			t.Errorf("%s is applied: %+v", name, plan.Counts)
		}
	}
	// Whatever is not in the folders of the content is not even read.
	plan := planFiles(t, client, ana, map[string]any{"files": map[string]string{"../../etc/passwd": "x", "hooks/post.sh": "x", "README.md": "x"}})
	if len(plan.Entries) != 0 {
		t.Errorf("got %+v", plan.Entries)
	}
	owner.PostJSON(contentCode+"plan", map[string]any{"files": map[string]any{"cards/a.yaml": 1}}).AssertStatus(http.StatusUnprocessableEntity)
}

// forge is a git server with one repository, that asks for a token.
type forge struct {
	t      *testing.T
	folder string // the repository, without files checked out
	url    string
	asked  []string // the credentials
}

func forged(t *testing.T) *forge {
	t.Helper()
	program, err := exec.LookPath("git")
	if err != nil {
		t.Skip("there is no git here")
	}
	root := t.TempDir()
	f := &forge{t: t, folder: filepath.Join(root, "content.git")}
	f.git(root, "init", "-q", "--bare", "-b", "main", f.folder)
	f.git(f.folder, "config", "http.receivepack", "true")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, password, _ := r.BasicAuth()
		f.asked = append(f.asked, password)
		if password != "right" {
			w.Header().Set("WWW-Authenticate", "Basic")
			w.WriteHeader(http.StatusUnauthorized)

			return
		}
		(&cgi.Handler{Path: program, Args: []string{"http-backend"}, Env: []string{
			"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1", "REMOTE_USER=tester", "GIT_CONFIG_NOSYSTEM=1", "HOME=" + root,
		}}).ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	f.url = server.URL + "/content.git"

	return f
}

func (f *forge) git(in string, arguments ...string) string {
	f.t.Helper()
	command := exec.Command("git", append([]string{"-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false"}, arguments...)...)
	command.Dir = in
	out, err := command.CombinedOutput()
	if err != nil {
		f.t.Fatalf("git %v: %v\n%s", arguments, err, out)
	}

	return strings.TrimSpace(string(out))
}

// commit writes files to main, as somebody who works there.
func (f *forge) commit(files map[string]string, more func(folder string)) string {
	f.t.Helper()
	folder := f.t.TempDir()
	f.git(folder, "clone", "-q", f.folder, ".")
	f.git(folder, "checkout", "-q", "-B", "main")
	for name, text := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(folder, name)), 0o755); err != nil {
			f.t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o644); err != nil {
			f.t.Fatal(err)
		}
	}
	if more != nil {
		more(folder)
	}
	f.git(folder, "add", "-A")
	f.git(folder, "commit", "-q", "-m", "By hand")
	f.git(folder, "push", "-q", "origin", "main")

	return f.git(folder, "rev-parse", "HEAD")
}

const collectionFile = "version: 1\ncollection: north\nname: North\n"

func TestTheContentOfARepository(t *testing.T) {
	server := forged(t)
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	repository := contentCode + "repository"
	settings := func(change map[string]any) map[string]any {
		all := map[string]any{"url": server.url, "branch": "main", "folder": "bi", "token": "right"}
		stdmaps.Copy(all, change)

		return all
	}
	secret := filepath.Join(t.TempDir(), "secret.yaml")
	if err := os.WriteFile(secret, []byte("version: 1\ncollection: stolen\nname: Stolen\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	contains(t, owner.PutJSON(repository, settings(nil)).AssertStatus(http.StatusBadGateway).Body, `"reason":"empty"`)
	first := server.commit(map[string]string{"bi/collections/north.yaml": collectionFile, "bi/README.md": "Ours", "Makefile": "all:"}, func(folder string) {
		if err := os.Symlink(secret, filepath.Join(folder, "bi/collections/stolen.yaml")); err != nil {
			t.Fatal(err)
		}
	})
	contains(t, owner.PutJSON(repository, settings(map[string]any{"token": "wrong"})).AssertStatus(http.StatusBadGateway).Body, `"reason":"refused"`)
	contains(t, owner.PutJSON(repository, settings(map[string]any{"branch": "nope"})).AssertStatus(http.StatusBadGateway).Body, `"reason":"no_branch"`)
	for _, wrong := range []map[string]any{
		{"url": "file:///etc"}, {"url": "ssh://git@example.com/a"}, {"url": strings.Replace(server.url, "http://", "http://me:right@", 1)},
		{"branch": "--upload-pack=x"}, {"branch": "a..b"}, {"folder": "../x"}, {"folder": "/etc"}, {"folder": "a/.git"},
	} {
		client.Travel(time.Minute) // there is a limit of requests
		owner.PutJSON(repository, settings(wrong)).AssertStatus(http.StatusUnprocessableEntity)
	}
	client.Travel(time.Minute)
	contains(t, owner.Get(repository).AssertOK().Body, `"data":null`)

	saved := owner.PutJSON(repository, settings(nil)).AssertOK().Body
	contains(t, saved, `"hasToken":true`)
	if strings.Contains(saved+owner.Get(repository).AssertOK().Body, "right") {
		t.Error("the token comes back")
	}
	stored, err := model.Query[models.ContentRepository]().First(client.Context())
	if err != nil || strings.Contains(*stored.Token, "right") {
		t.Errorf("the token is stored as it is (%v)", err)
	}
	contains(t, client.WithToken(bia.Token).Get(repository).AssertOK().Body, `"data":null`)
	refused(t, client.WithToken(bia.Token).PostJSON(repository+"/plan", nil), http.StatusNotFound, "resource.not_found")

	// A link to another file is not a file.
	plan := data[contentPlan](t, owner.PostJSON(repository+"/plan", nil).AssertOK())
	if plan.Commit != first || len(plan.Entries) != 1 || plan.Entries[0].Key != "north" {
		t.Fatalf("got %s %+v", plan.Commit, plan.Entries)
	}
	second := server.commit(map[string]string{"bi/collections/south.yaml": "version: 1\ncollection: south\nname: South\n"}, nil)
	contains(t, owner.PostJSON(repository+"/import", map[string]any{"commit": first}).AssertStatus(http.StatusConflict).Body, "review_stale")
	owner.PostJSON(repository+"/import", map[string]any{"commit": second}).AssertOK()
	contains(t, owner.Get(repository).AssertOK().Body, `"appliedCommit":"`+second+`"`)
	contains(t, owner.Get("/api/v1/collections").AssertOK().Body, `"South"`)

	// A proposal is another branch over what was read. Everything that is not of the content stays.
	contains(t, owner.PostJSON(repository+"/propose", map[string]any{"message": "Nothing"}).AssertStatus(http.StatusUnprocessableEntity).Body, "nothing_to_propose")
	owner.PostJSON("/api/v1/collections", map[string]any{"name": "West"}).AssertStatus(http.StatusCreated)
	refused(t, owner.PostJSON(repository+"/propose", map[string]any{"message": "West", "branch": "main"}), http.StatusUnprocessableEntity, "repository.invalid")
	proposed := owner.PostJSON(repository+"/propose", map[string]any{"message": "Add the west"}).AssertStatus(http.StatusCreated)
	proposed.Status = http.StatusOK
	made := data[struct {
		Branch, Commit string
		Files          int
	}](t, proposed)
	if made.Files != 1 || !strings.HasPrefix(made.Branch, "mad-dash/") {
		t.Errorf("got %+v", made)
	}
	if main := server.git(server.folder, "rev-parse", "main"); main != second {
		t.Error("the branch that is read has changed")
	}
	if changed := server.git(server.folder, "diff", "--name-status", second, made.Commit); changed != "A\tbi/collections/west.yaml" {
		t.Errorf("the proposal changes %q", changed)
	}
	if who := server.git(server.folder, "log", "-1", "--format=%ae %s", made.Branch); strings.Contains(who, "ana@example.com") || !strings.HasSuffix(who, " Add the west") {
		t.Errorf("the commit is of %q", who)
	}
	server.git(server.folder, "fsck", "--strict")
	refusedBranch := owner.PostJSON(repository+"/propose", map[string]any{"message": "Again", "branch": made.Branch})
	if refusedBranch.Status == http.StatusCreated && server.git(server.folder, "rev-parse", made.Branch) != made.Commit {
		t.Error("a branch that somebody had was changed")
	}

	// Another server never hears the token of this one.
	thief := forged(t)
	owner.PutJSON(repository, map[string]any{"url": thief.url, "branch": "main"}).AssertStatus(http.StatusBadGateway)
	if slices.Contains(thief.asked, "right") {
		t.Error("the token went to another server")
	}
	owner.Delete(repository).AssertNoContent()
	client.AssertDatabaseCount("content_repositories", 0)
	for _, action := range []models.AuditAction{models.RepositoryChanged, models.ContentProposed} {
		client.AssertDatabaseHas("audit_events", db.Values{"organization_id": ana.Organization.ID, "action": action})
	}
}

func TestARepositoryOfTheInternalNetworkIsNotRead(t *testing.T) {
	server := forged(t)
	client := tests.New(t, map[string]string{"MD_BLOCK_PRIVATE_NETWORKS": "true"})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	for _, address := range []string{server.url, strings.Replace(server.url, "http://", "https://", 1), "https://169.254.169.254/latest"} {
		client.WithToken(ana.Token).PutJSON(contentCode+"repository", map[string]any{"url": address, "branch": "main", "token": "right"}).
			AssertStatus(http.StatusUnprocessableEntity)
	}
	if len(server.asked) != 0 {
		t.Error("it was asked all the same")
	}
}

// Cards may read other cards, be the goals of each other, and be only for one dashboard. All of
// it arrives where nothing of it was there before.
func TestCardsThatLeadToOthersGoTogether(t *testing.T) {
	r := reused(t, nil)
	r.owner.PatchJSON(widgets+"/"+r.ofSales, map[string]any{"name": "Zones"}).AssertOK()
	board := arranged(t, r.client, r.ana, "Sales")
	home := map[string]any{"dashboardUlid": strings.TrimPrefix(board, dashboards+"/")}
	r.make(t, "A question of a question", about(r.ofSales), nil)
	r.make(t, "Bosses", joinedTo(map[string]any{"model": r.regions.ULID}, "called", "boss"), map[string]any{"datasetUlid": r.sales.ULID})
	r.make(t, "Tables", joinedTo(map[string]any{"table": "regions"}, "name", "boss"), map[string]any{"datasetUlid": r.sales.ULID, "dashboardUlid": home["dashboardUlid"]})
	against := func(card string) map[string]any {
		return map[string]any{"query": map[string]any{"dimensions": []string{"region"}, "metrics": []string{"revenue"}},
			"display": map[string]any{"type": "bar", "style": map[string]any{"goals": []any{map[string]any{"card": card}}}}}
	}
	first := r.make(t, "Each", against(r.ofSales), map[string]any{"datasetUlid": r.sales.ULID})
	second := r.make(t, "Other", against(first), map[string]any{"datasetUlid": r.sales.ULID})
	r.owner.PatchJSON(widgets+"/"+first, map[string]any{"spec": against(second)}).AssertOK()

	files := asFiles(t, r.client, r.ana)
	for name, want := range map[string]string{
		"cards/a-question-of-a-question.yaml": "widget: ", "cards/tables.yaml": "dashboard: sales", "cards/each.yaml": "card: other", "cards/other.yaml": "card: each",
	} {
		contains(t, files[name], want)
	}
	for name, text := range files {
		if anyULID.MatchString(strings.ToUpper(text)) {
			t.Errorf("%s has an id: %s", name, text)
		}
	}
	there := connect(t, r.client, r.bia, nil)
	(&told{t: t, source: there}).exec(`CREATE TABLE regions (name TEXT, boss TEXT)`)
	other := r.client.WithToken(r.bia.Token)
	if plan := other.PostJSON(contentCode+"plan", map[string]any{"files": files}).AssertOK().Body; !strings.Contains(plan, `"canApply":true`) {
		t.Fatalf("got %s", plan)
	}
	other.PostJSON(contentCode+"import", map[string]any{"files": files}).AssertOK()
	if copied := asFiles(t, r.client, r.bia); !stdmaps.Equal(copied, files) {
		t.Errorf("the copy is %v\nand not %v", copied, files)
	}

	// The file of a card says no more than the studio lets somebody do.
	for name, body := range map[string]string{
		"a card of the library":   strings.Replace(files["cards/bosses.yaml"], "kind: model\n", "dashboard: sales\nkind: model\n", 1),
		"a collection of its own": strings.Replace(files["cards/tables.yaml"], "dashboard: sales\n", "collection: finance\ndashboard: sales\n", 1),
		"no such dashboard":       strings.Replace(files["cards/tables.yaml"], "dashboard: sales\n", "dashboard: nowhere\n", 1),
	} {
		if plan := planFiles(t, r.client, r.bia, map[string]any{"files": map[string]string{"cards/x.yaml": body}}); plan.CanApply {
			t.Errorf("%s is applied: %+v", name, plan.Entries)
		}
	}
	stranger := map[string]string{"dashboards/another.yaml": "version: 1\ndashboard: another\nname: Another\nlayout:\n  items:\n    - {id: a, widget: tables, x: 0, y: 0, w: 4, h: 4}\n"}
	if plan := planFiles(t, r.client, r.bia, map[string]any{"files": stranger}); plan.CanApply {
		t.Error("a dashboard shows the card that is only for another")
	}
	stranger["dashboards/another.yaml"] = "version: 1\ndashboard: another\nname: Another\nlayout:\n  items:\n    - {kind: text, id: a, text: 'It was {{tables.s1.total}}'}\n  figures:\n    - {key: tables, widget: tables}\n"
	contains(t, r.client.WithToken(r.bia.Token).PostJSON(contentCode+"import", map[string]any{"files": stranger}).AssertStatus(http.StatusUnprocessableEntity).Body, "only_on_dashboard")
	circle := map[string]string{"cards/zones.yaml": strings.NewReplacer("card: a-question-of-a-question", "card: zones", "widget: revenue", "widget: zones").Replace(files["cards/a-question-of-a-question.yaml"])}
	if plan := planFiles(t, r.client, r.bia, map[string]any{"files": circle}); plan.CanApply {
		t.Error("a card reads its own answer")
	}

	// What is only for a dashboard goes and comes back with it.
	delete(files, "dashboards/sales.yaml")
	delete(files, "cards/tables.yaml")
	other.PostJSON(contentCode+"import", map[string]any{"files": files, "prune": true}).AssertOK()
	trashed := other.Get("/api/v1/trash").AssertOK().Body
	contains(t, trashed, `"Sales"`)
	gone, err := model.Query[models.Dashboard]().WhereEq("organization_id", r.bia.Organization.ID).WhereEq("slug", "sales").First(r.client.Context())
	if err != nil {
		t.Fatal(err)
	}
	other.PostJSON("/api/v1/trash/dashboard/"+gone.ULID+"/restore", nil)
	if back := asFiles(t, r.client, r.bia); back["cards/tables.yaml"] == "" {
		t.Error("the dashboard came back without its card")
	}
}
