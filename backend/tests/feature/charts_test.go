package feature_test

import (
	"net/http"
	"strings"
	"testing"

	"app/models"
	"app/tests"
)

func TestTheColorsOfAnOrganization(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	_, dataset := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	board, _ := shown(t, client, ana, dataset)
	const current = "/api/v1/organizations/current"
	const palette = `"palette":["#112233","#AABBCC"]`
	colors := map[string]any{"palette": []string{"#112233", "#AABBCC"}}

	refused(t, client.WithToken(eva.Token).PatchJSON(current, colors), http.StatusForbidden, "auth.forbidden")
	owner := client.WithToken(ana.Token)
	for _, wrong := range []any{[]string{"red"}, []string{"#112233", "url(x)"}, "#112233", make([]string, 7)} {
		owner.PatchJSON(current, map[string]any{"palette": wrong}).AssertStatus(http.StatusUnprocessableEntity)
	}
	owner.PatchJSON(current, map[string]any{"locale": "es"}).AssertOK()
	contains(t, owner.PatchJSON(current, colors).AssertOK().Body, palette)
	kept := owner.Get(current).AssertOK().Body
	contains(t, kept, palette)
	contains(t, kept, `"locale":"es"`)
	if body := client.WithToken(bia.Token).Get(current).AssertOK().Body; strings.Contains(body, "palette") {
		t.Errorf("the colors reached another organization: %s", body)
	}

	token, _ := issued(t, client, ana, board, nil)
	contains(t, client.WithToken(token).Get(embed+"/dashboards/"+board).AssertOK().Body, palette)
	owner.PatchJSON(current, map[string]any{"palette": nil}).AssertOK()
	if body := client.WithToken(token).Get(embed + "/dashboards/" + board).AssertOK().Body; strings.Contains(body, "palette") {
		t.Errorf("the colors are still there: %s", body)
	}
}

func TestChartsAreDrawnOnTheServer(t *testing.T) {
	s := keep(t, nil)
	run(t, *s.source.Database, `DELETE FROM orders; INSERT INTO orders (region, total, day) VALUES
		('SP', 10, '2026-01-05'), ('São Paulo', 40, '2026-02-10'), ('Bahia', 50, '2026-01-10'), ('Lisbon', 7, '2026-02-10')`)
	draw := func(kind string, spec map[string]any) string {
		t.Helper()

		return s.owner.PostJSON(widgets+"/preview", map[string]any{"kind": kind, "datasetUlid": s.dataset.ULID, "spec": spec}).AssertOK().Body
	}
	month := map[string]any{"field": "day", "bucket": "month"}
	region := map[string]any{"field": "region"}
	spec := func(chart string, style map[string]any, dimensions ...any) map[string]any {
		return map[string]any{
			"query":   map[string]any{"dimensions": dimensions, "metrics": []string{"revenue"}, "orderBy": []any{map[string]any{"ref": "revenue"}}},
			"display": map[string]any{"type": chart, "style": style},
		}
	}

	brazil := draw("model", spec("map_br", nil, region))
	contains(t, brazil, `"notices":[{"reason":"unknown_state","count":1,"examples":["Lisbon"]}]`)
	contains(t, brazil, `"uf":"SP","value":50`)
	cities := draw("model", spec("map_br", map[string]any{"region": "SP"}, region))
	contains(t, cities, `"region":"SP","data":[{"uf":"SP","code":"3550308","name":"São Paulo","value":`)
	contains(t, cities, `"reason":"unknown_city"`)
	outlines := s.client.WithToken("").Get("/api/public/v1/places/SP").AssertOK()
	contains(t, outlines.Body, `["3550308","São Paulo","M`)
	s.client.WithToken("").Get("/api/public/v1/places/XX").AssertNotFound()
	contains(t, draw("model", spec("heatmap", nil, region, month)), `"xLabels":["2026-01-01","2026-02-01"]`)
	contains(t, draw("model", spec("heatmap", nil, region, month)), `[null,40]`)
	contains(t, draw("model", spec("waterfall", map[string]any{"order": []string{"Bahia"}}, region)), `"steps":[{"label":"Bahia","value":50,"from":0,"to":50`)

	red := map[string]any{"col": "revenue", "kind": "rule", "op": "<", "value": 20, "tone": "neg", "label": "Low"}
	contains(t, draw("model", spec("table", map[string]any{"conditions": []any{red}}, region)),
		`"looks":[{"col":"revenue","cells":[{"tone":"neg","label":"Low"},{"tone":"neg","label":"Low"},null,null]}]`)
	contains(t, draw("model", spec("bar", map[string]any{"goals": []any{map[string]any{"value": 30, "label": "Goal"}}, "trendLine": true}, month)),
		`"goals":[{"label":"Goal","value":30}],"trendLines":[{"name":"","points":[47,60]}]`)
	matrix := draw("pivot", map[string]any{
		"pivot": map[string]any{
			"rows": []any{region}, "cols": []any{month}, "values": []any{map[string]any{"metric": "revenue"}},
		},
		"display": map[string]any{"type": "pivot", "style": map[string]any{"conditions": []any{red}}},
	})
	contains(t, matrix, `"colFormats":[{"kind":"date","date":"month"}]`)
	contains(t, matrix, `"looks":[[null,null],[null,{"tone":"neg","label":"Low"}],[{"tone":"neg","label":"Low"},null],[null,null]]`)

	wrong := spec("table", map[string]any{"conditions": []any{map[string]any{"col": "revenue", "kind": "rule", "op": ">", "tone": "neg"}}}, region)
	contains(t, s.owner.PostJSON(widgets+"/preview", map[string]any{"kind": "model", "datasetUlid": s.dataset.ULID, "spec": wrong}).
		AssertStatus(http.StatusUnprocessableEntity).Body, "display.style.conditions")
	contains(t, s.owner.PostJSON(widgets+"/preview", map[string]any{"kind": "model", "datasetUlid": s.dataset.ULID, "spec": spec("sankey", nil, region)}).
		AssertStatus(http.StatusUnprocessableEntity).Body, "it needs two groups and a number")
}
