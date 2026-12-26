package feature_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/engine/sqlgen"
	"app/models"
	"app/rowaccess"
	"app/services"
	"app/sources"
	"app/tenant"
	"app/tests"
)

// policy talks to the row policies of a source as one administrator.
type policy struct {
	t      *testing.T
	client *laraveltest.Client
	url    string
}

func (p policy) field(body, name string) string {
	p.t.Helper()
	var answer struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &answer); err != nil {
		p.t.Fatal(err)
	}
	text, _ := answer.Data[name].(string)
	if text == "" {
		p.t.Fatal("no", name, "in", body)
	}
	p.client.Travel(time.Minute) // there is a limit of requests

	return text
}

func (p policy) baseline() string {
	p.t.Helper()

	return p.field(p.client.Get(p.url).AssertOK().Body, "baseline")
}

func (p policy) review(baseline string, rules any) string {
	p.t.Helper()

	return p.field(p.client.PostJSON(p.url+"/review", map[string]any{"baseline": baseline, "rules": rules}).AssertOK().Body, "reviewToken")
}

func (p policy) save(rules any) {
	p.t.Helper()
	baseline := p.baseline()
	p.client.PutJSON(p.url, map[string]any{
		"baseline": baseline, "rules": rules, "reviewToken": p.review(baseline, rules),
	}).AssertOK()
}

func only(column string, grants ...map[string]any) []map[string]any {
	return []map[string]any{{"name": "orders", "mode": "filter", "column": column, "grants": grants}}
}

func to(kind, ulid string, values ...any) map[string]any {
	return map[string]any{kind: ulid, "values": values}
}

func TestAReviewIsOnlyGoodForWhatWasReviewed(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bob := tests.Join(t, client, "bob@example.com", models.Admin, &ana.Organization)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	url := "/api/v1/datasources/" + connect(t, client, ana, nil).ULID + "/row-policy"
	owner, admin := policy{t, client.WithToken(ana.Token), url}, policy{t, client.WithToken(bob.Token), url}
	south, north := only("region", to("user", eva.User.ULID, "south")), only("region", to("user", eva.User.ULID, "north"))
	put := func(as policy, baseline, token string, rules any) string {
		return as.client.PutJSON(url, map[string]any{"baseline": baseline, "reviewToken": token, "rules": rules}).Body
	}

	refused(t, client.WithToken(eva.Token).Get(url), http.StatusForbidden, "auth.forbidden")
	baseline := owner.baseline()
	token := owner.review(baseline, south)
	if body := put(owner, baseline, token, north); !strings.Contains(body, "row_policy_review_stale") {
		t.Error("other rules:", body)
	}
	if body := put(admin, admin.baseline(), token, south); !strings.Contains(body, "row_policy_review_stale") {
		t.Error("another administrator:", body)
	}
	if body := put(admin, baseline, token, south); !strings.Contains(body, "row_policy_baseline_stale") {
		t.Error("the baseline of another administrator:", body)
	}
	if body := put(owner, baseline, token, south); !strings.Contains(body, `"rulesCount":1`) {
		t.Error(body)
	}
	if body := put(owner, baseline, token, south); !strings.Contains(body, "row_policy_baseline_stale") {
		t.Error("twice:", body)
	}

	// A member who leaves takes the review with them.
	baseline = owner.baseline()
	token = owner.review(baseline, north)
	if err := model.Update(client.Context(), &eva.Membership, db.Values{"role": models.Viewer}); err != nil {
		t.Fatal(err)
	}
	if body := put(owner, baseline, token, north); !strings.Contains(body, "row_policy_baseline_stale") {
		t.Error("after a member changed:", body)
	}
}

func TestRowPoliciesThatAreRefused(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	gone := tests.Join(t, client, "gone@example.com", models.Viewer, &ana.Organization)
	if err := model.Update(client.Context(), &gone.User, db.Values{"deactivated_at": "2026-01-01 00:00:00"}); err != nil {
		t.Fatal(err)
	}
	url := "/api/v1/datasources/" + connect(t, client, ana, nil).ULID + "/row-policy"
	owner := policy{t, client.WithToken(ana.Token), url}
	baseline := owner.baseline()

	all := map[string]any{"name": "orders", "mode": "all"}
	for reason, rules := range map[string]any{
		"table_not_in_schema":           []any{map[string]any{"name": "customers", "mode": "all"}},
		"duplicate_table":               []any{all, map[string]any{"name": "orders", "schema": "main", "mode": "all"}},
		"all_has_assignments":           []any{map[string]any{"name": "orders", "mode": "all", "grants": []any{}}},
		"column_or_assignments_missing": only("country"),
		"subject_not_active":            only("region", to("user", gone.User.ULID, "south")),
		"assignment_subject_required":   only("region", map[string]any{"values": []any{}}),
		"duplicate_assignment":          only("region", to("user", ana.User.ULID, "a"), to("user", ana.User.ULID, "b")),
		"value_type_mismatch":           only("id", to("user", ana.User.ULID, "one")),
	} {
		body := owner.client.PostJSON(url+"/review", map[string]any{"baseline": baseline, "rules": rules}).Body
		if !strings.Contains(body, "row_policy_"+reason) {
			t.Errorf("%s: %s", reason, body)
		}
		owner.client.Travel(time.Minute)
	}
	// Someone of another organization is as unknown as anybody.
	body := owner.client.PostJSON(url+"/review", map[string]any{
		"baseline": baseline, "rules": only("region", to("user", bia.User.ULID, "south")),
	}).Body
	if !strings.Contains(body, "row_policy_subject_not_active") {
		t.Error(body)
	}
}

// read is what a member gets of the orders, through the only door that the product has.
func read(t *testing.T, client *laraveltest.Client, person tests.Person, source models.DataSource) ([][]any, error) {
	t.Helper()
	membership := person.Membership
	membership.Organization = &person.Organization
	ctx := tenant.WithMembership(client.Context(), &membership)
	answer, err := services.From(ctx).Databases.Read(ctx, &source, sources.Origin{Name: "test"}, sources.Keep{}, func(rows *sqlgen.RowScope) (*sqlgen.Query, error) {
		return sqlgen.Preview(rows, "orders", source.Engine, nil, 10)
	})
	if err != nil {
		return nil, err
	}

	return answer.Rows, nil
}

func TestAMemberReadsOnlyTheRowsOpenToThem(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	vic := tests.Join(t, client, "vic@example.com", models.Viewer, &ana.Organization)
	source := connect(t, client, ana, func(s *models.DataSource) { s.RowSecurityEnabled = true })
	fingerprint, err := rowaccess.Fingerprint(&source)
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Update(client.Context(), &source, db.Values{"row_security_connection_hash": fingerprint}); err != nil {
		t.Fatal(err)
	}
	owner := client.WithToken(ana.Token)
	owner.PostJSON("/api/v1/organizations/current/groups", map[string]any{"name": "North", "userIds": []string{eva.User.ULID}}).AssertStatus(http.StatusCreated)
	group, err := model.Query[models.AccessGroup]().First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	rules := policy{t, owner, "/api/v1/datasources/" + source.ULID + "/row-policy"}
	expect := func(person tests.Person, want ...[]any) {
		t.Helper()
		rows, err := read(t, client, person, source)
		if err != nil || len(rows) != len(want) || len(want) > 0 && !reflect.DeepEqual(rows, want) {
			t.Errorf("%s reads %v, %v", person.User.Name, rows, err)
		}
	}
	first, second, third := []any{int64(1), "south", 10.0}, []any{int64(2), "south", 20.0}, []any{int64(3), "north", 5.0}

	if _, err := read(t, client, eva, source); err == nil || !strings.Contains(err.Error(), "scope") {
		t.Error("a table without a rule was read:", err)
	}
	rules.save(only("region", to("user", vic.User.ULID, "south"), to("group", group.ULID, "north")))
	expect(ana, first, second, third)
	expect(vic, first, second)
	expect(eva, third)

	// Exactly the value that was reviewed: no spaces taken away, no empty for nothing.
	rules.save(only("region", to("user", vic.User.ULID, " south ", "")))
	expect(vic)
	expect(eva)
	rules.save([]map[string]any{{"name": "orders", "mode": "all"}})
	expect(vic, first, second, third)
	rules.save([]map[string]any{})
	if _, err := read(t, client, vic, source); err == nil {
		t.Error("the rules were taken away and the table stayed open")
	}
}

func TestAPreviewIsWhatTheMemberWouldRead(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	source := connect(t, client, ana, nil)
	url := "/api/v1/datasources/" + source.ULID + "/row-policy"
	owner := policy{t, client.WithToken(ana.Token), url}
	rules := only("region", to("user", eva.User.ULID, "north"))
	baseline := owner.baseline()
	token := owner.review(baseline, rules)

	body := owner.client.PostJSON(url+"/preview", map[string]any{
		"baseline": baseline, "reviewToken": token, "rules": rules, "person": eva.User.ULID, "tableIndex": 0,
	}).AssertOK().Body
	if !strings.Contains(body, `"mode":"filtered"`) || !strings.Contains(body, `"rows":[[3,"north",5]]`) {
		t.Error(body)
	}
	if saved, err := model.Query[models.DataSourceRowRule]().Count(client.Context()); saved != 0 || err != nil {
		t.Error("the preview saved something", saved, err)
	}
	run, err := model.Query[models.QueryRun]().OrderByDesc("id").First(client.Context())
	if err != nil || run.Source != "policy_preview" || *run.UserID != ana.User.ID {
		t.Errorf("%+v %v", run, err)
	}
}

// uploads connects the file that the uploads of an organization go to.
func uploads(t *testing.T, client *laraveltest.Client, of tests.Person, protected bool) models.DataSource {
	t.Helper()
	directory := filepath.Join(filepath.Dir(shop(t)), "uploads")
	file := filepath.Join(directory, "org_"+strings.ToLower(of.Organization.ULID)+".sqlite")
	if err := os.Mkdir(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(shop(t), file); err != nil {
		t.Fatal(err)
	}

	return connect(t, client, of, func(s *models.DataSource) { s.RowSecurityEnabled, s.Database = protected, &file })
}

// imported records that somebody sent the table of orders.
func imported(t *testing.T, client *laraveltest.Client, source models.DataSource) {
	t.Helper()
	path, err := filepath.EvalSymlinks(*source.Database)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(path))
	if err := db.Table("upload_imports").Insert(client.Context(), db.Values{
		"ulid": models.NewULID(client.Context()), "organization_id": source.OrganizationID, "table_name": "orders", "file_name": "orders.csv",
		"file_hash": "x", "mode": "replace", "row_count": 3, "columns": "[]", "storage_fingerprint": hex.EncodeToString(sum[:]),
	}); err != nil {
		t.Fatal(err)
	}
}

// The file of uploads also keeps copies made from other sources, with every row in them.
func TestCopiesInTheFileOfUploadsStayClosed(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	vic := tests.Join(t, client, "vic@example.com", models.Viewer, &ana.Organization)
	source := uploads(t, client, ana, true)
	fingerprint, err := rowaccess.Fingerprint(&source)
	if err != nil {
		t.Fatal(err)
	}
	ctx := client.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(model.Update(ctx, &source, db.Values{"row_security_connection_hash": fingerprint}))
	must(model.Create(ctx, &models.DataSourceRowRule{
		OrganizationID: ana.Organization.ID, DataSourceID: source.ID, Table: "orders", Mode: "all",
	}))
	if _, err := read(t, client, vic, source); err == nil {
		t.Error("a table that nobody imported was read")
	}

	imported(t, client, source)
	if rows, err := read(t, client, vic, source); err != nil || len(rows) != 3 {
		t.Error(rows, err)
	}
}
