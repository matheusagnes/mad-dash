package feature_test

import (
	"encoding/json/v2"
	stdmaps "maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/models"
	"app/tests"
)

const (
	regions = "/api/v1/regions"
	areas   = `{"type":"FeatureCollection","features":[
		{"type":"Feature","properties":{"area":"North","owner":"someone"},"geometry":{"type":"Polygon","coordinates":[[[-47,-23],[-46,-23],[-46,-22],[-47,-23]]]}},
		{"type":"Feature","properties":{"area":"<img src=x onerror=alert(1)>"},"geometry":{"type":"Polygon","coordinates":[[[-46,-23],[-45,-23],[-45,-22],[-46,-23]]]}}]}`
)

func TestAnOrganizationHasItsOwnMaps(t *testing.T) {
	s := keep(t, nil)
	run(t, *s.source.Database, `DELETE FROM orders; INSERT INTO orders (region, total, day) VALUES
		('north', 10, '2026-01-05'), ('<img src=x onerror=alert(1)>', 40, '2026-02-10'), ('Nowhere', 7, '2026-02-10')`)
	leo := tests.Join(t, s.client, "leo@example.com", models.Viewer, &s.ana.Organization)
	bia := tests.Join(t, s.client, "bia@example.com", models.Owner, nil)
	viewer, other := s.client.WithToken(leo.Token), s.client.WithToken(bia.Token)
	sent := map[string]any{"name": "Sales areas", "property": "area", "file": areas}

	created := s.owner.PostJSON(regions, sent).AssertStatus(http.StatusCreated).Body
	contains(t, created, `"places":2`)
	ulid := ulidOf(t, created)
	address := regions + "/" + ulid
	contains(t, s.owner.Get(regions).AssertOK().Body, `"name":"Sales areas"`)
	refused(t, s.owner.PostJSON(regions, sent), http.StatusUnprocessableEntity, "validation.failed")
	refused(t, s.owner.PostJSON(regions, map[string]any{"name": "Other", "property": "owner", "file": areas}), http.StatusUnprocessableEntity, "validation.failed")
	refused(t, s.owner.PostJSON(regions, map[string]any{"name": "Other", "property": "area", "file": "<svg/>"}), http.StatusUnprocessableEntity, "validation.failed")

	refused(t, viewer.Get(regions), http.StatusForbidden, "auth.forbidden")
	refused(t, viewer.PostJSON(regions, sent), http.StatusForbidden, "auth.forbidden")
	refused(t, viewer.PatchJSON(address, map[string]any{"name": "x"}), http.StatusForbidden, "auth.forbidden")
	refused(t, viewer.Delete(address), http.StatusForbidden, "auth.forbidden")
	contains(t, other.Get(regions).AssertOK().Body, `"data":[]`)
	refused(t, other.PatchJSON(address, map[string]any{"name": "x"}), http.StatusNotFound, "resource.not_found")
	refused(t, other.Delete(address), http.StatusNotFound, "resource.not_found")

	card := map[string]any{"kind": "model", "datasetUlid": s.dataset.ULID, "spec": map[string]any{
		"query":   map[string]any{"dimensions": []any{map[string]any{"field": "region"}}, "metrics": []string{"revenue"}},
		"display": map[string]any{"type": "map_br", "style": map[string]any{"region": ulid}},
	}}
	drawn := s.owner.PostJSON(widgets+"/preview", card).AssertOK().Body
	contains(t, drawn, `"drawing":{`)
	contains(t, drawn, `"code":"s1","name":"North","value":10`)
	contains(t, drawn, `"notices":[{"reason":"unknown_place","count":1,"examples":["Nowhere"]}]`)
	if strings.Contains(drawn, "someone") {
		t.Error("something of the file besides the outlines and the names is in the answer")
	}

	s.owner.PatchJSON(address, map[string]any{"name": "Areas"}).AssertOK()
	s.owner.Delete(address).AssertNoContent()
	contains(t, s.owner.PostJSON(widgets+"/preview", card).AssertStatus(http.StatusUnprocessableEntity).Body, "region_gone")
	contains(t, s.owner.Get("/api/v1/trash?type=region").AssertOK().Body, `"key":"region.cards"`)
	s.owner.PostJSON("/api/v1/trash/region/"+ulid+"/restore", nil).AssertOK()
	s.owner.PostJSON(widgets+"/preview", card).AssertOK()
}

func TestAMapOfAnotherOrganizationIsNotDrawn(t *testing.T) {
	s := keep(t, nil)
	bia := tests.Join(t, s.client, "bia@example.com", models.Owner, nil)
	theirs := ulidOf(t, s.client.WithToken(bia.Token).PostJSON(regions, map[string]any{"name": "Theirs", "property": "area", "file": strings.ReplaceAll(areas, ",\"owner\":\"someone\"", "")}).
		AssertStatus(http.StatusCreated).Body)
	answer := s.owner.PostJSON(widgets+"/preview", map[string]any{"kind": "model", "datasetUlid": s.dataset.ULID, "spec": map[string]any{
		"query":   map[string]any{"dimensions": []any{map[string]any{"field": "region"}}, "metrics": []string{"revenue"}},
		"display": map[string]any{"type": "map_br", "style": map[string]any{"region": theirs}},
	}}).AssertStatus(http.StatusUnprocessableEntity).Body
	contains(t, answer, "region_gone")
	if strings.Contains(answer, "North") {
		t.Error("the map of another organization is in the answer")
	}
}

func TestPointsByPostalCode(t *testing.T) {
	table := filepath.Join(t.TempDir(), "codes.csv")
	if err := os.WriteFile(table, []byte("cep,lat,lng\n01001000,-23.55,-46.63\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		settings map[string]string
		want     string
	}{
		"with a table":    {map[string]string{"MD_POSTAL_CODES": table}, `"label":"01001-000","value":1`},
		"without a table": {nil, `"reason":"no_postal_codes"`},
	} {
		t.Run(name, func(t *testing.T) {
			s := keep(t, c.settings)
			answer := s.owner.PostJSON(widgets+"/preview", map[string]any{"kind": "sql", "dataSourceUlid": s.source.ULID, "spec": map[string]any{
				"sql": "select '01001-000' as cep, 1 as n", "display": map[string]any{"type": "map_points"},
			}}).AssertOK().Body
			contains(t, answer, c.want)
		})
	}
}

func TestAMapGoesToTheMapInsideOfAPlace(t *testing.T) {
	c := clicking(t)
	c.exec(`UPDATE notes SET secret = CASE id WHEN 1 THEN 'Campinas' WHEN 2 THEN 'Santos' ELSE secret END`)
	owner := c.client.WithToken(c.ana.Token)
	card := widgets + "/" + c.card(by("state", "revenue"), map[string]any{"type": "map_br"})
	step := func(state, field string) string {
		return going(map[string]any{"at": map[string]any{"@0": state}, "by": map[string]any{"field": field}})
	}
	cities := into(owner, card, step("SP", "secret")).AssertOK().Body
	contains(t, cities, `"type":"map_br"`)
	contains(t, cities, `"region":"SP"`)
	contains(t, cities, `"name":"Campinas","value":100`)
	// What is not a place is not on a map.
	contains(t, into(owner, card, step("SP", "product")).AssertOK().Body, `"type":"bar"`)
	contains(t, into(owner, card, step("RJ", "secret")).AssertOK().Body, `"type":"bar"`)
}

// onMap makes a card draw a map of the organization, which nothing but its ULID names.
func onMap(t *testing.T, client *laraveltest.Client, as tests.Person, card string) (ulid string) {
	t.Helper()
	owner := client.WithToken(as.Token)
	ulid = ulidOf(t, owner.PostJSON(regions, map[string]any{"name": "Sales areas", "property": "area", "file": areas}).AssertStatus(http.StatusCreated).Body)
	owner.PatchJSON(widgets+"/"+card, map[string]any{"spec": map[string]any{
		"query":   map[string]any{"dimensions": []any{map[string]any{"field": "region"}}, "metrics": []string{"revenue"}},
		"display": map[string]any{"type": "map_br", "style": map[string]any{"region": ulid}},
	}}).AssertOK()

	return ulid
}

func TestAMapGoesInAPackage(t *testing.T) {
	s := agency(t)
	ulid := onMap(t, s.client, s.agency, s.chart)
	document := s.export()
	written, _ := json.Marshal(document)
	lacks(t, string(written), ulid)
	lacks(t, string(written), "someone")
	if drawn := parts(document, "maps"); len(drawn) != 1 || drawn[0].(map[string]any)["name"] != "Sales areas" {
		t.Fatalf("got %v", drawn)
	}

	made := s.install(document)
	owner := s.client.WithToken(s.customer.Token)
	theirs := owner.Get(regions).AssertOK().Body
	contains(t, theirs, `"name":"Sales areas","places":2`)
	lacks(t, theirs, ulid)
	cards, err := db.Table("widgets").WhereEq("organization_id", s.customer.Organization.ID).OrderBy("id").Pluck[string](s.client.Context(), "ulid")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, owner.Get(rendered(cards[0], dashboards+"/"+made.Data.Dashboards[0].ULID)).AssertOK().Body, `"code":"s1","name":"North"`)

	// It is the same one the next time, whatever it is called now.
	list := data[[]struct{ ULID string }](t, owner.Get(regions))
	owner.PatchJSON(regions+"/"+list[0].ULID, map[string]any{"name": "Our areas"}).AssertOK()
	if plan := s.plan(document); plan.told() != "" || !plan.Data.CanApply {
		t.Error(plan.told())
	}
	// Another installation finds it by the name.
	owner.PatchJSON(regions+"/"+list[0].ULID, map[string]any{"name": "Sales areas"}).AssertOK()
	again := map[string]string{"installationKey": "again"}
	if plan := s.read(s.asks(s.customer, "plan", document, again)); strings.Contains(plan.told(), "Sales areas") || !plan.Data.CanApply {
		t.Error(plan.told())
	}
	owner.Delete(regions + "/" + list[0].ULID).AssertNoContent()
	if plan := s.read(s.asks(s.customer, "plan", document, again)); !strings.Contains(plan.told(), "conflict Sales areas map_in_trash") || plan.Data.CanApply {
		t.Error(plan.told())
	}

	// The file may have been changed on the way.
	broken := string(written)
	for what, change := range map[string][2]string{
		"a script":  {`"view":"0 0 `, `"view":"<script>0 0 `},
		"no name":   {`"North"`, `" "`},
		"a picture": {`"M`, `"<img src=x>M`},
	} {
		if !strings.Contains(broken, change[0]) {
			t.Fatalf("%s: there is no %s in %s", what, change[0], broken)
		}
		var changed map[string]any
		if err := json.Unmarshal([]byte(strings.Replace(broken, change[0], change[1], 1)), &changed); err != nil {
			t.Fatal(err)
		}
		parts(changed, "maps")[0].(map[string]any)["name"] = "Changed"
		if plan := s.read(s.asks(s.customer, "plan", changed, again)); !strings.Contains(plan.told(), "conflict Changed invalid_map") || plan.Data.CanApply {
			t.Errorf("%s: %s", what, plan.told())
		}
	}
	delete(document, "maps")
	s.refused("a card without its map", func() *webtest.Response { return s.asks(s.customer, "plan", document, nil) }, http.StatusUnprocessableEntity, "unknown_reference")

	s.client.WithToken(s.agency.Token).Delete(regions + "/" + ulid).AssertNoContent()
	refusal := s.client.WithToken(s.agency.Token).Get(packages + "export?dashboard=" + strings.TrimPrefix(s.main, dashboards+"/")).AssertStatus(http.StatusUnprocessableEntity)
	contains(t, refusal.Body, "map_gone")
}

func TestAMapIsAFileOfTheContent(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	_, dataset := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	connect(t, client, bia, nil)
	onMap(t, client, ana, drawn(t, client, ana, dataset))
	files := asFiles(t, client, ana)
	contains(t, files["maps/sales-areas.yaml"], "name: Sales areas")
	contains(t, files["cards/revenue.yaml"], "region: maps/Sales areas")

	if plan := planFiles(t, client, bia, map[string]any{"files": files}); !plan.CanApply || plan.Counts["created"] != len(plan.Entries) {
		t.Fatalf("got %+v", plan)
	}
	other := client.WithToken(bia.Token)
	other.PostJSON(contentCode+"import", map[string]any{"files": files}).AssertOK()
	if copied := asFiles(t, client, bia); !stdmaps.Equal(copied, files) {
		t.Errorf("the copy is %v\nand not %v", copied, files)
	}
	contains(t, other.Get(widgets+"/"+firstULID(t, other.Get(widgets).AssertOK().Body)+"/render").AssertOK().Body, `"code":"s1","name":"North"`)

	alone := map[string]string{"cards/revenue.yaml": strings.Replace(files["cards/revenue.yaml"], "maps/Sales areas", "maps/Elsewhere", 1)}
	if plan := planFiles(t, client, bia, map[string]any{"files": alone}); plan.CanApply {
		t.Error("a card of a map that is nowhere is applied")
	}
	hostile := map[string]string{"maps/x.yaml": strings.Replace(strings.Replace(files["maps/sales-areas.yaml"], "name: Sales areas", "name: X", 1), "- M", "- <img src=x>M", 1)}
	if plan := planFiles(t, client, bia, map[string]any{"files": hostile}); plan.CanApply {
		t.Errorf("something that is not an outline is applied: %s", hostile["maps/x.yaml"])
	}

	delete(files, "maps/sales-areas.yaml")
	delete(files, "cards/revenue.yaml")
	other.PostJSON(contentCode+"import", map[string]any{"files": files, "prune": true}).AssertOK()
	contains(t, other.Get("/api/v1/trash?type=region").AssertOK().Body, "Sales areas")
}

func TestTheCopiesOfATemplateHaveItsMap(t *testing.T) {
	a := openClientele(t, nil)
	s := pattern(t, a)
	region := `"region":"` + onMap(t, a.client, a.ana, s.card) + `"`
	copies := s.apply(a.kilo, a.zulu)
	for _, c := range []*customer{a.kilo, a.zulu} {
		if copies[c.ulid].Status != "created" {
			t.Fatalf("got %+v", copies[c.ulid])
		}
		board := copies[c.ulid].Dashboard.ULID
		card := cardsOf(t, a.owner.Get(dashboards+"/"+board).AssertOK().Body)[0]
		shown := a.owner.Get(rendered(card, dashboards+"/"+board)).AssertOK().Body
		contains(t, shown, region)
		contains(t, shown, `["s1","North","M`)
	}
	if list := data[[]struct{ ULID string }](t, a.owner.Get(regions)); len(list) != 1 {
		t.Errorf("there are %d maps, and not the one of the template", len(list))
	}
}
