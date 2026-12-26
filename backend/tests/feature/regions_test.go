package feature

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
