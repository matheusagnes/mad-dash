package feature_test

import (
	"encoding/json/v2"
	"net/http"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/models"
	"app/rowaccess"
	"app/tests"
)

type made struct {
	Data struct {
		ULID   string `json:"ulid"`
		Layout struct {
			Items []struct {
				Widget string `json:"widget"`
			} `json:"items"`
		} `json:"layout"`
	} `json:"data"`
	Meta struct {
		Xray struct {
			Dataset string `json:"dataset"`
		} `json:"xray"`
	} `json:"meta"`
}

func makes(t *testing.T, client *laraveltest.Client, as tests.Person, url string, body map[string]any) made {
	t.Helper()

	var answer made
	if err := json.Unmarshal([]byte(client.WithToken(as.Token).PostJSON(url, body).AssertStatus(http.StatusCreated).Body), &answer); err != nil {
		t.Fatal(err)
	}

	return answer
}

func kept[M any](t *testing.T, client *laraveltest.Client) int {
	t.Helper()
	count, err := model.Query[M]().Count(client.Context())
	if err != nil {
		t.Fatal(err)
	}

	return count
}

const xrays, kits = "/api/v1/browse/xray", "/api/v1/browse/business-kits"

func TestWhoMakesDashboardsFromATable(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	source := explored(t, client, ana, "CREATE TABLE sales (day DATE, total INTEGER)", "INSERT INTO sales VALUES ('2026-01-02', 7)")
	table := map[string]any{"datasource": source.ULID, "table": "orders"}
	kit := map[string]any{
		"datasource": source.ULID, "table": "sales", "kit": "sales", "name": "Sales", "mapping": map[string]any{"date": "day", "value": "total"},
	}

	board := makes(t, client, eva, xrays, table)
	model := map[string]any{"dataset": board.Meta.Xray.Dataset}
	makes(t, client, eva, xrays, model)
	makes(t, client, eva, kits, kit)
	dashboards, widgets, datasets := kept[models.Dashboard](t, client), kept[models.Widget](t, client), kept[models.Dataset](t, client)

	nothing := func(as tests.Person, status int, code string) {
		t.Helper()
		for url, bodies := range map[string][]map[string]any{xrays: {table, model}, kits: {kit}} {
			for _, body := range bodies {
				refused(t, client.WithToken(as.Token).PostJSON(url, body), status, code)
			}
		}
		if kept[models.Dashboard](t, client) != dashboards || kept[models.Widget](t, client) != widgets || kept[models.Dataset](t, client) != datasets {
			t.Error("something was left behind")
		}
	}
	nothing(leo, http.StatusForbidden, "auth.forbidden")
	nothing(bia, http.StatusNotFound, "resource.not_found")
	refused(t, client.WithToken(leo.Token).Delete(xrays+"/"+board.Data.ULID), http.StatusForbidden, "auth.forbidden")
	refused(t, client.WithToken(bia.Token).Delete(xrays+"/"+board.Data.ULID), http.StatusNotFound, "resource.not_found")

	client.WithToken(ana.Token).PutJSON("/api/v1/datasources/"+source.ULID+"/access", map[string]any{"restricted": true}).AssertOK()
	nothing(eva, http.StatusNotFound, "resource.not_found")
}

func TestDiscardingAnXray(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	max := tests.Join(t, client, "max@example.com", models.Editor, &ana.Organization)
	source := explored(t, client, ana)
	table := map[string]any{"datasource": source.ULID, "table": "orders"}
	discard := func(as tests.Person, board made) *webtest.Response {
		return client.WithToken(as.Token).Delete(xrays + "/" + board.Data.ULID)
	}
	gone := func(url string) {
		t.Helper()
		refused(t, client.WithToken(ana.Token).Get(url), http.StatusNotFound, "resource.not_found")
	}

	// An editor may not delete the dashboard of somebody else, and this is no way around it.
	board := makes(t, client, eva, xrays, table)
	refused(t, discard(max, board), http.StatusForbidden, "auth.forbidden")
	contains(t, client.WithToken(max.Token).Get(xrays+"/"+board.Data.ULID).AssertOK().Body, `"canDiscard":false`)
	client.WithToken(eva.Token).Get("/api/v1/dashboards/" + board.Data.ULID).AssertOK()
	discard(eva, board).AssertNoContent()
	gone("/api/v1/dashboards/" + board.Data.ULID)
	gone("/api/v1/datasets/" + board.Meta.Xray.Dataset)
	for _, item := range board.Data.Layout.Items {
		gone("/api/v1/widgets/" + item.Widget)
	}
	refused(t, discard(eva, board), http.StatusNotFound, "resource.not_found")

	// The model stays when another widget reads it by now.
	board = makes(t, client, eva, xrays, table)
	other := makes(t, client, max, xrays, map[string]any{"dataset": board.Meta.Xray.Dataset})
	discard(ana, board).AssertNoContent()
	client.WithToken(max.Token).Get("/api/v1/datasets/" + board.Meta.Xray.Dataset).AssertOK()
	// So does the one that was there before the X-ray.
	discard(max, other).AssertNoContent()
	client.WithToken(max.Token).Get("/api/v1/datasets/" + board.Meta.Xray.Dataset).AssertOK()

	// A widget on a dashboard that they may not change stops all of it.
	owner := client.WithToken(ana.Token)
	board = makes(t, client, eva, xrays, table)
	folder := makes(t, client, ana, "/api/v1/collections", map[string]any{"name": "Board"})
	theirs := makes(t, client, ana, "/api/v1/dashboards", map[string]any{"name": "Of the board", "collectionUlid": folder.Data.ULID})
	last := board.Data.Layout.Items[len(board.Data.Layout.Items)-1].Widget
	owner.PatchJSON("/api/v1/dashboards/"+theirs.Data.ULID, map[string]any{"layout": map[string]any{
		"tabs": []any{}, "items": []any{map[string]any{"widget": last, "x": 0, "y": 0, "w": 4, "h": 4}},
	}}).AssertOK()
	owner.PutJSON("/api/v1/collections/"+folder.Data.ULID+"/access", map[string]any{"restricted": true}).AssertOK()
	refused(t, discard(eva, board), http.StatusForbidden, "auth.forbidden")
	for _, item := range board.Data.Layout.Items {
		client.WithToken(eva.Token).Get("/api/v1/widgets/" + item.Widget).AssertOK()
	}
	client.WithToken(eva.Token).Get("/api/v1/dashboards/" + board.Data.ULID).AssertOK()
}

func TestAnXrayShowsEachReaderTheirRows(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	source := explored(t, client, ana)
	table := map[string]any{"datasource": source.ULID, "table": "orders"}
	drawn := func(as tests.Person, board made) string {
		t.Helper()
		var all strings.Builder
		for _, item := range board.Data.Layout.Items {
			all.WriteString(client.WithToken(as.Token).Get("/api/v1/widgets/" + item.Widget + "/render").AssertOK().Body)
		}

		return all.String()
	}
	contains(t, drawn(ana, makes(t, client, ana, xrays, table)), "north")

	// The sample of a table with something hidden does not show it.
	client.WithToken(ana.Token).PutJSON("/api/v1/metadata/datasources/"+source.ULID, map[string]any{
		"table": "orders", "columns": []any{map[string]any{"column": "region", "hidden": true}},
	}).AssertOK()
	if seen := drawn(ana, makes(t, client, ana, xrays, table)); strings.Contains(seen, "north") {
		t.Error("a hidden column is in", seen)
	}
	client.WithToken(ana.Token).PutJSON("/api/v1/metadata/datasources/"+source.ULID, map[string]any{
		"table": "orders", "columns": []any{map[string]any{"column": "region", "hidden": false}},
	}).AssertOK()

	fingerprint, err := rowaccess.Fingerprint(&source)
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Update(client.Context(), &source, db.Values{"row_security_enabled": true, "row_security_connection_hash": fingerprint}); err != nil {
		t.Fatal(err)
	}
	policy{t, client.WithToken(ana.Token), "/api/v1/datasources/" + source.ULID + "/row-policy"}.save(
		only("region", to("user", eva.User.ULID, "south")))
	for _, by := range []tests.Person{ana, eva} {
		board := makes(t, client, by, xrays, table)
		contains(t, drawn(ana, board), "north")
		seen := drawn(eva, board)
		contains(t, seen, "south")
		if strings.Contains(seen, "north") {
			t.Error("eva read", seen)
		}
	}
}
