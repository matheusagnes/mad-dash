package feature_test

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/models"
	"app/tests"
)

const maps = "/api/v1/lineage/"

// silent fails when an answer names something, by its ULID or by its name.
func silent(t *testing.T, client *laraveltest.Client, as tests.Person, url string, secrets ...string) string {
	t.Helper()
	body := client.WithToken(as.Token).Get(url).AssertOK().Body
	for _, secret := range secrets {
		if strings.Contains(body, secret) {
			t.Errorf("%s tells of %q: %s", url, secret, body)
		}
	}

	return body
}

func change(t *testing.T, client *laraveltest.Client, table, ulid string, values db.Values) {
	t.Helper()
	if _, err := db.Table(table).WhereEq("ulid", ulid).Update(client.Context(), values); err != nil {
		t.Fatal(err)
	}
}

func insert(t *testing.T, client *laraveltest.Client, table string, values db.Values) {
	t.Helper()
	if err := db.Table(table).Insert(client.Context(), values); err != nil {
		t.Fatal(err)
	}
}

func boardOf(t *testing.T, client *laraveltest.Client, one made) models.Dashboard {
	t.Helper()
	board, err := model.Query[models.Dashboard]().WhereEq("ulid", one.Data.ULID).First(client.Context())
	if err != nil {
		t.Fatal(err)
	}

	return board
}

func TestLineageAndSearchDoNotTellOfWhatIsHidden(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	source := explored(t, client, ana)
	table := map[string]any{"datasource": source.ULID, "table": "orders"}

	// One X-ray that everybody sees, over a model that will be in a restricted collection,
	// and another one that goes there whole.
	open := makes(t, client, ana, xrays, map[string]any{"datasource": source.ULID, "table": "orders", "name": "Numbers"})
	closed := makes(t, client, ana, xrays, table)
	folder := makes(t, client, ana, "/api/v1/collections", map[string]any{"name": "Quiet folder"}).Data.ULID
	hidden := []string{folder, "Quiet", open.Meta.Xray.Dataset, closed.Meta.Xray.Dataset, closed.Data.ULID}
	owner.PatchJSON("/api/v1/datasets/"+open.Meta.Xray.Dataset, map[string]any{"name": "Quiet model", "collectionUlid": folder}).AssertOK()
	owner.PatchJSON("/api/v1/datasets/"+closed.Meta.Xray.Dataset, map[string]any{"name": "Quiet other", "collectionUlid": folder}).AssertOK()
	owner.PatchJSON("/api/v1/dashboards/"+closed.Data.ULID, map[string]any{"name": "Quiet board", "collectionUlid": folder}).AssertOK()
	for i, item := range closed.Data.Layout.Items {
		owner.PatchJSON("/api/v1/widgets/"+item.Widget, map[string]any{"name": fmt.Sprint("Quiet chart ", i), "collectionUlid": folder}).AssertOK()
		hidden = append(hidden, item.Widget)
	}
	shown := open.Data.Layout.Items[0].Widget
	owner.PatchJSON("/api/v1/widgets/"+shown, map[string]any{"name": "Loud chart", "description": "quiet"}).AssertOK()
	owner.PatchJSON("/api/v1/dashboards/"+open.Data.ULID, map[string]any{"layout": map[string]any{"tabs": []any{}, "items": []any{
		map[string]any{"widget": shown, "x": 0, "y": 0, "w": 4, "h": 4},
		map[string]any{"widget": closed.Data.Layout.Items[0].Widget, "x": 4, "y": 0, "w": 4, "h": 4},
	}}}).AssertOK()
	owner.PutJSON("/api/v1/collections/"+folder+"/access", map[string]any{"restricted": true}).AssertOK()

	contains(t, owner.Get(maps+"overview").AssertOK().Body, "Quiet model")
	contains(t, owner.Get("/api/v1/search?q=quiet").AssertOK().Body, `"dataset":"Quiet model"`)

	node := func(kind, ulid string) string { return "?node=" + kind + ":" + ulid }
	overview := silent(t, client, eva, maps+"overview", hidden...)
	contains(t, overview, `"from":"datasource:`+source.ULID+`","to":"widget:`+shown+`"`)
	contains(t, silent(t, client, eva, maps+"graph"+node("datasource", source.ULID), hidden...), "Loud chart")
	contains(t, silent(t, client, eva, maps+"impact"+node("datasource", source.ULID), hidden...), "Loud chart")
	contains(t, silent(t, client, eva, maps+"graph"+node("dashboard", open.Data.ULID), hidden...), "Loud chart")
	contains(t, silent(t, client, eva, maps+"counts?type=widget", hidden...), shown)
	silent(t, client, eva, maps+"counts?type=dashboard", hidden...)
	contains(t, silent(t, client, eva, maps+"counts?type=dataset", hidden...), `"data":{}`)
	contains(t, silent(t, client, eva, "/api/v1/search?q=quiet", append(hidden, "Quiet")...), `"dataset":null`)
	for _, url := range []string{
		"graph" + node("dataset", open.Meta.Xray.Dataset), "impact" + node("dataset", open.Meta.Xray.Dataset),
		"graph" + node("dashboard", closed.Data.ULID), "graph" + node("field", open.Meta.Xray.Dataset+":total"),
		"graph" + node("widget", closed.Data.Layout.Items[0].Widget), "datasets/" + open.Meta.Xray.Dataset + "/usage",
	} {
		refused(t, client.WithToken(eva.Token).Get(maps+url), http.StatusNotFound, "resource.not_found")
	}

	// Nothing of a restricted connection, and nothing of another organization.
	owner.PutJSON("/api/v1/datasources/"+source.ULID+"/access", map[string]any{"restricted": true}).AssertOK()
	hidden = append(hidden, source.ULID, "Shop", "orders\"", shown, "Loud")
	silent(t, client, eva, maps+"overview", hidden...)
	contains(t, silent(t, client, eva, "/api/v1/search?q=shop", hidden...), `"datasources":[]`)
	contains(t, silent(t, client, eva, "/api/v1/search?q=loud", hidden...), `"widgets":[]`)
	refused(t, client.WithToken(eva.Token).Get(maps+"graph"+node("table", source.ULID+":orders")), http.StatusNotFound, "resource.not_found")
	contains(t, silent(t, client, bia, maps+"overview", hidden...), `"nodes":[]`)
	for _, q := range []string{"quiet", "loud", "shop", "orders"} {
		contains(t, silent(t, client, bia, "/api/v1/search?q="+q, hidden...), `"dashboards":[],"widgets":[]`)
	}
}

func TestADraftAndTheTokensAreOnlyForEditors(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	owner := client.WithToken(ana.Token)
	source := explored(t, client, ana)
	one := makes(t, client, ana, xrays, map[string]any{"datasource": source.ULID, "table": "orders"})
	board := boardOf(t, client, one)
	now := date.Now(client.Context())
	for jti, values := range map[string]db.Values{
		"alive":   {"subject": "customer-7", "expires_at": now.Add(time.Hour)},
		"expired": {"subject": "customer-8", "expires_at": now.Add(-time.Hour)},
		"revoked": {"subject": "customer-9", "expires_at": now.Add(time.Hour), "revoked_at": now},
	} {
		values["jti"], values["organization_id"], values["dashboard_id"], values["created_at"] = jti, ana.Organization.ID, board.ID, now
		insert(t, client, "embed_tokens", values)
	}
	for token, values := range map[string]db.Values{
		"open-secret": {"enabled": true}, "off-secret": {"enabled": false}, "gone-secret": {"enabled": true, "revoked_at": now},
	} {
		values["token"], values["organization_id"], values["dashboard_id"] = token, ana.Organization.ID, board.ID
		insert(t, client, "public_links", values)
	}

	impact := maps + "impact?node=dashboard:" + board.ULID
	editor := silent(t, client, ana, impact, "customer-8", "customer-9", "secret")
	contains(t, editor, `"total":2`)
	contains(t, editor, `"subject":"customer-7"`)
	viewer := silent(t, client, leo, impact, "customer", "embedToken", "secret")
	contains(t, viewer, `"type":"publicLink","count":1`)

	// The draft has the widgets, and nobody published them.
	widget := one.Data.Layout.Items[0].Widget
	around := maps + "graph?direction=upstream&node=dashboard:" + board.ULID
	contains(t, owner.Get(around).AssertOK().Body, `"origin":"draft"`)
	silent(t, client, leo, around, widget, "draft")
	silent(t, client, leo, maps+"overview", `"places"`)
	owner.PostJSON("/api/v1/dashboards/"+board.ULID+"/publish", nil).AssertOK()
	contains(t, silent(t, client, leo, around, "draft"), widget)

	// Published, a widget that left the draft is still seen.
	owner.PatchJSON("/api/v1/dashboards/"+board.ULID, map[string]any{"layout": map[string]any{"tabs": []any{}, "items": []any{}}}).AssertOK()
	contains(t, owner.Get(maps+"impact?node=widget:"+widget).AssertOK().Body, board.ULID)
}

func TestLineageSaysWhenItCouldNotReadSomething(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	one := makes(t, client, ana, xrays, map[string]any{"datasource": explored(t, client, ana).ULID, "table": "orders"})
	impact := maps + "impact?node=dataset:" + one.Meta.Xray.Dataset
	contains(t, client.WithToken(ana.Token).Get(impact).AssertOK().Body, `"truncated":false}}`)
	for _, broken := range []struct{ table, column, ulid string }{
		{"widgets", "spec", one.Data.Layout.Items[0].Widget}, {"datasets", "definition", one.Meta.Xray.Dataset}, {"dashboards", "layout_json", one.Data.ULID},
	} {
		before, err := db.Table(broken.table).WhereEq("ulid", broken.ulid).Pluck[string](client.Context(), broken.column)
		if err != nil || len(before) != 1 {
			t.Fatal(err, before)
		}
		change(t, client, broken.table, broken.ulid, db.Values{broken.column: "7"})
		contains(t, client.WithToken(ana.Token).Get(impact).AssertOK().Body, `"truncated":true}}`)
		change(t, client, broken.table, broken.ulid, db.Values{broken.column: before[0]})
	}
}

func TestSearchPutsTheVerifiedFirst(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	ulids := map[string]string{}
	for _, name := range []string{"Sales a", "Sales b", "Sales c", "100% of it"} {
		ulids[name] = makes(t, client, ana, "/api/v1/dashboards", map[string]any{"name": name}).Data.ULID
	}
	now := date.Now(client.Context())
	change(t, client, "dashboards", ulids["Sales c"], db.Values{"verified_at": now})
	change(t, client, "dashboards", ulids["Sales b"], db.Values{"verified_at": now, "verification_revoked_at": now})
	names := func(term string) string {
		t.Helper()
		var found struct {
			Data struct {
				Dashboards []struct {
					Name string `json:"name"`
				} `json:"dashboards"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(owner.Get("/api/v1/search?q="+url.QueryEscape(term)).AssertOK().Body), &found); err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, one := range found.Data.Dashboards {
			names = append(names, one.Name)
		}

		return strings.Join(names, ", ")
	}
	// The signs of LIKE are text like any other.
	for term, want := range map[string]string{"SALES": "Sales c, Sales a, Sales b", "0%": "100% of it", "%%": "", "__": ""} {
		if got := names(term); got != want {
			t.Errorf("%q found %q, want %q", term, got, want)
		}
	}
	owner.Delete("/api/v1/dashboards/" + ulids["Sales c"]).AssertNoContent()
	if got := names("sales"); got != "Sales a, Sales b" {
		t.Errorf("with one in the trash: %q", got)
	}
}
