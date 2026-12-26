package feature_test

import (
	"fmt"
	"net/http"
	"testing"

	"go.laravel.com/laraveltest"

	"app/models"
	"app/tests"
)

// segmented is the model of sales with the orders above a value as a segment, and a metric
// that uses it.
func segmented(above int) map[string]any {
	definition := sales()
	definition["segments"] = []any{map[string]any{
		"name": "big_order", "label": "Big order", "description": "Above the usual",
		"filter": []any{map[string]any{"field": "total", "op": ">", "value": above}},
	}}
	definition["metrics"] = append(definition["metrics"].([]any), map[string]any{
		"name": "big_revenue", "agg": "sum", "field": "total", "filter": []any{map[string]any{"segment": "big_order"}},
	})

	return definition
}

// charting creates a widget that shows a metric by region.
func charting(t *testing.T, client *laraveltest.Client, as tests.Person, dataset models.Dataset, name, metric string, filters ...any) string {
	t.Helper()

	return makes(t, client, as, widgets, map[string]any{
		"name": name, "kind": "model", "datasetUlid": dataset.ULID, "spec": map[string]any{
			"query":   map[string]any{"dimensions": []any{map[string]string{"field": "region"}}, "metrics": []string{metric}, "filters": filters},
			"display": map[string]any{"type": "bar"},
		},
	}).Data.ULID
}

func TestEverySavingOfAModelIsAVersion(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	source := connect(t, client, ana, nil)
	url, _ := modeled(t, client, ana, source, segmented(10))
	owner, editor := client.WithToken(ana.Token), client.WithToken(eva.Token)
	history := url + "/versions"

	contains(t, owner.Get(history).AssertOK().Body, `"version":1,"name":"Sales","description":null,"changes":[],"restoredFrom":null,"createdBy":{"ulid":"`+ana.User.ULID+`"`)
	editor.PatchJSON(url, map[string]any{"definition": segmented(20)}).AssertOK()
	contains(t, owner.Get(history).AssertOK().Body,
		`"version":2,"name":"Sales","description":null,"changes":[{"section":"segments","changed":["big_order"]}],"restoredFrom":null,"createdBy":{"ulid":"`+eva.User.ULID+`"`)

	// What says nothing new is not a version, and neither is moving it.
	owner.PatchJSON(url, map[string]any{"definition": segmented(20)}).AssertOK()
	folder := makes(t, client, ana, "/api/v1/collections", map[string]any{"name": "Finance"}).Data.ULID
	owner.PatchJSON(url, map[string]any{"collectionUlid": folder}).AssertOK()
	left(t, client, "content_versions", 2)

	owner.PatchJSON(url, map[string]any{"name": "Orders", "definition": sales()}).AssertOK()
	contains(t, owner.Get(history+"/1").AssertOK().Body, `"value":10`)
	contains(t, owner.Get(history+"?name=revenue").AssertOK().Body, `"total":0`)
	contains(t, owner.Get(history+"?name=big_revenue").AssertOK().Body, `"total":1`)

	contains(t, owner.PostJSON(history+"/2/restore", nil).AssertOK().Body, `"version":4,"name":"Sales"`)
	body := owner.Get(url).AssertOK().Body
	contains(t, body, `"name":"Sales"`)
	contains(t, body, `"value":20`)
	contains(t, owner.Get(history).AssertOK().Body, `"restoredFrom":2`)
	refused(t, owner.PostJSON(history+"/9/restore", nil), http.StatusNotFound, "resource.not_found")
	refused(t, owner.PostJSON(history+"/x/restore", nil), http.StatusNotFound, "resource.not_found")
}

func TestOnlyOneMetricGoesBack(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	url, _ := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	owner := client.WithToken(ana.Token)

	changed := sales()
	changed["metrics"] = []any{
		map[string]any{"name": "revenue", "agg": "avg", "field": "total"},
		map[string]any{"name": "orders", "agg": "count", "field": "*"},
	}
	owner.PatchJSON(url, map[string]any{"name": "Orders", "definition": changed}).AssertOK()
	owner.PostJSON(url+"/versions/1/restore", map[string]any{"name": "revenue"}).AssertOK()
	body := owner.Get(url).AssertOK().Body
	contains(t, body, `"name":"Orders"`)
	contains(t, body, `"agg":"sum"`)
	contains(t, body, `"name":"orders"`)
	refused(t, owner.PostJSON(url+"/versions/1/restore", map[string]any{"name": "orders"}), http.StatusUnprocessableEntity, "validation.failed")
}

func TestAVersionThatBreaksAWidgetAsksFirst(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	url, dataset := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	owner := client.WithToken(ana.Token)
	owner.PatchJSON(url, map[string]any{"definition": segmented(10)}).AssertOK()
	owner.PatchJSON(url, map[string]any{"definition": segmented(20)}).AssertOK()
	charting(t, client, ana, dataset, "Big ones", "big_revenue")
	charting(t, client, ana, dataset, "All of them", "revenue")

	usage := owner.Get("/api/v1/lineage/datasets/" + dataset.ULID + "/usage").AssertOK().Body
	contains(t, usage, `"segments":{"big_order":[`)

	response := owner.PostJSON(url+"/versions/2/restore", nil)
	refused(t, response, http.StatusConflict, "version.breaks")
	contains(t, response.Body, `"kind":"segment","name":"big_order","change":"changed"`)
	contains(t, response.Body, `"name":"Big ones"`)

	response = owner.PostJSON(url+"/versions/1/restore", nil)
	refused(t, response, http.StatusConflict, "version.breaks")
	contains(t, response.Body, `"kind":"metric","name":"big_revenue","change":"removed"`)
	left(t, client, "content_versions", 5)
	owner.PostJSON(url+"/versions/1/restore", map[string]any{"anyway": true}).AssertOK()
	left(t, client, "content_versions", 6)

	// Another label is not another number.
	owner.PostJSON(url+"/versions/3/restore", nil).AssertOK()
	labeled := segmented(20)
	labeled["segments"].([]any)[0].(map[string]any)["label"] = "Large order"
	owner.PatchJSON(url, map[string]any{"definition": labeled}).AssertOK()
	owner.PostJSON(url+"/versions/3/restore", nil).AssertOK()
}

func TestAWidgetGoesBackToWhatItWas(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	url, dataset := modeled(t, client, ana, connect(t, client, ana, nil), segmented(10))
	owner := client.WithToken(ana.Token)
	widget := widgets + "/" + charting(t, client, ana, dataset, "Big ones", "big_revenue")

	owner.PatchJSON(widget, map[string]any{"name": "All of them", "spec": map[string]any{
		"query":   map[string]any{"dimensions": []any{map[string]string{"field": "region"}}, "metrics": []string{"revenue"}},
		"display": map[string]any{"type": "bar"},
	}}).AssertOK()
	contains(t, owner.Get(widget+"/versions").AssertOK().Body, `"changes":[{"section":"name"},{"section":"question"}]`)
	contains(t, owner.Get(widget+"/versions/1").AssertOK().Body, `"big_revenue"`)
	owner.PostJSON(widget+"/versions/1/restore", nil).AssertOK()
	body := owner.Get(widget).AssertOK().Body
	contains(t, body, `"name":"Big ones"`)
	contains(t, body, `"big_revenue"`)

	// The model has lost what the version asks for.
	owner.PostJSON(widget+"/versions/2/restore", nil).AssertOK()
	owner.PatchJSON(url, map[string]any{"definition": sales()}).AssertOK()
	response := owner.PostJSON(widget+"/versions/1/restore", nil)
	if response.Status != http.StatusUnprocessableEntity {
		t.Errorf("got %d %s", response.Status, response.Body)
	}
	contains(t, response.Body, "big_revenue")
}

func TestWhoReadsAndRestoresVersions(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	url, dataset := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	widget := widgets + "/" + charting(t, client, ana, dataset, "By region", "revenue")

	for _, address := range []string{url, widget} {
		for _, of := range []struct {
			person tests.Person
			status int
			code   string
		}{{leo, http.StatusForbidden, "auth.forbidden"}, {bia, http.StatusNotFound, "resource.not_found"}} {
			as := client.WithToken(of.person.Token)
			refused(t, as.Get(address+"/versions"), of.status, of.code)
			refused(t, as.Get(address+"/versions/1"), of.status, of.code)
			refused(t, as.PostJSON(address+"/versions/1/restore", nil), of.status, of.code)
		}
		client.WithToken(eva.Token).PostJSON(address+"/versions/1/restore", nil).AssertOK()
	}

	// Whoever may read a collection, and not write in it, reads the versions only.
	folder := makes(t, client, ana, "/api/v1/collections", map[string]any{"name": "Finance"}).Data.ULID
	client.WithToken(ana.Token).PatchJSON(url, map[string]any{"collectionUlid": folder}).AssertOK()
	client.WithToken(ana.Token).PutJSON("/api/v1/collections/"+folder+"/access", map[string]any{
		"restricted": true, "userIds": []string{eva.User.ULID}, "userPermissions": map[string]string{eva.User.ULID: "view"},
	}).AssertOK()
	client.WithToken(eva.Token).Get(url + "/versions").AssertOK()
	refused(t, client.WithToken(eva.Token).PostJSON(url+"/versions/1/restore", nil), http.StatusForbidden, "auth.forbidden")
}

func TestTheOwnerIsAMember(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	url, dataset := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	owner := client.WithToken(ana.Token)
	for _, address := range []string{url, widgets + "/" + charting(t, client, ana, dataset, "By region", "revenue")} {
		contains(t, owner.Get(address).AssertOK().Body, `"owner":{"ulid":"`+ana.User.ULID+`"`)
		contains(t, owner.PatchJSON(address, map[string]any{"ownerUlid": eva.User.ULID}).AssertOK().Body, `"owner":{"ulid":"`+eva.User.ULID+`"`)
		refused(t, owner.PatchJSON(address, map[string]any{"ownerUlid": bia.User.ULID}), http.StatusUnprocessableEntity, "validation.failed")
		contains(t, owner.PatchJSON(address, map[string]any{"ownerUlid": nil}).AssertOK().Body, `"owner":null`)
	}
	left(t, client, "content_versions", 2)
}

func TestTheVersionsGoWithWhatTheyAreOf(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	url, dataset := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	owner := client.WithToken(ana.Token)
	charting(t, client, ana, dataset, "By region", "revenue")
	widget := charting(t, client, ana, dataset, "By region again", "revenue")
	owner.Delete(widgets + "/" + widget).AssertStatus(http.StatusNoContent)
	left(t, client, "content_versions", 3)
	owner.Delete("/api/v1/trash/widget/" + widget).AssertStatus(http.StatusNoContent)
	left(t, client, "content_versions", 2)
	owner.Get(url + "/versions").AssertOK()
}

func TestTheGlossary(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	const glossary = "/api/v1/glossary"
	term := map[string]any{"name": "Cliente ativo", "definition": "Bought in the last 90 days."}
	editor, viewer, other := client.WithToken(eva.Token), client.WithToken(leo.Token), client.WithToken(bia.Token)

	address := glossary + "/" + makes(t, client, eva, glossary, term).Data.ULID
	refused(t, editor.PostJSON(glossary, term), http.StatusUnprocessableEntity, "validation.failed")
	contains(t, viewer.Get(glossary).AssertOK().Body, `"definition":"Bought in the last 90 days."`)
	contains(t, viewer.Get(glossary+"?search=90").AssertOK().Body, "Cliente ativo")
	contains(t, viewer.Get(glossary+"?search=churn").AssertOK().Body, `"data":[]`)
	contains(t, other.Get(glossary).AssertOK().Body, `"data":[]`)

	refused(t, viewer.PostJSON(glossary, term), http.StatusForbidden, "auth.forbidden")
	refused(t, viewer.PatchJSON(address, term), http.StatusForbidden, "auth.forbidden")
	refused(t, viewer.Delete(address), http.StatusForbidden, "auth.forbidden")
	refused(t, other.PatchJSON(address, term), http.StatusNotFound, "resource.not_found")
	refused(t, other.Delete(address), http.StatusNotFound, "resource.not_found")

	contains(t, editor.PatchJSON(address, map[string]any{"definition": "Bought this year."}).AssertOK().Body, `"name":"Cliente ativo","definition":"Bought this year."`)
	contains(t, fmt.Sprint(connected(t, client, ana, "get_glossary").must("get_glossary", map[string]any{"search": "ativo"})), "Bought this year.")
	editor.Delete(address).AssertStatus(http.StatusNoContent)
	contains(t, viewer.Get(glossary).AssertOK().Body, `"data":[]`)
	contains(t, editor.Get("/api/v1/trash?type=term").AssertOK().Body, "Cliente ativo")
}

func TestAnAgentUsesSegmentsAndVersions(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	source := connect(t, client, ana, nil)
	claude := connected(t, client, ana, everything()...)
	dataset := claude.makes("dataset", map[string]any{"name": "Sales", "dataSourceUlid": source.ULID, "definition": segmented(10)})
	contains(t, fmt.Sprint(claude.must("list_datasets", map[string]any{})), "segments:[big_order]")

	spec := map[string]any{
		"query": map[string]any{
			"dimensions": []any{map[string]string{"field": "region"}}, "metrics": []string{"revenue"}, "filters": []any{map[string]string{"segment": "big_order"}},
		},
		"display": map[string]any{"type": "bar"},
	}
	claude.must("preview_widget", map[string]any{"kind": "model", "spec": spec, "datasetUlid": dataset})
	widget := claude.makes("widget", map[string]any{"name": "Big ones", "kind": "model", "spec": spec, "datasetUlid": dataset})
	contains(t, fmt.Sprint(claude.must("get_dataset_usage", map[string]any{"datasetUlid": dataset})), "Big ones")

	claude.must("update_dataset", map[string]any{"datasetUlid": dataset, "definition": segmented(20)})
	contains(t, fmt.Sprint(claude.must("list_versions", map[string]any{"datasetUlid": dataset, "name": "big_order"})), "version:2")
	contains(t, claude.fails("version.breaks", "restore_version", map[string]any{"datasetUlid": dataset, "version": 1}), "Big ones")
	claude.must("restore_version", map[string]any{"widgetUlid": widget, "version": 1})
	claude.fails("validation.failed", "list_versions", map[string]any{})
	claude.fails("validation.failed", "list_versions", map[string]any{"datasetUlid": dataset, "widgetUlid": widget})
}
