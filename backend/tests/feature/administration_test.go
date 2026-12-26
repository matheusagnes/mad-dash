package feature_test

import (
	"net/http"
	"strings"
	"testing"

	"app/models"
	"app/tests"
)

const groupsURL = "/api/v1/organizations/current/groups"

// lend puts people in a new group that does these parts of the work of an administrator.
func (w *told) lend(name string, abilities []string, people ...tests.Person) string {
	w.t.Helper()
	members := []string{}
	for _, one := range people {
		members = append(members, one.User.ULID)
	}

	return ulidOf(w.t, w.client.WithToken(w.ana.Token).PostJSON(groupsURL, map[string]any{
		"name": name, "userIds": members, "abilities": abilities,
	}).AssertStatus(http.StatusCreated).Body)
}

func TestAGroupLendsPartOfTheWorkOfAnAdministrator(t *testing.T) {
	w := tell(t, nil)
	leo := tests.Join(t, w.client, "leo@example.com", models.Viewer, &w.ana.Organization)
	bia := outsider(t, w)
	owner, editor, reader := w.client.WithToken(w.ana.Token), w.client.WithToken(w.eva.Token), w.client.WithToken(leo.Token)
	enters := map[string]func(who string) int{
		"settings": func(who string) int {
			return w.client.WithToken(who).PatchJSON("/api/v1/organizations/current", map[string]any{"name": "North"}).Status
		},
		"monitoring": func(who string) int { return w.client.WithToken(who).Get(center + "runs").Status },
		"deliveries": func(who string) int {
			return w.client.WithToken(who).PostJSON(channels+"/"+w.channel+"/test", nil).Status
		},
		"data": func(who string) int {
			return w.client.WithToken(who).Get("/api/v1/metadata/datasources/" + w.source.ULID + "/tables").Status
		},
		"transforms": func(who string) int { return w.client.WithToken(who).Get("/api/v1/transforms").Status },
	}
	for ability, enter := range enters {
		if got := enter(w.eva.Token); got != http.StatusForbidden {
			t.Errorf("%s: an editor of no group got %d", ability, got)
		}
		group := w.lend(ability, []string{ability}, w.eva, leo)
		if got := enter(w.eva.Token); got >= 300 {
			t.Errorf("%s: the group gives nothing, got %d", ability, got)
		}
		if got := enter(leo.Token); got != http.StatusForbidden {
			t.Errorf("%s: somebody who only reads got %d", ability, got)
		}
		for other, enter := range enters {
			if other != ability && enter(w.eva.Token) != http.StatusForbidden {
				t.Errorf("%s gives %s too", ability, other)
			}
		}
		contains(t, editor.Get("/api/v1/auth/me").AssertOK().Body, `"abilities":["`+ability+`"]`)
		owner.Delete(groupsURL + "/" + group).AssertNoContent()
		if got := enter(w.eva.Token); got != http.StatusForbidden {
			t.Errorf("%s: without the group an editor got %d", ability, got)
		}
	}
	contains(t, reader.Get("/api/v1/auth/me").AssertOK().Body, `"abilities":[]`)

	// None of them gives what decides who may do what.
	w.lend("Everything", []string{"settings", "monitoring", "deliveries", "data", "transforms"}, w.eva)
	for name, response := range map[string]int{
		"group":    editor.PostJSON(groupsURL, map[string]any{"name": "Mine", "userIds": []string{}, "abilities": []string{"data"}}).Status,
		"role":     editor.PatchJSON("/api/v1/organizations/members/"+w.eva.User.ULID, map[string]any{"role": "admin"}).Status,
		"key":      editor.PostJSON("/api/v1/organizations/current/api-keys", map[string]any{"name": "k", "role": "admin"}).Status,
		"security": editor.Get(center + "security").Status,
		"rules":    editor.PutJSON("/api/v1/organizations/current/sign-in-rules", map[string]any{}).Status,
	} {
		if response != http.StatusForbidden {
			t.Errorf("%s: got %d", name, response)
		}
	}
	owner.PostJSON(groupsURL, map[string]any{"name": "Wrong", "userIds": []string{}, "abilities": []string{"owner"}}).AssertStatus(http.StatusUnprocessableEntity)
	if body := w.client.WithToken(bia.Token).Get(groupsURL).AssertOK().Body; !strings.Contains(body, `"data":[]`) {
		t.Errorf("another organization sees %s", body)
	}
}

func TestWhoTakesCareOfAGroup(t *testing.T) {
	w := tell(t, nil)
	leo := tests.Join(t, w.client, "leo@example.com", models.Viewer, &w.ana.Organization)
	rui := tests.Join(t, w.client, "rui@example.com", models.Editor, &w.ana.Organization)
	bia := outsider(t, w)
	owner, eva := w.client.WithToken(w.ana.Token), w.client.WithToken(w.eva.Token)
	other := w.lend("Other", nil, w.eva)
	sales := w.lend("Sales", nil, w.eva, rui)
	people := func(body string) map[string]any { return map[string]any{"userIds": strings.Fields(body)} }
	members := groupsURL + "/" + sales + "/members"
	eva.PutJSON(members, people(w.eva.User.ULID)).AssertStatus(http.StatusNotFound)

	put := func(managers ...string) map[string]any {
		return map[string]any{"name": "Sales", "userIds": []string{w.eva.User.ULID, rui.User.ULID, leo.User.ULID}, "managerIds": managers}
	}
	reason := func(url string, body map[string]any, want string) {
		t.Helper()
		contains(t, owner.PutJSON(url, body).AssertStatus(http.StatusUnprocessableEntity).Body, want)
	}
	reason(groupsURL+"/"+sales, put(leo.User.ULID), "group_manager_only_reads")
	reason(groupsURL+"/"+sales, put(w.ana.User.ULID), "group_manager_not_member")
	owner.PutJSON(groupsURL+"/"+sales, put(w.eva.User.ULID, rui.User.ULID)).AssertOK()

	if body := eva.Get(groupsURL).AssertOK().Body; !strings.Contains(body, sales) || strings.Contains(body, other) {
		t.Errorf("Eva takes care of %s", body)
	}
	eva.PutJSON(members, people(w.eva.User.ULID+" "+rui.User.ULID)).AssertOK()
	eva.PutJSON(members, people(w.eva.User.ULID+" "+rui.User.ULID+" "+leo.User.ULID)).AssertOK()
	contains(t, eva.PutJSON(members, people(w.eva.User.ULID+" "+leo.User.ULID)).AssertStatus(http.StatusUnprocessableEntity).Body, "group_managers_stay")
	contains(t, eva.PutJSON(members, people(rui.User.ULID)).AssertStatus(http.StatusUnprocessableEntity).Body, "group_managers_stay")
	eva.PutJSON(members, people(w.eva.User.ULID+" "+rui.User.ULID+" "+bia.User.ULID)).AssertStatus(http.StatusUnprocessableEntity)
	refused(t, eva.PutJSON(groupsURL+"/"+sales, put()), http.StatusForbidden, "auth.forbidden")
	refused(t, eva.Delete(groupsURL+"/"+sales), http.StatusForbidden, "auth.forbidden")
	eva.PutJSON(groupsURL+"/"+other+"/members", people(w.eva.User.ULID)).AssertStatus(http.StatusNotFound)
	refused(t, w.client.WithToken(leo.Token).PutJSON(members, people("")), http.StatusForbidden, "auth.forbidden")
	w.client.WithToken(bia.Token).PutJSON(members, people("")).AssertStatus(http.StatusNotFound)

	// Changing its people keeps who takes care of it.
	owner.PutJSON(members, people(w.eva.User.ULID+" "+rui.User.ULID+" "+leo.User.ULID)).AssertOK()
	eva.Get(groupsURL).AssertOK()
	contains(t, eva.Get(groupsURL).AssertOK().Body, sales)

	// Out of a group with one of these a person would have more than inside.
	without := people(w.eva.User.ULID + " " + rui.User.ULID)
	for field, limit := range map[string]any{"downloads": false, "assistantMonthly": 5, "agentTools": []string{"list_dashboards"}} {
		limited := put(w.eva.User.ULID, rui.User.ULID)
		limited["downloads"], limited["assistantMonthly"], limited["agentTools"] = true, nil, nil
		limited[field] = limit
		owner.PutJSON(groupsURL+"/"+sales, limited).AssertOK()
		if body := eva.PutJSON(members, without).AssertStatus(http.StatusUnprocessableEntity).Body; !strings.Contains(body, "group_restricts") {
			t.Errorf("%s: %s", field, body)
		}
	}
	owner.PutJSON(groupsURL+"/"+sales, put(w.eva.User.ULID, rui.User.ULID)).AssertOK()
	policy{t, owner, "/api/v1/datasources/" + w.source.ULID + "/row-policy"}.save([]map[string]any{{"name": "orders", "mode": "all", "hidden": []map[string]any{
		{"column": "region", "everyone": false, "groups": []string{sales}},
	}}})
	contains(t, eva.PutJSON(members, without).AssertStatus(http.StatusUnprocessableEntity).Body, "group_restricts")
	owner.PutJSON(members, without).AssertOK()

	contains(t, owner.Get(trail+"?action=group_changed").AssertOK().Body, `"managers":2`)
}

func TestWhoDescribesTheTablesOfOneConnection(t *testing.T) {
	w := tell(t, nil)
	owner, eva := w.client.WithToken(w.ana.Token), w.client.WithToken(w.eva.Token)
	url := "/api/v1/metadata/datasources/" + w.source.ULID
	named := map[string]any{"table": "orders", "attributes": map[string]any{"description": "What was sold"}}
	owner.Post("/api/v1/browse/datasources/"+w.source.ULID+"/sync", nil).AssertOK()
	refused(t, eva.PutJSON(url, named), http.StatusForbidden, "auth.forbidden")
	owner.PutJSON("/api/v1/datasources/"+w.source.ULID+"/access", map[string]any{
		"restricted": false, "userIds": []string{w.eva.User.ULID}, "userPermissions": map[string]string{w.eva.User.ULID: "manage"},
	}).AssertOK()
	eva.PutJSON(url, named).AssertOK()
	eva.Get(url + "/tables").AssertOK()
	second := connect(t, w.client, w.ana, nil)
	refused(t, eva.PutJSON("/api/v1/metadata/datasources/"+second.ULID, named), http.StatusForbidden, "auth.forbidden")
	w.client.WithToken(outsider(t, w).Token).PutJSON(url, named).AssertStatus(http.StatusNotFound)
}

func TestSnippetsAreSeenByWhoSeesTheirFolder(t *testing.T) {
	w := tell(t, nil)
	owner, eva := w.client.WithToken(w.ana.Token), w.client.WithToken(w.eva.Token)
	folder := ulidOf(t, owner.PostJSON("/api/v1/collections", map[string]any{"name": "Finance"}).AssertStatus(http.StatusCreated).Body)
	const snippets = "/api/v1/snippets"
	made := ulidOf(t, owner.PostJSON(snippets, map[string]any{"name": "Margin", "sql": "revenue - cost", "collectionUlid": folder}).AssertStatus(http.StatusCreated).Body)
	contains(t, eva.Get(snippets).AssertOK().Body, `"Margin"`)
	contains(t, eva.Get(snippets+"/"+made).AssertOK().Body, `"name":"Finance"`)

	access := func(ability string) {
		t.Helper()
		grants := map[string]any{"restricted": true, "userIds": []string{}}
		if ability != "" {
			grants["userIds"], grants["userPermissions"] = []string{w.eva.User.ULID}, map[string]string{w.eva.User.ULID: ability}
		}
		owner.PutJSON("/api/v1/collections/"+folder+"/access", grants).AssertOK()
	}
	access("")
	if body := eva.Get(snippets + "?search=mar").AssertOK().Body; strings.Contains(body, "Margin") {
		t.Errorf("Eva finds %s", body)
	}
	eva.Get(snippets + "/" + made).AssertStatus(http.StatusNotFound)
	eva.PatchJSON(snippets+"/"+made, map[string]any{"sql": "1"}).AssertStatus(http.StatusNotFound)
	eva.Delete(snippets + "/" + made).AssertStatus(http.StatusNotFound)
	if status := eva.PostJSON(snippets, map[string]any{"name": "Mine", "sql": "1", "collectionUlid": folder}).Status; status < 400 {
		t.Errorf("Eva writes in a folder that she does not see: %d", status)
	}
	access("view")
	contains(t, eva.Get(snippets).AssertOK().Body, `"canEdit":false`)
	eva.PatchJSON(snippets+"/"+made, map[string]any{"sql": "1"}).AssertStatus(http.StatusForbidden)
	eva.Delete(snippets + "/" + made).AssertStatus(http.StatusForbidden)
	access("edit")
	eva.PatchJSON(snippets+"/"+made, map[string]any{"sql": "revenue"}).AssertOK()
	// Out of the folder everybody would read it, so somebody has to know that.
	refused(t, owner.PatchJSON(snippets+"/"+made, map[string]any{"collectionUlid": nil}), http.StatusConflict, "access.opens")
	owner.PatchJSON(snippets+"/"+made, map[string]any{"collectionUlid": nil, "confirmAccess": true}).AssertOK()
	owner.PatchJSON(snippets+"/"+made, map[string]any{"collectionUlid": folder}).AssertOK()

	access("")
	owner.Delete(snippets + "/" + made).AssertNoContent()
	if body := eva.Get("/api/v1/trash").AssertOK().Body; strings.Contains(body, "Margin") {
		t.Errorf("the trash shows Eva %s", body)
	}
}

func TestWhoMonitorsSeesNoNameOfWhatIsHiddenFromThem(t *testing.T) {
	w := tell(t, nil)
	w.lend("Watch", []string{"monitoring"}, w.eva)
	owner, eva := w.client.WithToken(w.ana.Token), w.client.WithToken(w.eva.Token)
	w.alert(nil)
	w.subscription(nil)
	owner.Get(w.board).AssertOK()
	folder := ulidOf(t, owner.PostJSON("/api/v1/collections", map[string]any{"name": "Board of directors"}).AssertStatus(http.StatusCreated).Body)
	board := strings.TrimPrefix(w.board, dashboards+"/")
	addresses := []string{center + "runs", center + "scheduled", center + "deliveries", center + "content?problem=broken", "/api/v1/collections/unused", "/api/v1/usage/summary", "/api/v1/query-runs/stats"}
	w.run()
	seen := false
	for _, address := range addresses {
		seen = seen || strings.Contains(eva.Get(address).AssertOK().Body, board)
	}
	if !seen {
		t.Fatal("nothing of this names the dashboard, so it proves nothing")
	}
	for _, url := range []string{w.board, widgets + "/" + w.widget} {
		owner.PatchJSON(url, map[string]any{"collectionUlid": folder}).AssertOK()
	}
	owner.PutJSON("/api/v1/collections/"+folder+"/access", map[string]any{"restricted": true, "userIds": []string{}}).AssertOK()
	for _, address := range addresses {
		if body := eva.Get(address).AssertOK().Body; strings.Contains(body, board) || strings.Contains(body, w.widget) {
			t.Errorf("%s names what is hidden: %s", address, body)
		}
	}
	eva.Get("/api/v1/usage/summary?dashboard=" + board).AssertStatus(http.StatusNotFound)
}
