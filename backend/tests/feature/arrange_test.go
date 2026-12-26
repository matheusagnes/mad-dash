package feature_test

import (
	"encoding/json/v2"
	"net/http"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"
)

type inPlaces struct {
	RowFields  []string     `json:"rowFields"`
	ColFields  []string     `json:"colFields"`
	RowHeaders [][]string   `json:"rowHeaders"`
	RowTotals  [][]*float64 `json:"rowTotals"`
	ColTotals  []*float64   `json:"colTotals"`
}

func TestAReaderArrangesAPivotWithTheFieldsOfItsAuthor(t *testing.T) {
	c := clicking(t)
	pivot := c.make(map[string]any{"name": "Pivot", "kind": "pivot", "datasetUlid": c.model.ULID, "spec": map[string]any{
		"pivot": map[string]any{
			"rows": []string{"state", "product"}, "cols": []any{map[string]string{"field": "day", "bucket": "month"}},
			"values": []any{map[string]string{"metric": "pieces"}}, "options": map[string]bool{"colTotals": false},
		},
		"display": map[string]any{"type": "pivot", "points": map[string]any{"by": []any{"id"}, "outside": []string{"by"}}},
	}})
	table := c.card(by("state", "revenue"), map[string]any{"type": "table"})
	link := c.link(pivot, table)
	token, _ := issued(t, c.client, c.ana, strings.TrimPrefix(c.board, dashboards+"/"), map[string]any{"ttl": 3600})

	read := func(response *webtest.Response) inPlaces {
		t.Helper()
		var got struct{ Data struct{ Block inPlaces } }
		if err := json.Unmarshal([]byte(response.AssertOK().Body), &got, json.MatchCaseInsensitiveNames(true)); err != nil {
			t.Fatal(err)
		}

		return got.Data.Block
	}

	for name, channel := range map[string]struct {
		client *laraveltest.Client
		url    string
	}{
		"studio": {c.client.WithToken(c.ana.Token), widgets + "/"}, "public": {c.client, link}, "embed": {c.client.WithToken(token), embed + "/widgets/"},
	} {
		t.Run(name, func(t *testing.T) {
			ask := func(card, reading string) *webtest.Response { return into(channel.client, channel.url+card, reading) }

			block := read(ask(pivot, `{"pivot":{"rows":[2],"cols":[0,1]}}`))
			if len(block.RowFields) != 1 || !slices.Equal(block.ColFields, []string{"state", "product"}) || len(block.RowHeaders) != 2 {
				t.Errorf("the swapped pivot is %+v", block)
			}
			if block.RowTotals != nil || block.ColTotals == nil {
				t.Errorf("the totals did not go with their fields: %+v", block)
			}
			if block := read(ask(pivot, `{"pivot":{"rows":[0],"cols":[1,2]}}`)); block.RowTotals != nil || block.ColTotals != nil {
				t.Errorf("a total that the author did not show is there: %+v", block)
			}
			// A click is about the pivot that is on the screen.
			ask(pivot, `{"pivot":{"rows":[2],"cols":[0,1]},"path":[{"at":{"@0":"2026-01-01","@1":"SP","@2":"pen","#":"pieces"},"by":"id"}]}`).AssertOK()

			for _, wrong := range []string{
				`{"pivot":{"rows":["secret"],"cols":[0,1,2]}}`, `{"pivot":{"rows":[0,1],"cols":[3]}}`,
				`{"pivot":{"rows":[0],"cols":[1]}}`, `{"pivot":{"rows":[0,0],"cols":[1,2]}}`,
			} {
				refused(t, ask(pivot, wrong), http.StatusUnprocessableEntity, "params.invalid")
			}
			refused(t, ask(table, `{"pivot":{"rows":[0]}}`), http.StatusUnprocessableEntity, "params.invalid")
		})
	}
}

func TestATableIsLaidOutAsItsAuthorWants(t *testing.T) {
	c := clicking(t)
	card := c.make(map[string]any{"name": "Hidden", "kind": "model", "datasetUlid": c.model.ULID, "spec": map[string]any{
		"query": map[string]any{"dimensions": []any{"state", "secret"}, "metrics": []string{"revenue"}},
		"map":   map[string]any{"columns": []any{map[string]any{"key": "state", "label": "State"}, map[string]any{"key": "revenue", "label": "Revenue"}}},
		"display": map[string]any{"type": "table", "style": map[string]any{"grid": map[string]any{
			"freeze": 2, "stripes": true, "numbers": true, "wrap": true, "widths": map[string]int{"state": 120, "secret": 90},
		}}},
	}})
	link := c.link(card)

	body := into(c.client, link+card, `{}`).AssertOK().Body
	if want := `"grid":{"freeze":2,"stripes":true,"numbers":true,"wrap":true,"widths":{"state":120}}`; !strings.Contains(body, want) {
		t.Errorf("the table is %s", body)
	}
	if strings.Contains(body, "secret") {
		t.Errorf("the width of a column that is not shown tells its name: %s", body)
	}

	for name, grid := range map[string]any{
		"freeze": map[string]any{"freeze": 9}, "widths": map[string]any{"widths": map[string]int{"state": 5000}}, "grid": []int{1},
	} {
		c.client.WithToken(c.ana.Token).PostJSON(widgets, map[string]any{"name": name, "kind": "model", "datasetUlid": c.model.ULID, "spec": map[string]any{
			"query": by("state", "revenue"), "display": map[string]any{"type": "table", "style": map[string]any{"grid": grid}},
		}}).AssertStatus(http.StatusUnprocessableEntity)
	}
}
