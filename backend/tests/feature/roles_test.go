package feature_test

import (
	"net/http"
	"strings"
	"testing"

	"app/models"
	"app/tests"
)

// The database decides what each person reads, so nothing of here may answer with the rows of another.
func TestEachPersonReadsWithTheirRoleOfTheDatabase(t *testing.T) {
	l := openLedger(t, "postgres")
	word := strings.TrimPrefix(l.table, "orders_")
	reader, south, north := "r_"+word, "south_"+word, "north_"+word
	for _, statement := range []string{
		"CREATE ROLE " + south, "CREATE ROLE " + north,
		"GRANT " + south + ", " + north + " TO " + reader,
		"GRANT SELECT ON " + l.table + " TO " + south + ", " + north,
		"ALTER TABLE " + l.table + " ENABLE ROW LEVEL SECURITY",
		"CREATE POLICY s ON " + l.table + " TO " + south + " USING (region = 'south')",
		"CREATE POLICY n ON " + l.table + " TO " + north + " USING (region = 'north')",
		"CREATE POLICY a ON " + l.table + " TO " + reader + " USING (current_user = '" + reader + "')",
	} {
		l.run(statement)
	}
	// The table goes first, and the roles after it.
	t.Cleanup(func() {
		for _, statement := range []string{"DROP OWNED BY " + south + ", " + north, "DROP ROLE " + south, "DROP ROLE " + north} {
			if _, err := l.pools.Run(t.Context(), l.root, statement); err != nil && t.Context().Err() == nil {
				t.Log(err)
			}
		}
	})
	people := map[string]tests.Person{}
	for name, role := range map[string]string{"sue": south, "nora": north, "none": ""} {
		people[name] = tests.Join(t, l.client, name+"@example.com", models.Editor, &l.ana.Organization)
		if role != "" {
			l.owner.PutJSON("/api/v1/organizations/members/"+people[name].User.ULID+"/attributes", map[string]any{"attributes": []any{map[string]any{"name": "db_role", "values": []string{role}}}}).AssertOK()
		}
	}
	rules := policy{t, l.owner, "/api/v1/datasources/" + l.source.ULID + "/row-policy"}
	protect := func(more map[string]any) map[string]any {
		sent := map[string]any{"mode": "roles", "roleAttribute": "db_role", "baseline": rules.baseline(), "open": []any{}}
		for key, value := range more {
			sent[key] = value
		}

		return sent
	}
	refused(t, l.owner.PutJSON(rules.url+"/protection", protect(map[string]any{"roleAttribute": "Not a name"})), http.StatusUnprocessableEntity, "validation.failed")
	refused(t, l.client.WithToken(people["sue"].Token).PutJSON(rules.url+"/protection", protect(nil)), http.StatusForbidden, "auth.forbidden")
	contains(t, l.owner.PutJSON(rules.url+"/protection", protect(nil)).AssertOK().Body, `"roleAttribute":"db_role"`)

	question := map[string]any{"sql": "SELECT id, region FROM " + l.table + " ORDER BY id"}
	// Each one twice, the second time after the other, for what is kept from before.
	for range 2 {
		for name, want := range map[string]string{"sue": "south", "nora": "north"} {
			body := l.client.WithToken(people[name].Token).PostJSON("/api/v1/datasources/"+l.source.ULID+"/query", question).AssertOK().Body
			contains(t, body, want)
			lacks(t, body, map[string]string{"sue": "north", "nora": "south"}[name])
		}
	}
	all := l.owner.PostJSON("/api/v1/datasources/"+l.source.ULID+"/query", question).AssertOK().Body
	contains(t, all, "south")
	contains(t, all, "north")

	// A card that somebody made is drawn with the role of who looks at it.
	card := ulidOf(t, l.owner.PostJSON(widgets, map[string]any{"name": "Orders", "kind": "sql", "dataSourceUlid": l.source.ULID, "spec": map[string]any{
		"sql": question["sql"], "display": map[string]any{"type": "table"},
	}}).AssertStatus(http.StatusCreated).Body)
	board := arranged(t, l.client, l.ana, "Orders", card)
	l.owner.PostJSON(board+"/publish", nil).AssertOK()
	for name, other := range map[string]string{"sue": "north", "nora": "south"} {
		lacks(t, l.client.WithToken(people[name].Token).Get(rendered(card, board)).AssertOK().Body, other)
	}

	// Without a role there is nothing, and neither with one that the login is not of, nor by leaving it.
	for name, try := range map[string]map[string]any{"none": question, "sue": {"sql": "SELECT set_config('role', 'none', true), region FROM " + l.table}} {
		if answer := l.client.WithToken(people[name].Token).PostJSON("/api/v1/datasources/"+l.source.ULID+"/query", try); answer.Status < 400 || strings.Contains(answer.Body, "north") {
			t.Errorf("%s got %d %s", name, answer.Status, answer.Body)
		}
	}
	refused(t, l.client.WithToken(people["none"].Token).Get(rendered(card, board)), http.StatusForbidden, "auth.forbidden")
	l.owner.PutJSON("/api/v1/organizations/members/"+people["sue"].User.ULID+"/attributes", map[string]any{"attributes": []any{map[string]any{"name": "db_role", "values": []string{`postgres"; RESET ROLE; --`}}}}).AssertOK()
	if answer := l.client.WithToken(people["sue"].Token).PostJSON("/api/v1/datasources/"+l.source.ULID+"/query", question); answer.Status < 400 {
		t.Errorf("a role that is not there got %s", answer.Body)
	}

	// Who has no role to read with is shown nothing outside, and nobody writes past it.
	if answer := l.owner.PostJSON(board+"/embed-token", nil); answer.Status < 400 {
		t.Errorf("an embed got %d %s", answer.Status, answer.Body)
	}
	l.turnOn()
	target := l.opened(map[string]any{"userIds": []string{people["nora"].User.ULID}})
	refused(t, l.client.WithToken(people["nora"].Token).Get(writesURL+"/"+target), http.StatusForbidden, "auth.forbidden")
	l.owner.Get(writesURL + "/" + target).AssertOK()
}
