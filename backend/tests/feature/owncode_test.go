package feature_test

import (
	"net/http"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"app/models"
	"app/tests"
)

const (
	ownCode    = "/api/v1/organizations/current/own-code"
	cardCode   = `<b id="own-table"></b><script>mad.on(() => {})</script>`
	noteCode   = `<b id="own-note"></b>`
	unseenCode = `<b id="nobody-allowed"></b>`
)

// coded publishes a dashboard with a table that code draws, a card that is only code, and another
// one whose code nobody let run.
func coded(t *testing.T, client *laraveltest.Client, as tests.Person) (board, widget string, dataset models.Dataset) {
	t.Helper()
	_, dataset = modeled(t, client, as, connect(t, client, as, nil), sales())
	owner := client.WithToken(as.Token)
	spec := bars("table")
	spec["display"].(map[string]any)["style"] = map[string]any{"html": "\n" + cardCode + "\n"}
	widget = ulidOf(t, owner.PostJSON(widgets, map[string]any{
		"name": "Revenue", "kind": "model", "datasetUlid": dataset.ULID, "spec": spec,
	}).AssertStatus(http.StatusCreated).Body)
	address := arranged(t, client, as, "Sales")
	layout := showing(widget)
	for i, code := range []string{noteCode, unseenCode} {
		layout["items"] = append(layout["items"].([]any), map[string]any{
			"kind": "text", "id": []string{"one", "two"}[i], "variant": "html", "title": "Mine", "html": code,
			"cards": map[string]any{"sales": widget, "gone": strings.Repeat("0", 26)}, "x": 0, "y": 10 + 4*i, "w": 6, "h": 4,
		})
	}
	owner.PatchJSON(address, map[string]any{"layout": layout}).AssertOK()
	owner.PostJSON(address+"/publish", nil).AssertOK()

	return strings.TrimPrefix(address, dashboards+"/"), widget, dataset
}

func TestCodeOnlyRunsAfterAPersonLetsIt(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	board, widget, dataset := coded(t, client, ana)
	owner, editor, reader := client.WithToken(ana.Token), client.WithToken(eva.Token), client.WithToken(leo.Token)
	link := linked(t, owner.PostJSON(dashboards+"/"+board+"/public-link", nil))
	token, _ := issued(t, client, ana, board, nil)
	pages := map[string]func() string{
		"studio": func() string {
			return reader.Get(dashboards+"/"+board).AssertOK().Body + reader.Get(rendered(widget, board)).AssertOK().Body
		},
		"link": func() string {
			return client.Get(public+link.Token).AssertOK().Body + client.Get(public+link.Token+"/widgets/"+widget+"/render").AssertOK().Body
		},
		"embed": func() string {
			visitor := client.WithToken(token)

			return visitor.Get(embed+"/dashboards/"+board).AssertOK().Body + visitor.Get(embed+"/widgets/"+widget+"/render").AssertOK().Body
		},
	}
	runs := func(when string, want ...string) {
		t.Helper()
		for name, page := range pages {
			body := page()
			for _, id := range []string{"own-table", "own-note", "nobody-allowed"} {
				wanted := false
				for _, one := range want {
					wanted = wanted || one == id
				}
				if strings.Contains(body, id) != wanted {
					t.Errorf("%s, %s: %s is there: %v", when, name, id, !wanted)
				}
			}
			contains(t, body, `"type":"table"`)
			// The team reads that the card waits for somebody. A visitor does not get the card.
			if strings.Contains(body, `"closed":true`) != (name == "studio") {
				t.Errorf("%s, %s: a closed card is there: %v", when, name, name != "studio")
			}
		}
	}
	allow := map[string]any{"html": cardCode}

	runs("turned off")
	refused(t, editor.PostJSON(ownCode+"/allowed", allow), http.StatusUnprocessableEntity, "validation.failed")
	refused(t, editor.PutJSON(ownCode, map[string]any{"enabled": true}), http.StatusForbidden, "auth.forbidden")
	owner.PutJSON(ownCode, map[string]any{"enabled": true}).AssertOK()
	runs("turned on, with nothing allowed")

	refused(t, reader.PostJSON(ownCode+"/allowed", allow), http.StatusForbidden, "auth.forbidden")
	key := keyOf(t, client, ana, "Portal", models.Editor, 30)
	refused(t, client.WithToken(key.Key).PostJSON(ownCode+"/allowed", allow), http.StatusForbidden, "auth.forbidden")
	other := client.WithToken(bia.Token)
	other.PutJSON(ownCode, map[string]any{"enabled": true}).AssertOK()
	other.PostJSON(ownCode+"/allowed", allow).AssertOK()
	runs("allowed by another organization")
	contains(t, editor.PostJSON(ownCode+"/asked", allow).AssertOK().Body, `"allowed":false`)

	contains(t, editor.PostJSON(ownCode+"/allowed", allow).AssertOK().Body, `"allowed":true`)
	editor.PostJSON(ownCode+"/allowed", allow).AssertOK()
	editor.PostJSON(ownCode+"/allowed", map[string]any{"html": noteCode}).AssertOK()
	runs("two allowed", "own-table", "own-note")
	spec := bars("table")
	spec["display"].(map[string]any)["style"] = map[string]any{"html": cardCode}
	question := map[string]any{"kind": "model", "datasetUlid": dataset.ULID, "spec": spec}
	contains(t, owner.PostJSON(widgets+"/preview", question).AssertOK().Body, "own-table")
	said := connected(t, client, ana, everything()...).ask("tools/call", map[string]any{"name": "preview_widget", "arguments": question})
	if contains(t, said, "north"); strings.Contains(said, "own-table") {
		t.Errorf("an agent gets the code of a drawing: %s", said)
	}
	contains(t, owner.Get(dashboards+"/"+board).AssertOK().Body, `"cards":{"sales":"`+widget+`"}`)

	// The trail says who, and has none of the code.
	allowed := lines(t, client, ana, "action=card_code_allowed")
	if len(allowed) != 2 || allowed[0].Person.ULID != eva.User.ULID || strings.Contains(allowed[1].Details["code"].(string), "own") {
		t.Errorf("got %+v", allowed)
	}
	if turned := lines(t, client, ana, "action=own_code_changed"); len(turned) != 1 || turned[0].Details["on"] != true {
		t.Errorf("got %+v", turned)
	}

	owner.PutJSON(ownCode, map[string]any{"enabled": false}).AssertOK()
	runs("turned off again")
}
