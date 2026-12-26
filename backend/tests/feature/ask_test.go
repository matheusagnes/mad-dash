package feature_test

import (
	"encoding/json/v2"
	"net/http"
	"strings"
	"testing"

	"app/models"
	"app/tests"
)

const askOnce = "/api/v1/ai/ask"

type replied struct {
	Answer, ConversationID string
	Steps                  []struct{ Tool, Error string }
}

func answerOf(t *testing.T, body string) (got replied) {
	t.Helper()
	read := struct{ Data *replied }{&got}
	if err := json.Unmarshal([]byte(body), &read, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatalf("%s: %v", body, err)
	}

	return got
}

func TestAProgramAsksAndOnlyReads(t *testing.T) {
	model := speaks(t)
	client := assisted(t, model, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bob := tests.Join(t, client, "bob@example.com", models.Owner, &ana.Organization)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	keyed(t, client, ana)
	keyed(t, client, bob)
	source := connect(t, client, ana, nil)
	owner := client.WithToken(ana.Token)

	model.will(calling(using{"c1", "run_sql", map[string]any{"dataSourceUlid": source.ULID, "sql": "SELECT SUM(total) AS total FROM orders"}},
		using{"c2", "delete_dashboard", map[string]any{"ulid": "any", "confirm": true}}), saying("You sold 35."))
	body := owner.PostJSON(askOnce, map[string]any{"question": "How much did we sell?"}).AssertOK().Body
	got := answerOf(t, body)
	if got.Answer != "You sold 35." || len(got.Steps) != 2 || got.Steps[0].Tool != "run_sql" || got.Steps[1].Error == "" {
		t.Errorf("%+v", got)
	}
	contains(t, body, `"rows":[[35]]`)
	contains(t, model.last(), "nobody can approve anything here")
	for _, changes := range []string{"create_widget", "delete_dashboard", "publish_dashboard", "create_data_source", "share_dashboard"} {
		if strings.Contains(model.last(), `"name":"`+changes+`","description"`) {
			t.Errorf("the model was offered %s", changes)
		}
	}

	model.will(saying("Yes."))
	owner.PostJSON(askOnce, map[string]any{"question": "Sure?", "conversationId": got.ConversationID}).AssertOK()
	contains(t, model.last(), "How much did we sell?")
	client.WithToken(bob.Token).PostJSON(askOnce, map[string]any{"question": "And?", "conversationId": got.ConversationID}).AssertNotFound()
	client.WithToken(leo.Token).PostJSON(askOnce, map[string]any{"question": "How much?"}).AssertForbidden()
	owner.PostJSON(askOnce, map[string]any{}).AssertStatus(http.StatusUnprocessableEntity)

	model.will(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) })
	failed := owner.PostJSON(askOnce, map[string]any{"question": "Again?"}).AssertStatus(http.StatusBadGateway).Body
	contains(t, failed, `"ai.unavailable"`)
	contains(t, failed, `"reason":"key_refused"`)
	if strings.Contains(failed, aiKey) {
		t.Error(failed)
	}
}
