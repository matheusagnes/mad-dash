package feature_test

import (
	"net/http"
	"testing"

	"app/models"
	"app/tests"
)

// Whoever only reads asks a model whatever it has names for. What takes SQL, knowing the
// tables or saving is for who edits.
func TestAReaderAsksAModel(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Viewer, nil)
	source := connect(t, client, ana, nil)
	address, dataset := modeled(t, client, ana, source, sales())
	reader, stranger := client.WithToken(leo.Token), client.WithToken(bia.Token)

	question := map[string]any{"query": tableOf("region", "revenue")["query"]}
	contains(t, reader.PostJSON(address+"/preview", question).AssertOK().Body, `[["north",5],["south",30]]`)
	card := map[string]any{"kind": "model", "datasetUlid": dataset.ULID, "spec": tableOf("region", "revenue")}
	contains(t, reader.PostJSON(widgets+"/preview", card).AssertOK().Body, `"revenue":30`)
	refused(t, stranger.PostJSON(address+"/preview", question), http.StatusNotFound, "resource.not_found")
	refused(t, stranger.PostJSON(widgets+"/preview", card), http.StatusNotFound, "resource.not_found")

	// Every region, and then the largest of them.
	largest := map[string]any{"name": "largest", "agg": "max", "field": "revenue"}
	steps := map[string]any{"dimensions": []string{"region"}, "metrics": []string{"revenue"}, "steps": []any{
		map[string]any{"measures": []any{largest}, "metrics": []string{"largest"}},
	}}
	contains(t, reader.PostJSON(address+"/preview", map[string]any{"query": steps}).AssertOK().Body, `[[30]]`)
	refused(t, stranger.PostJSON(address+"/preview", map[string]any{"query": steps}), http.StatusNotFound, "resource.not_found")
	pivoted := map[string]any{"kind": "pivot", "datasetUlid": dataset.ULID, "spec": map[string]any{
		"display": map[string]any{"type": "pivot"}, "pivot": map[string]any{
			"rows": []string{"region"}, "values": []string{"largest"}, "measures": []any{largest},
			"from": map[string]any{"dimensions": []string{"region"}, "metrics": []string{"revenue"}},
		},
	}}
	contains(t, reader.PostJSON(widgets+"/preview", pivoted).AssertOK().Body, `30`)
	refused(t, stranger.PostJSON(widgets+"/preview", pivoted), http.StatusNotFound, "resource.not_found")

	// A definition is somebody's work, and says which tables there are.
	refused(t, reader.PostJSON(address+"/preview", map[string]any{"query": question["query"], "definition": sales()}), http.StatusForbidden, "auth.forbidden")
	for _, body := range []map[string]any{
		{"kind": "sql", "dataSourceUlid": source.ULID, "spec": map[string]any{"sql": "SELECT 1 AS n", "display": map[string]any{"type": "table"}}},
		{"kind": "sql", "datasetUlid": dataset.ULID, "spec": map[string]any{"sql": "SELECT 1 AS n", "display": map[string]any{"type": "table"}}},
		{"kind": "model", "dataSourceUlid": source.ULID, "table": "orders", "spec": tableOf("region", "")},
	} {
		refused(t, reader.PostJSON(widgets+"/preview", body), http.StatusForbidden, "auth.forbidden")
	}
	card["name"] = "Mine"
	refused(t, reader.PostJSON(widgets, card), http.StatusForbidden, "auth.forbidden")

	// The models that they may not see are not there.
	client.WithToken(ana.Token).PutJSON("/api/v1/datasources/"+source.ULID+"/access", map[string]any{"restricted": true}).AssertOK()
	refused(t, reader.PostJSON(address+"/preview", question), http.StatusNotFound, "resource.not_found")
	refused(t, reader.PostJSON(widgets+"/preview", card), http.StatusNotFound, "resource.not_found")
}
