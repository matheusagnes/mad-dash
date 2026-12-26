package feature_test

import (
	"net/http"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/rowaccess"
	"app/tests"
)

// spending has eight, from 0 to 9000: the ones of SP go up to 90.
const spending = `CREATE TABLE visits (at TEXT, state TEXT, spent REAL);
	INSERT INTO visits VALUES
		('2026-01-05 09:10:00', 'SP', 0), ('2026-01-05 09:50:00', 'SP', 5), ('2026-01-11 23:00:00', 'SP', 42.5), ('2026-02-02 08:00:00', 'SP', 90),
		('2026-01-06 09:00:00', 'RJ', 1000), ('2026-03-07 10:00:00', 'RJ', 2500), ('2026-03-08 10:30:00', 'RJ', 2600), ('2026-12-31 00:00:00', 'RJ', 9000)`

func visitModel() map[string]any {
	field := func(name, kind string) map[string]any {
		return map[string]any{"name": name, "type": kind, "table": "v", "column": name}
	}

	return map[string]any{
		"primary": "v", "tables": []any{map[string]any{"alias": "v", "name": "visits"}},
		"fields":  []any{field("at", "datetime"), field("state", "string"), field("spent", "number")},
		"metrics": []any{map[string]any{"name": "visits", "agg": "count", "field": "*"}},
	}
}

func grouped(kind string, dimension map[string]any) map[string]any {
	return map[string]any{
		"query":   map[string]any{"dimensions": []any{dimension}, "metrics": []string{"visits"}},
		"display": map[string]any{"type": kind},
	}
}

func TestGroupsThatComeAroundAreInOrder(t *testing.T) {
	w := tell(t, nil)
	w.exec(spending)
	_, stored := modeled(t, w.client, w.ana, w.source, visitModel())
	owner := w.client.WithToken(w.ana.Token)
	for bucket, want := range map[string]string{
		"hour-of-day":   `"labelFormat":{"kind":"hour","noSum":true},"horizontal":false,"data":[{"label":"0","value":1},{"label":"8","value":1},{"label":"9","value":3},{"label":"10","value":2},{"label":"23","value":1}]`,
		"day-of-week":   `"data":[{"label":"1","value":3},{"label":"2","value":1},{"label":"4","value":1},{"label":"6","value":1},{"label":"7","value":2}]`,
		"month-of-year": `"data":[{"label":"1","value":4},{"label":"2","value":1},{"label":"3","value":2},{"label":"12","value":1}]`,
		"hour":          `"data":[{"label":"2026-01-05 09:00:00","value":2},{"label":"2026-01-06 09:00:00","value":1}`,
	} {
		spec := grouped("bar", map[string]any{"field": "at", "bucket": bucket})
		spec["display"].(map[string]any)["drill"] = map[string]any{"enabled": true, "mode": "filter"}
		body := owner.PostJSON(widgets+"/preview", map[string]any{"kind": "model", "datasetUlid": stored.ULID, "spec": spec}).AssertOK().Body
		contains(t, body, want)
		if strings.Contains(body, `"k":`) {
			t.Errorf("%s: a click would look for a number in a date: %s", bucket, body)
		}
	}
}

func TestAutomaticRangesFitTheNumbersOfWhoReads(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Viewer, &ana.Organization)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	source := connect(t, client, ana, func(s *models.DataSource) { s.RowSecurityEnabled = true })
	fingerprint, err := rowaccess.Fingerprint(&source)
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Update(client.Context(), &source, db.Values{"row_security_connection_hash": fingerprint}); err != nil {
		t.Fatal(err)
	}
	(&told{t: t, client: client, source: source}).exec(spending)
	_, stored := modeled(t, client, ana, source, visitModel())
	owner := client.WithToken(ana.Token)
	card := ulidOf(t, owner.PostJSON(widgets, map[string]any{
		"name": "Spent", "kind": "model", "datasetUlid": stored.ULID, "spec": grouped("histogram", map[string]any{"field": "spent", "bucket": "range"}),
	}).AssertStatus(http.StatusCreated).Body)
	policy{t, owner, "/api/v1/datasources/" + source.ULID + "/row-policy"}.save([]map[string]any{{
		"name": "visits", "mode": "filter", "column": "state", "grants": []map[string]any{to("user", eva.User.ULID, "SP")},
	}})

	for person, want := range map[*tests.Person]string{
		&ana: `"labelFormat":{"kind":"range","noSum":true,"step":1000},"horizontal":false,"data":[{"label":"0","value":4},{"label":"1000","value":1},{"label":"2000","value":2},{"label":"3000","value":0},`,
		// A width of 1000 would tell that somebody else spent thousands.
		&eva: `"labelFormat":{"kind":"range","noSum":true,"step":10},"horizontal":false,"data":[{"label":"0","value":2},{"label":"10","value":0},`,
		&leo: `"type":"callout"`,
	} {
		contains(t, client.WithToken(person.Token).Get(widgets+"/"+card+"/render").AssertOK().Body, want)
	}
}
