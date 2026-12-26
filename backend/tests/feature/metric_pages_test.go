package feature_test

import (
	"net/http"
	"testing"

	"app/models"
	"app/tests"
)

const allMetrics = "/api/v1/datasets/metrics"

func TestAMetricHasAPage(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	source := connect(t, client, ana, nil)
	_, dataset := modeled(t, client, ana, source, customerModel())
	owner, editor, reader, stranger := client.WithToken(ana.Token), client.WithToken(eva.Token), client.WithToken(leo.Token), client.WithToken(bia.Token)
	page := "/api/v1/datasets/" + dataset.ULID + "/metrics/revenue"

	// Nobody said anything: every group, the first date, and who answers for the model.
	body := reader.Get(page).AssertOK().Body
	contains(t, body, `"dateField":"day"`)
	contains(t, body, `"dimensions":[{"name":"place","label":"place","type":"string"},{"name":"person"`)
	contains(t, body, `"chosen":{"owner":false,"dateField":false,"dimensions":false}`)
	contains(t, body, `"verification":null`)
	contains(t, body, `"canEdit":false`)
	contains(t, editor.Get(page).AssertOK().Body, `"canEdit":true`)
	contains(t, reader.Get(allMetrics).AssertOK().Body, `"name":"revenue"`)
	contains(t, reader.Get(allMetrics+"?library=1").AssertOK().Body, `"total":0`)

	// Another organization, and who only reads.
	said := map[string]any{"ownerUlid": eva.User.ULID, "dimensions": []string{"person", "place"}, "dateField": "day"}
	stranger.Get(page).AssertNotFound()
	lacks(t, stranger.Get(allMetrics).AssertOK().Body, "revenue")
	stranger.PatchJSON(page, said).AssertNotFound()
	stranger.PutJSON(page+"/verification", nil).AssertNotFound()
	stranger.Delete(page + "/verification").AssertNotFound()
	refused(t, reader.PatchJSON(page, said), http.StatusForbidden, "auth.forbidden")
	for _, as := range []*tests.Person{&eva, &leo} {
		refused(t, client.WithToken(as.Token).PutJSON(page+"/verification", nil), http.StatusForbidden, "auth.forbidden")
		refused(t, client.WithToken(as.Token).Delete(page+"/verification"), http.StatusForbidden, "auth.forbidden")
	}
	refused(t, editor.PatchJSON(page, map[string]any{"library": true}), http.StatusForbidden, "auth.forbidden")
	owner.Get("/api/v1/datasets/" + dataset.ULID + "/metrics/nothing").AssertNotFound()

	body = editor.PatchJSON(page, said).AssertOK().Body
	contains(t, body, `"dimensions":[{"name":"person","label":"person","type":"string"},{"name":"place"`)
	contains(t, body, `"owner":{"ulid":"`+eva.User.ULID+`"`)
	for _, wrong := range []map[string]any{
		{"dimensions": []string{"nothing"}}, {"dimensions": []string{"day"}}, {"dateField": "place"}, {"dateField": "nothing"}, {"ownerUlid": bia.User.ULID},
	} {
		refused(t, editor.PatchJSON(page, wrong), http.StatusUnprocessableEntity, "validation.failed")
	}
	contains(t, reader.Get(page).AssertOK().Body, `"chosen":{"owner":true,"dateField":true,"dimensions":true}`)

	owner.PatchJSON(page, map[string]any{"library": true}).AssertOK()
	contains(t, reader.Get(allMetrics+"?library=1").AssertOK().Body, `"total":1`)
	contains(t, reader.Get(allMetrics+"?verified=1").AssertOK().Body, `"total":0`)
	contains(t, owner.PutJSON(page+"/verification", map[string]any{"note": "Looked at"}).AssertOK().Body, `"state":"verified"`)
	contains(t, reader.Get(allMetrics+"?verified=1").AssertOK().Body, `"total":1`)

	// The model has another calculation, so nobody looked at this one.
	definition := customerModel()
	definition["fields"] = append(definition["fields"].([]any), map[string]any{"name": "more", "type": "number", "expression": "total + 1"})
	editor.PatchJSON("/api/v1/datasets/"+dataset.ULID, map[string]any{"definition": definition}).AssertOK()
	contains(t, reader.Get(page).AssertOK().Body, `"state":"stale"`)
	contains(t, reader.Get(allMetrics+"?verified=1").AssertOK().Body, `"total":0`)
	contains(t, owner.PutJSON(page+"/verification", nil).AssertOK().Body, `"state":"verified"`)
	contains(t, owner.Delete(page+"/verification").AssertOK().Body, `"verification":null`)

	// The group of analysts verifies too, and does not let in who only reads.
	owner.PostJSON(groupsURL, map[string]any{
		"name": "Analysts", "userIds": []string{eva.User.ULID, leo.User.ULID}, "abilities": []string{"data"},
	}).AssertStatus(http.StatusCreated)
	contains(t, editor.PutJSON(page+"/verification", nil).AssertOK().Body, `"state":"verified"`)
	editor.PatchJSON(page, map[string]any{"library": false}).AssertOK()
	refused(t, reader.Delete(page+"/verification"), http.StatusForbidden, "auth.forbidden")
}

func TestTheSearchFindsRecordsOfTheModelsThatWereMarked(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	source := connect(t, client, ana, nil)
	(&told{t: t, source: source}).exec(customers)
	_, dataset := modeled(t, client, ana, source, customerModel())
	owner, reader, stranger := client.WithToken(ana.Token), client.WithToken(leo.Token), client.WithToken(bia.Token)
	model, records := "/api/v1/datasets/"+dataset.ULID, "/api/v1/search/records?q="

	contains(t, reader.Get(records+"Southern").AssertOK().Body, `"data":[]`)
	refused(t, reader.PatchJSON(model, map[string]any{"searchField": "person"}), http.StatusForbidden, "auth.forbidden")
	for _, wrong := range []string{"total", "nothing"} {
		refused(t, owner.PatchJSON(model, map[string]any{"searchField": wrong}), http.StatusUnprocessableEntity, "validation.failed")
	}
	contains(t, owner.PatchJSON(model, map[string]any{"searchField": "person"}).AssertOK().Body, `"searchField":"person"`)
	contains(t, reader.Get(records+"southern").AssertOK().Body, `"field":"person","label":"person","values":["Saul Southern","Sofia Southern"]`)
	contains(t, reader.Get(records+"%25").AssertOK().Body, `"data":[]`)
	contains(t, reader.Get(records+"so").AssertOK().Body, `"data":[]`)
	contains(t, reader.Get(records+"southern&verified=1").AssertOK().Body, `"data":[]`)
	contains(t, stranger.Get(records+"southern").AssertOK().Body, `"data":[]`)

	contains(t, owner.PatchJSON(model, map[string]any{"searchField": nil}).AssertOK().Body, `"searchField":null`)
	contains(t, reader.Get(records+"southern").AssertOK().Body, `"data":[]`)
}

func TestWhatATableIs(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	source := explored(t, client, ana)
	owner, editor, reader := client.WithToken(ana.Token), client.WithToken(eva.Token), client.WithToken(leo.Token)
	metadata, list := "/api/v1/metadata/datasources/"+source.ULID, "/api/v1/browse/tables?datasource="+source.ULID
	say := func(attributes map[string]any, columns ...any) map[string]any {
		return map[string]any{"table": "orders", "attributes": attributes, "columns": columns}
	}

	contains(t, reader.Get(asked(source, "dictionary", "orders")).AssertOK().Body, `"name":"total","label":"total","description":null`)
	client.WithToken(bia.Token).Get(asked(source, "dictionary", "orders")).AssertNotFound()
	refused(t, editor.PutJSON(metadata, say(map[string]any{"kind": "transaction"})), http.StatusForbidden, "auth.forbidden")
	for _, wrong := range []map[string]any{{"kind": "nothing"}, {"ownerUlid": bia.User.ULID}} {
		refused(t, owner.PutJSON(metadata, say(wrong)), http.StatusUnprocessableEntity, "validation.failed")
	}

	owner.PutJSON(metadata, say(map[string]any{"kind": "transaction", "ownerUlid": eva.User.ULID, "library": true, "description": "What was sold"},
		map[string]any{"column": "total", "displayName": "Amount"}, map[string]any{"column": "region", "hidden": true})).AssertOK()
	body := reader.Get(asked(source, "dictionary", "orders")).AssertOK().Body
	contains(t, body, `"label":"Amount"`)
	contains(t, body, `"kind":"transaction"`)
	contains(t, body, `"owner":{"ulid":"`+eva.User.ULID+`"`)
	lacks(t, body, `"region"`)
	contains(t, reader.Get(list+"&library=1").AssertOK().Body, `"name":"orders"`)

	// Only for who edits content.
	owner.PutJSON(metadata, say(map[string]any{"internal": true})).AssertOK()
	lacks(t, reader.Get(list).AssertOK().Body, `"name":"orders"`)
	lacks(t, reader.Get(list+"&library=1").AssertOK().Body, `"name":"orders"`)
	lacks(t, reader.Get(metadata).AssertOK().Body, `orders`)
	for _, what := range []string{"dictionary", "preview", "profile"} {
		reader.Get(asked(source, what, "orders")).AssertNotFound()
		editor.Get(asked(source, what, "orders")).AssertOK()
	}
	contains(t, editor.Get(list).AssertOK().Body, `"internal":true`)

	owner.PutJSON(metadata, say(map[string]any{"library": false})).AssertOK()
	contains(t, editor.Get(list+"&library=1").AssertOK().Body, `"data":[]`)
}
