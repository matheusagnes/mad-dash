package feature_test

import (
	"encoding/json/v2"
	"net/http"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"app/models"
	"app/tests"
)

type inventoried struct {
	ULID, Seal, Classification string
}

func inventory(t *testing.T, client *laraveltest.Client, as tests.Person) map[string]inventoried {
	t.Helper()
	var answer struct {
		Data struct{ Connections []inventoried }
	}
	body := client.WithToken(as.Token).Get("/api/v1/organizations/current/data-access-inventory").AssertOK().Body
	if err := json.Unmarshal([]byte(body), &answer, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}
	found := map[string]inventoried{}
	for _, one := range answer.Data.Connections {
		found[one.ULID] = one
	}
	if len(found) == 0 {
		t.Fatal("no connections in", body)
	}

	return found
}

// The rules of one connection close the others until somebody says that they are open.
func TestTurningTheRulesOn(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	source, other, third := connect(t, client, ana, nil), connect(t, client, ana, nil), connect(t, client, ana, nil)
	owner, editor := client.WithToken(ana.Token), client.WithToken(eva.Token)
	rules := policy{t, owner, "/api/v1/datasources/" + source.ULID + "/row-policy"}
	rules.save(only("region", to("user", eva.User.ULID, "south")))
	schema := func(of models.DataSource) string { return "/api/v1/datasources/" + of.ULID + "/schema" }
	const off = "/api/v1/organizations/current/row-security"
	editor.Get(schema(source)).AssertOK()

	baseline, seals := rules.baseline(), inventory(t, client, ana)
	open := func(of models.DataSource, seal string) []any {
		return []any{map[string]any{"ulid": of.ULID, "seal": seal}}
	}
	body := map[string]any{"mode": "rules", "baseline": baseline, "open": open(other, seals[other.ULID].Seal)}
	refused(t, editor.PutJSON(rules.url+"/protection", body), http.StatusForbidden, "auth.forbidden")
	refused(t, client.WithToken(bia.Token).PutJSON(rules.url+"/protection", body), http.StatusNotFound, "resource.not_found")
	refused(t, editor.Delete(off), http.StatusForbidden, "auth.forbidden")
	for name, wrong := range map[string]map[string]any{
		"another baseline":  {"mode": "rules", "baseline": strings.Repeat("0", 64)},
		"another seal":      {"mode": "rules", "baseline": baseline, "open": open(other, strings.Repeat("0", 64))},
		"open and by rules": {"mode": "rules", "baseline": baseline, "open": open(source, seals[source.ULID].Seal)},
	} {
		t.Run(name, func(t *testing.T) {
			if answer := owner.PutJSON(rules.url+"/protection", wrong); answer.Status != http.StatusConflict {
				t.Errorf("got %d %s", answer.Status, answer.Body)
			}
			editor.Get(schema(other)).AssertOK() // nothing was half done
		})
	}

	owner.PutJSON(rules.url+"/protection", body).AssertOK()
	contains(t, editor.Get(schema(source)).AssertOK().Body, `"region"`)
	editor.Get(schema(other)).AssertOK()
	contains(t, editor.Get(schema(third)).Body, "row_scope_connection_review")

	// Another address of the database is another decision.
	owner.PatchJSON("/api/v1/datasources/"+other.ULID, map[string]any{"database": shop(t)}).AssertOK()
	contains(t, editor.Get(schema(other)).Body, "row_scope_connection_review")

	// It does not go off by itself with the last rule, nor while one has rules.
	contains(t, owner.Delete(off).AssertStatus(http.StatusConflict).Body, "row_policy_connections_with_rules")
	owner.PutJSON(rules.url+"/protection", map[string]any{"mode": "open", "baseline": rules.baseline()}).AssertOK()
	editor.Get(schema(source)).AssertOK()
	contains(t, editor.Get(schema(third)).Body, "row_scope_connection_review")
	owner.Delete(off).AssertNoContent()
	editor.Get(schema(third)).AssertOK()
}

// A group that hides a column cannot go: its people would see it from then on.
func TestAGroupThatHidesAColumnStays(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	source := connect(t, client, ana, nil)
	groups := map[string]string{}
	for _, name := range []string{"hides", "shows"} {
		groups[name] = ulidOf(t, owner.PostJSON("/api/v1/organizations/current/groups", map[string]any{"name": name, "description": "", "userIds": []string{}}).
			AssertStatus(http.StatusCreated).Body)
	}
	rules := policy{t, owner, "/api/v1/datasources/" + source.ULID + "/row-policy"}
	hidden := func(entries ...map[string]any) []map[string]any {
		return []map[string]any{{"name": "orders", "mode": "all", "hidden": entries}}
	}
	rules.save(hidden(
		map[string]any{"column": "total", "everyone": false, "groups": []string{groups["hides"]}},
		map[string]any{"column": "region", "everyone": true, "groups": []string{groups["shows"]}},
	))
	contains(t, owner.Delete("/api/v1/organizations/current/groups/"+groups["hides"]).AssertStatus(http.StatusConflict).Body, "group_hides_columns")
	owner.Delete("/api/v1/organizations/current/groups/" + groups["shows"]).AssertNoContent()

	for reason, entries := range map[string][]map[string]any{
		"hidden_column_missing": {{"column": "salary", "everyone": true, "groups": []string{}}},
		"hidden_column_twice":   {{"column": "total", "everyone": true, "groups": []string{}}, {"column": "total", "everyone": false, "groups": []string{groups["hides"]}}},
		"hidden_from_nobody":    {{"column": "total", "everyone": false, "groups": []string{}}},
	} {
		contains(t, owner.PostJSON(rules.url+"/review", map[string]any{"baseline": rules.baseline(), "rules": hidden(entries...)}).Body, reason)
	}
}
