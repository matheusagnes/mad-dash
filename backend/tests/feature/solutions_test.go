package feature_test

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"mime/multipart"
	"net/http"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/models"
	"app/tests"
)

const packages = "/api/v1/solution-packages/"

// solution is what an agency configured, and a customer that will get it.
type solution struct {
	t                *testing.T
	client           *laraveltest.Client
	agency, customer tests.Person
	from, to         models.DataSource
	model, chart     string // ULIDs in the agency
	main, details    string // addresses in the agency
}

func agency(t *testing.T) solution {
	t.Helper()
	client := tests.New(t, nil)
	s := solution{t: t, client: client}
	s.agency = tests.Join(t, client, "ana@example.com", models.Owner, nil)
	s.customer = tests.Join(t, client, "bia@example.com", models.Owner, nil)
	s.from, s.to = connect(t, client, s.agency, nil), connect(t, client, s.customer, func(d *models.DataSource) { d.Name = "Customer" })
	_, dataset := modeled(t, client, s.agency, s.from, sales())
	s.model = dataset.ULID
	owner := client.WithToken(s.agency.Token)
	s.chart = drawn(t, client, s.agency, dataset)
	table := ulidOf(t, owner.PostJSON(widgets, map[string]any{
		"name": "Rows", "kind": "sql", "dataSourceUlid": s.from.ULID,
		"spec": map[string]any{"sql": "SELECT region FROM orders ORDER BY region", "display": map[string]any{"type": "table"}},
	}).AssertStatus(http.StatusCreated).Body)
	s.main, s.details = arranged(t, client, s.agency, "Sales", s.chart), arranged(t, client, s.agency, "Details", table)
	owner.PatchJSON(s.main, map[string]any{"filters": []any{map[string]any{
		"key": "region", "label": "Region", "type": "select", "optionsSource": map[string]any{"dataset": s.model, "field": "region"},
	}}}).AssertOK()
	// Each dashboard leads to the other.
	lead := func(widget, to string, spec map[string]any) {
		spec["display"].(map[string]any)["drill"] = map[string]any{
			"enabled": true, "mode": "dashboard", "target": map[string]any{"dashboard": strings.TrimPrefix(to, dashboards+"/")},
			"emit": []any{map[string]any{"from": "region", "as": "region"}},
		}
		owner.PatchJSON(widgets+"/"+widget, map[string]any{"spec": spec}).AssertOK()
	}
	lead(s.chart, s.details, bars("bar"))
	lead(table, s.main, map[string]any{"sql": "SELECT region FROM orders ORDER BY region", "display": map[string]any{"type": "table"}})

	return s
}

func (s solution) export() map[string]any {
	s.t.Helper()
	body := s.client.WithToken(s.agency.Token).Get(packages + "export?dashboard=" + strings.TrimPrefix(s.main, dashboards+"/")).AssertOK().Body
	var document map[string]any
	if err := json.Unmarshal([]byte(body), &document); err != nil {
		s.t.Fatal(err)
	}

	return document
}

func parts(document map[string]any, kind string) []any { return document[kind].([]any) }

func part(document map[string]any, kind, name string) map[string]any {
	i := slices.IndexFunc(parts(document, kind), func(entry any) bool { return entry.(map[string]any)["name"] == name })

	return parts(document, kind)[i].(map[string]any)
}

type planned struct {
	Data struct {
		Entries []struct {
			Kind, Key, Name, Status, Reason, ErrorCode string
			Changes                                    []string
		} `json:"entries"`
		CanApply    bool   `json:"canApply"`
		ReviewToken string `json:"reviewToken"`
		Applied     bool   `json:"applied"`
		Dashboards  []struct {
			ULID, Name string
		} `json:"dashboards"`
	} `json:"data"`
}

// told are the lines of a plan that are not about something unchanged.
func (p planned) told() string {
	lines := []string{}
	for _, entry := range p.Data.Entries {
		if entry.Status != "unchanged" {
			lines = append(lines, strings.Join(strings.Fields(entry.Status+" "+entry.Name+" "+entry.Reason+" "+strings.Join(entry.Changes, ",")), " "))
		}
	}

	return strings.Join(lines, "; ")
}

// asks sends a package. It goes to the connection of the customer unless told otherwise.
func (s solution) asks(as tests.Person, what string, document any, fields map[string]string) *webtest.Response {
	s.t.Helper()
	contents, ok := document.(string)
	if !ok {
		written, err := json.Marshal(document)
		if err != nil {
			s.t.Fatal(err)
		}
		contents = string(written)
	}
	all := map[string]string{"installationKey": "sales", "mapping": "{}"}
	if full, ok := document.(map[string]any); ok && len(parts(full, "sources")) > 0 {
		all["mapping"] = fmt.Sprintf("{%q: %q}", parts(full, "sources")[0].(map[string]any)["key"], s.to.ULID)
	}
	for name, value := range fields {
		all[name] = value
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	file, err := form.CreateFormFile("file", "sales.mad-dash.json")
	if err != nil {
		s.t.Fatal(err)
	}
	file.Write([]byte(contents))
	for name, value := range all {
		form.WriteField(name, value)
	}
	form.Close()
	request, err := http.NewRequest(http.MethodPost, packages+what, &body)
	if err != nil {
		s.t.Fatal(err)
	}
	request.Header.Set("Content-Type", form.FormDataContentType())

	return s.client.WithToken(as.Token).Do(request)
}

func (s solution) read(answer *webtest.Response) planned {
	s.t.Helper()
	var plan planned
	if err := json.Unmarshal([]byte(answer.AssertOK().Body), &plan, json.MatchCaseInsensitiveNames(true)); err != nil {
		s.t.Fatal(err)
	}

	return plan
}

func (s solution) plan(document any) planned {
	s.t.Helper()

	return s.read(s.asks(s.customer, "plan", document, nil))
}

func (s solution) install(document any) planned {
	s.t.Helper()
	plan := s.plan(document)

	return s.read(s.asks(s.customer, "apply", document, map[string]string{"reviewToken": plan.Data.ReviewToken}))
}

// refused also checks that nothing was written.
func (s solution) refused(why string, answer func() *webtest.Response, status int, contains string) {
	s.t.Helper()
	before := s.everything()
	if got := answer(); got.Status != status || !strings.Contains(got.Body, contains) {
		s.t.Errorf("%s: got %d %s", why, got.Status, got.Body)
	}
	if after := s.everything(); after != before {
		s.t.Errorf("%s: something was written: %s, and before %s", why, after, before)
	}
}

func (s solution) everything() string {
	s.t.Helper()

	return fmt.Sprint(kept[models.Dataset](s.t, s.client), kept[models.Widget](s.t, s.client), kept[models.Dashboard](s.t, s.client),
		kept[models.SolutionInstallation](s.t, s.client))
}

func TestASolutionWorksInAnotherOrganization(t *testing.T) {
	s := agency(t)
	document := s.export()
	written, _ := json.Marshal(document)
	for what, secret := range map[string]string{
		"the file": *s.from.Database, "a ULID": s.from.ULID, "the ULID of a model": s.model, "the ULID of a widget": s.chart,
	} {
		if strings.Contains(string(written), secret) {
			t.Errorf("%s is in the package", what)
		}
	}
	contains(t, s.asks(s.customer, "inspect", document, nil).AssertOK().Body, `"counts":{"models":1,"widgets":2,"dashboards":2}`)

	before := s.everything()
	plan := s.plan(document)
	if want := "created Sales; created Revenue; created Rows; created Sales; created Details"; plan.told() != want || !plan.Data.CanApply {
		t.Error(plan.told())
	}
	if s.everything() != before {
		t.Error("a plan wrote something")
	}

	made := s.install(document)
	if !made.Data.Applied || len(made.Data.Dashboards) != 2 {
		t.Fatal(made)
	}
	owner := s.client.WithToken(s.customer.Token)
	main := dashboards + "/" + made.Data.Dashboards[0].ULID
	board := owner.Get(main).AssertOK().Body
	contains(t, board, `"publishedAt":null`)
	contains(t, board, `"timelines":[]`)
	found, err := db.Table("widgets").WhereEq("organization_id", s.customer.Organization.ID).OrderBy("id").Pluck[string](s.client.Context(), "ulid")
	if err != nil || len(found) != 2 {
		t.Fatal(found, err)
	}
	contains(t, owner.Get(rendered(found[0], main)).AssertOK().Body, `"label":"north"`)
	contains(t, owner.Get(widgets+"/"+found[0]).AssertOK().Body, `"dashboard":"`+made.Data.Dashboards[1].ULID+`"`)
	contains(t, owner.Get(widgets+"/"+found[1]).AssertOK().Body, `"dashboard":"`+made.Data.Dashboards[0].ULID+`"`)
	dataset, err := db.Table("datasets").WhereEq("organization_id", s.customer.Organization.ID).Pluck[string](s.client.Context(), "ulid")
	if err != nil || len(dataset) != 1 {
		t.Fatal(dataset, err)
	}
	contains(t, board, `"dataset":"`+dataset[0]+`"`)

	// Once more, and everything is there.
	after := s.everything()
	if plan := s.plan(document); plan.told() != "" || !plan.Data.CanApply {
		t.Error(plan.told())
	}
	s.install(document)
	if s.everything() != after {
		t.Error("the second time made copies")
	}
}

func TestTheBarOfTheFiltersGoesInAPackage(t *testing.T) {
	s := agency(t)
	layout := showing(s.chart)
	layout["width"], layout["filterBar"], layout["manualFilters"] = "fixed", "side", true
	s.client.WithToken(s.agency.Token).PatchJSON(s.main, map[string]any{"layout": layout}).AssertOK()
	made := s.install(s.export())
	board := s.client.WithToken(s.customer.Token).Get(dashboards + "/" + made.Data.Dashboards[0].ULID).AssertOK().Body
	for _, want := range []string{`"width":"fixed"`, `"filterBar":"side"`, `"manualFilters":true`} {
		contains(t, board, want)
	}
}

func TestTheNextVersionOfASolution(t *testing.T) {
	s := agency(t)
	first := s.export()
	made := s.install(first)
	agency, owner := s.client.WithToken(s.agency.Token), s.client.WithToken(s.customer.Token)
	main := dashboards + "/" + made.Data.Dashboards[0].ULID

	// Where the customer files a dashboard is not for the package to say.
	folder := ulidOf(t, owner.PostJSON("/api/v1/collections", map[string]any{"name": "Mine"}).AssertStatus(http.StatusCreated).Body)
	owner.PatchJSON(main, map[string]any{"collectionUlid": folder}).AssertOK()

	agency.PatchJSON(s.main, map[string]any{"name": "Sales 2", "refreshIntervalS": 300}).AssertOK()
	agency.PatchJSON(widgets+"/"+s.chart, map[string]any{"name": "Revenue 2"}).AssertOK()
	definition := sales()
	definition["metrics"] = append(definition["metrics"].([]any), map[string]any{"name": "orders", "agg": "count", "field": "*"})
	agency.PatchJSON("/api/v1/datasets/"+s.model, map[string]any{"definition": definition}).AssertOK()
	second := s.export()
	count := s.everything()
	want := "updated Sales metrics; updated Revenue 2 name; updated Sales 2 name,refresh"
	if plan := s.plan(second); plan.told() != want || !plan.Data.CanApply {
		t.Error(plan.told())
	}
	s.install(second)
	if s.everything() != count {
		t.Error("the update made copies")
	}
	board := owner.Get(main).AssertOK().Body
	contains(t, board, `"name":"Sales 2"`)
	contains(t, board, `"refreshIntervalS":300`)
	contains(t, board, `"ulid":"`+folder+`"`)

	// What is not in the package any more stays, and is called by its name.
	fewer := s.export()
	details := part(fewer, "dashboards", "Details")
	details["layout"] = map[string]any{"tabs": []any{}, "items": []any{}}
	fewer["widgets"] = slices.DeleteFunc(parts(fewer, "widgets"), func(entry any) bool { return entry.(map[string]any)["name"] == "Rows" })
	if plan := s.plan(fewer); plan.told() != "unmanaged Rows; updated Details layout" {
		t.Error(plan.told())
	}

	// What the customer changed is not written over.
	owner.PatchJSON(main, map[string]any{"description": "Ours"}).AssertOK()
	third := s.export()
	part(third, "dashboards", "Sales 2")["name"] = "Sales 3"
	plan := s.plan(third)
	if plan.told() != "conflict Sales 3 local_changes name,description" || plan.Data.CanApply {
		t.Error(plan.told())
	}
	s.refused("local changes", func() *webtest.Response {
		return s.asks(s.customer, "apply", third, map[string]string{"reviewToken": plan.Data.ReviewToken})
	}, http.StatusUnprocessableEntity, "package_conflicts")
	contains(t, owner.Get(main).AssertOK().Body, `"name":"Sales 2"`)

	// Another key is another copy.
	if copied := s.read(s.asks(s.customer, "plan", third, map[string]string{"installationKey": "other"})); strings.Contains(copied.told(), "conflict") {
		t.Error(copied.told())
	}
	// What was deleted does not come back by itself.
	owner.Delete(main).AssertNoContent()
	contains(t, s.plan(second).told(), "conflict Sales 2 missing_resource")
	// A model does not go to another connection.
	other := connect(t, s.client, s.customer, func(d *models.DataSource) { d.Name = "Other" })
	mapping := fmt.Sprintf("{%q: %q}", parts(second, "sources")[0].(map[string]any)["key"], other.ULID)
	contains(t, s.read(s.asks(s.customer, "plan", second, map[string]string{"mapping": mapping})).told(), "conflict Sales source_change_unsupported")
}

func TestAReviewOfASolutionIsGoodForWhatWasReviewed(t *testing.T) {
	s := agency(t)
	document := s.export()
	token := s.plan(document).Data.ReviewToken
	stale := func(why string, as tests.Person, document map[string]any, fields map[string]string) {
		t.Helper()
		sent := map[string]string{"reviewToken": token}
		for name, value := range fields {
			sent[name] = value
		}
		s.refused(why, func() *webtest.Response { return s.asks(as, "apply", document, sent) }, http.StatusUnprocessableEntity, "review_stale")
	}
	changed := s.export()
	changed["name"] = "Another"
	stale("another file", s.customer, changed, nil)
	stale("another installation", s.customer, document, map[string]string{"installationKey": "other"})
	key := parts(document, "sources")[0].(map[string]any)["key"]
	other := connect(t, s.client, s.customer, func(d *models.DataSource) { d.Name = "Other" })
	stale("another connection", s.customer, document, map[string]string{"mapping": fmt.Sprintf("{%q: %q}", key, other.ULID)})
	stale("another organization", s.agency, document, map[string]string{"mapping": fmt.Sprintf("{%q: %q}", key, s.from.ULID)})
	stale("no review", s.customer, document, map[string]string{"reviewToken": strings.Repeat("0", 64)})

	// The connection goes somewhere else after the review.
	path := shop(t)
	if _, err := db.Table("data_sources").WhereEq("id", s.to.ID).Update(s.client.Context(), db.Values{"database": path}); err != nil {
		t.Fatal(err)
	}
	stale("the connection changed", s.customer, document, nil)
}

func TestWhoTakesSolutions(t *testing.T) {
	s := agency(t)
	document := s.export()
	export := packages + "export?dashboard=" + strings.TrimPrefix(s.main, dashboards+"/")
	reader := tests.Join(t, s.client, "leo@example.com", models.Viewer, &s.agency.Organization)
	editor := tests.Join(t, s.client, "eva@example.com", models.Editor, &s.agency.Organization)
	refused(t, s.client.WithToken(reader.Token).Get(export), http.StatusForbidden, "auth.forbidden")
	refused(t, s.client.WithToken(s.customer.Token).Get(export), http.StatusNotFound, "resource.not_found")
	s.client.WithToken(editor.Token).Get(export).AssertOK()

	// Half of a solution is not one: whoever cannot see all of it gets nothing.
	owner := s.client.WithToken(s.agency.Token)
	restrict := func(url string, restricted bool) {
		t.Helper()
		owner.PutJSON(url+"/access", map[string]any{"restricted": restricted}).AssertOK()
	}
	source := "/api/v1/datasources/" + s.from.ULID
	restrict(source, true)
	refused(t, s.client.WithToken(editor.Token).Get(export), http.StatusNotFound, "resource.not_found")
	restrict(source, false)
	folder := "/api/v1/collections/" + ulidOf(t, owner.PostJSON("/api/v1/collections", map[string]any{"name": "Closed"}).AssertStatus(http.StatusCreated).Body)
	owner.PatchJSON(s.details, map[string]any{"collectionUlid": strings.TrimPrefix(folder, "/api/v1/collections/")}).AssertOK()
	restrict(folder, true)
	refused(t, s.client.WithToken(editor.Token).Get(export), http.StatusNotFound, "resource.not_found")

	viewer := tests.Join(t, s.client, "vic@example.com", models.Viewer, &s.customer.Organization)
	builder := tests.Join(t, s.client, "edu@example.com", models.Editor, &s.customer.Organization)
	for _, what := range []string{"inspect", "plan", "apply"} {
		s.refused("a reader", func() *webtest.Response { return s.asks(viewer, what, document, nil) }, http.StatusForbidden, "auth.forbidden")
	}
	plan := s.read(s.asks(builder, "plan", document, nil))
	s.refused("an editor", func() *webtest.Response {
		return s.asks(builder, "apply", document, map[string]string{"reviewToken": plan.Data.ReviewToken})
	}, http.StatusForbidden, "auth.forbidden")
	key := parts(document, "sources")[0].(map[string]any)["key"]
	foreign := map[string]string{"mapping": fmt.Sprintf("{%q: %q}", key, s.from.ULID)}
	s.refused("the connection of another organization", func() *webtest.Response { return s.asks(s.customer, "plan", document, foreign) }, http.StatusNotFound, "resource.not_found")

	made := s.install(document)
	owner = s.client.WithToken(s.customer.Token)
	target := "/api/v1/datasources/" + s.to.ULID
	restrict(target, true)
	s.refused("a closed connection", func() *webtest.Response { return s.asks(builder, "plan", document, nil) }, http.StatusNotFound, "resource.not_found")
	restrict(target, false)

	// Two dashboards go to a folder: first closed to the editor, and then read only.
	main := dashboards + "/" + made.Data.Dashboards[0].ULID
	folder = "/api/v1/collections/" + ulidOf(t, owner.PostJSON("/api/v1/collections", map[string]any{"name": "Closed"}).AssertStatus(http.StatusCreated).Body)
	owner.PatchJSON(main, map[string]any{"name": "Secret name", "collectionUlid": strings.TrimPrefix(folder, "/api/v1/collections/")}).AssertOK()
	restrict(folder, true)
	without := s.export()
	lead := part(without, "widgets", "Rows")["spec"].(map[string]any)["display"].(map[string]any)
	delete(lead, "drill")
	without["dashboards"] = slices.DeleteFunc(parts(without, "dashboards"), func(entry any) bool { return entry.(map[string]any)["name"] == "Sales" })
	contains(t, s.read(s.asks(s.customer, "plan", without, nil)).told(), "unmanaged Secret name")
	if told := s.read(s.asks(builder, "plan", without, nil)).told(); strings.Contains(told, "unmanaged") {
		t.Error("the editor hears of what is closed:", told)
	}
	contains(t, s.read(s.asks(builder, "plan", document, nil)).told(), "conflict Sales missing_resource")
	owner.PatchJSON(main, map[string]any{"name": "Sales"}).AssertOK()
	owner.PutJSON(folder+"/access", map[string]any{
		"restricted": true, "userIds": []string{builder.User.ULID}, "userPermissions": map[string]string{builder.User.ULID: "view"},
	}).AssertOK()
	part(document, "dashboards", "Sales")["name"] = "Sales 2"
	if told := s.read(s.asks(builder, "plan", document, nil)).told(); told != "conflict Sales 2 read_only name" {
		t.Error(told)
	}
	if told := s.plan(document).told(); told != "updated Sales 2 name" {
		t.Error(told)
	}
}

func TestPackagesThatAreRefused(t *testing.T) {
	s := agency(t)
	for name, c := range map[string]struct {
		change func(map[string]any)
		reason string
	}{
		"another version":        {func(d map[string]any) { d["version"] = 2 }, "unsupported_version"},
		"something else":         {func(d map[string]any) { d["users"] = []any{} }, "unknown_keys"},
		"another format":         {func(d map[string]any) { d["format"] = "x" }, `"format"`},
		"a key with a path":      {func(d map[string]any) { d["key"] = "../x" }, `"key"`},
		"two of the same key":    {func(d map[string]any) { d["models"] = append(parts(d, "models"), parts(d, "models")[0]) }, "distinct"},
		"more in an entry":       {func(d map[string]any) { part(d, "models", "Sales")["organization"] = 1 }, `"models.0"`},
		"no connection":          {func(d map[string]any) { d["sources"] = []any{} }, "unknown_reference"},
		"no model":               {func(d map[string]any) { part(d, "widgets", "Revenue")["model"] = "x" }, "unknown_reference"},
		"a lead to nowhere":      {func(d map[string]any) { d["dashboards"] = parts(d, "dashboards")[:1] }, "unknown_reference"},
		"a card of nothing":      {func(d map[string]any) { d["widgets"] = parts(d, "widgets")[:1] }, "unknown_reference"},
		"options of nothing":     {func(d map[string]any) { options(d)["dataset"] = "x" }, "unknown_reference"},
		"a ULID for a reference": {func(d map[string]any) { options(d)["dataset"] = s.model }, "unknown_reference"},
		"a list that is not one": {func(d map[string]any) { d["models"] = map[string]any{"a": parts(d, "models")[0]} }, "invalid_document"},
		"another engine":         {func(d map[string]any) { part(d, "sources", "Shop")["engine"] = "postgres" }, "engine_mismatch"},
	} {
		document := s.export()
		c.change(document)
		s.refused(name, func() *webtest.Response { return s.asks(s.customer, "plan", document, nil) }, http.StatusUnprocessableEntity, c.reason)
	}
	document := s.export()
	for mapping, reason := range map[string]string{
		`{}`: "missing_source", `[]`: "missing_source", `3`: "invalid_mapping", `[1]`: "invalid_mapping", `{`: "invalid_mapping",
		fmt.Sprintf(`{%q: %q, "x": "y"}`, parts(document, "sources")[0].(map[string]any)["key"], s.to.ULID): "unknown_source",
	} {
		s.refused(mapping, func() *webtest.Response {
			return s.asks(s.customer, "plan", document, map[string]string{"mapping": mapping})
		}, http.StatusUnprocessableEntity, reason)
	}
	for contents, reason := range map[string]string{"": "invalid_json", "{": "invalid_json", "3": "invalid_document", "[]": "invalid_document", strings.Repeat(" ", 8<<20+1): `"max:8192"`} {
		s.refused(reason, func() *webtest.Response { return s.asks(s.customer, "inspect", contents, nil) }, http.StatusUnprocessableEntity, reason)
	}

	// What can be read and does not work is told next to what does.
	for name, c := range map[string]struct {
		change func(map[string]any)
		told   string
	}{
		"SQL that writes": {func(d map[string]any) {
			part(d, "widgets", "Rows")["spec"].(map[string]any)["sql"] = "DELETE FROM orders"
		}, "conflict Rows not_select"},
		"a metric that is not there": {func(d map[string]any) {
			part(d, "models", "Sales")["definition"].(map[string]any)["metrics"].([]any)[0].(map[string]any)["name"] = "x"
		}, "conflict Revenue invalid_definition"},
		"a card out of the grid": {func(d map[string]any) {
			part(d, "dashboards", "Sales")["layout"].(map[string]any)["items"].([]any)[0].(map[string]any)["w"] = 99
		}, "conflict Sales invalid_layout"},
	} {
		document := s.export()
		c.change(document)
		plan := s.plan(document)
		if contains(t, plan.told(), c.told); plan.Data.CanApply {
			t.Errorf("%s may be applied", name)
		}
	}
}

func options(document map[string]any) map[string]any {
	return part(document, "dashboards", "Sales")["filters"].([]any)[0].(map[string]any)["optionsSource"].(map[string]any)
}

func TestASolutionIsInstalledWholeOrNotAtAll(t *testing.T) {
	s := agency(t)
	document := s.export()
	never := "CREATE TRIGGER never BEFORE INSERT ON solution_installations BEGIN SELECT RAISE(ABORT, 'no'); END"
	if tests.Server() != "" {
		never = "ALTER TABLE solution_installations ADD CONSTRAINT never CHECK (false) NOT VALID"
	}
	token := s.plan(document).Data.ReviewToken
	if _, err := db.Exec(s.client.Context(), never); err != nil {
		t.Fatal(err)
	}
	s.refused("it could not be recorded", func() *webtest.Response {
		return s.asks(s.customer, "apply", document, map[string]string{"reviewToken": token})
	}, http.StatusInternalServerError, "")
}
