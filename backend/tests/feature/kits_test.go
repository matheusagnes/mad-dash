package feature_test

import (
	"encoding/json/v2"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/engine/kit"
	"app/models"
	"app/tests"
)

const kitExample = "/api/v1/browse/business-kits/example"

func TestEveryKitHasAnExample(t *testing.T) {
	root := t.TempDir()
	client := tests.New(t, map[string]string{"MD_SQLITE_ROOT": root})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	asked := func(name string) map[string]any {
		return map[string]any{"kit": name, "name": name, "locale": "pt-BR", "readerSource": "Inventado", "labels": map[string]any{"count": "Quantos"}}
	}
	refused(t, client.WithToken(leo.Token).PostJSON(kitExample, asked(kit.Cash)), http.StatusForbidden, "auth.forbidden")
	refused(t, client.WithToken(eva.Token).PostJSON(kitExample, asked("payroll")), http.StatusUnprocessableEntity, "validation.failed")

	editor := client.WithToken(eva.Token)
	first := map[string]string{}
	for _, name := range kit.Names {
		body := editor.PostJSON(kitExample, asked(name)).AssertOK().Body
		first[name] = ulidOf(t, body)
		var shown struct {
			Data struct {
				Layout struct{ Items []struct{ Widget string } }
			}
		}
		if err := json.Unmarshal([]byte(body), &shown, json.MatchCaseInsensitiveNames(true)); err != nil {
			t.Fatal(err)
		}
		if len(shown.Data.Layout.Items) != 4 {
			t.Errorf("%s has %d cards", name, len(shown.Data.Layout.Items))
		}
		for _, item := range shown.Data.Layout.Items {
			body := editor.Get(rendered(item.Widget, dashboards+"/"+first[name])).AssertOK().Body
			if !strings.Contains(body, `"rowCount":`) || strings.Contains(body, `"rowCount":0,`) {
				t.Errorf("%s has a card without rows: %s", name, body)
			}
		}
	}
	left(t, client, "data_sources", 1)
	left(t, client, "dashboards", len(kit.Names))

	// Asking again opens the one that is there, and one that was deleted is made again.
	for _, name := range kit.Names {
		if again := ulidOf(t, editor.PostJSON(kitExample, asked(name)).AssertOK().Body); again != first[name] {
			t.Errorf("%s was made twice", name)
		}
	}
	client.WithToken(ana.Token).Delete(dashboards + "/" + first[kit.Cash]).AssertNoContent()
	if again := ulidOf(t, editor.PostJSON(kitExample, asked(kit.Cash)).AssertOK().Body); again == first[kit.Cash] {
		t.Error("the one in the trash was opened")
	}

	// The small business is over the same data, and each organization has its own.
	if made := sampled(t, client, eva, "en"); !made.Data.Created {
		t.Errorf("got %+v", made)
	}
	left(t, client, "data_sources", 1)
	theirs := ulidOf(t, client.WithToken(bia.Token).PostJSON(kitExample, asked(kit.Cash)).AssertOK().Body)
	client.WithToken(eva.Token).Get(dashboards + "/" + theirs).AssertStatus(http.StatusNotFound)
	left(t, client, "data_sources", 2)
}

func TestAnExampleOfAKitNeedsTheConnection(t *testing.T) {
	root := t.TempDir()
	client := tests.New(t, map[string]string{"MD_SQLITE_ROOT": root})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	asked := map[string]any{"kit": kit.Payables, "name": "Payables"}
	change(t, client, "organizations", ana.Organization.ULID, db.Values{"row_security_enforced": true})
	refused(t, client.WithToken(eva.Token).PostJSON(kitExample, asked), http.StatusForbidden, "auth.forbidden")
	if found, _ := filepath.Glob(filepath.Join(root, "samples", "*")); len(found) > 0 {
		t.Errorf("left %v", found)
	}
	change(t, client, "organizations", ana.Organization.ULID, db.Values{"row_security_enforced": false})
	client.WithToken(eva.Token).PostJSON(kitExample, asked).AssertOK()

	source, err := model.Query[models.DataSource]().First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	change(t, client, "data_sources", source.ULID, db.Values{"restricted": true})
	refused(t, client.WithToken(eva.Token).PostJSON(kitExample, asked), http.StatusNotFound, "resource.not_found")
}
