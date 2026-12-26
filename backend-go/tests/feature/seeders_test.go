package feature_test

import (
	"encoding/json/v2"
	"net/http"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/models"
	"app/tests"
)

// entered signs in with the account that the seeders make.
func entered(t *testing.T, client *laraveltest.Client) *laraveltest.Client {
	t.Helper()
	var answer struct{ Data struct{ Token string } }
	body := client.PostJSON("/api/v1/auth/login", map[string]any{"email": "demo@mad-dash.dev", "password": "mad-dash-demo"}).AssertOK().Body
	if err := json.Unmarshal([]byte(body), &answer, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}

	return client.WithToken(answer.Data.Token)
}

func seed(client *laraveltest.Client, name string) {
	client.Command("db:seed " + name).AssertSuccessful()
}

func TestEveryCardOfTheSeededDashboardsHasNumbers(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_SQLITE_ROOT": t.TempDir()})
	seed(client, "showcase")
	member := entered(t, client)
	found, err := model.Query[models.Dashboard]().OrderBy("id").Get(client.Context())
	if err != nil || len(found) != 3 {
		t.Fatal(len(found), err)
	}
	cards := map[string]int{"Sales Demo": 7, "Customer detail": 1, "Visão Executiva": 17}
	for _, board := range found {
		var opened struct {
			Data struct {
				Layout struct{ Items []struct{ Widget string } }
			}
		}
		address := dashboards + "/" + board.ULID
		if err := json.Unmarshal([]byte(member.Get(address+"?mode=published").AssertOK().Body), &opened, json.MatchCaseInsensitiveNames(true)); err != nil {
			t.Fatal(err)
		}
		for _, item := range opened.Data.Layout.Items {
			if item.Widget == "" {
				continue // a text
			}
			cards[board.Name]--
			body := member.Get(rendered(item.Widget, address) + "&mode=published").AssertOK().Body
			for _, wrong := range []string{`"rows":[]`, `"data":[]`, `"error"`, `"warnings":[{`} {
				if strings.Contains(body, wrong) {
					t.Errorf("%s, %s: %s", board.Name, item.Widget, body)
				}
			}
		}
		if cards[board.Name] != 0 {
			t.Errorf("%s is missing %d cards", board.Name, cards[board.Name])
		}
	}

	link, err := model.Query[models.PublicLink]().First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	contains(t, client.Get(public+link.Token).AssertOK().Body, "Visão Executiva")
	home := member.Get("/api/v1/governance/home").AssertOK().Body
	if strings.Count(home, `"name":"Visão Executiva"`) < 2 || !strings.Contains(home, `"verifiedAt":"`) {
		t.Errorf("it is not pinned, starred and verified: %s", home)
	}
}

func TestSeedingAgainLeavesWhatPeopleDid(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_SQLITE_ROOT": t.TempDir()})
	seed(client, "showcase")
	member := entered(t, client)
	for _, table := range []string{"dashboards", "dashboard_versions"} {
		left(t, client, table, 3)
	}
	board, err := model.Query[models.Dashboard]().WhereEq("name", "Sales Demo").First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	member.PatchJSON(dashboards+"/"+board.ULID, map[string]any{"name": "Mine"}).AssertOK()

	seed(client, "showcase")
	seed(client, "demo")
	for table, count := range map[string]int{
		"users": 1, "organizations": 1, "data_sources": 1, "datasets": 3, "widgets": 25, "dashboards": 3, "dashboard_versions": 3,
		"dataset_rollups": 1, "timelines": 1, "timeline_events": 2, "favorites": 1, "pinned_items": 1, "public_links": 1,
	} {
		left(t, client, table, count)
	}
	contains(t, member.Get(dashboards+"/"+board.ULID).AssertOK().Body, `"name":"Mine"`)
}

func TestTheModelOfTheShowcaseIsPrecomputed(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_SQLITE_ROOT": t.TempDir()})
	seed(client, "showcase")
	precomputed(t, client, "Visão Executiva", "Vendas (executivo)", "Receita por país (pré-agregada)")

	client = tests.New(t, map[string]string{"MD_SQLITE_ROOT": t.TempDir(), "MD_MATERIALIZE_ENABLED": "false"})
	seed(client, "showcase")
	left(t, client, "dataset_rollups", 1)
}

// precomputed checks that the model has a copy and a rollup, and that the rollup answers
// the card.
func precomputed(t *testing.T, client *laraveltest.Client, dashboard, dataset, card string) {
	t.Helper()
	member := entered(t, client)
	kept, err := model.Query[models.Dataset]().WhereEq("name", dataset).First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	copied, err := kept.Copy()
	if err != nil || copied.Mode != "table" || copied.Status != "ok" || copied.LastRowCount == nil || *copied.LastRowCount == 0 {
		t.Errorf("the copy: %+v, %v", copied, err)
	}
	contains(t, member.Get("/api/v1/datasets/"+kept.ULID+"/rollups").AssertOK().Body, `"status":"ok"`)
	widget, err := model.Query[models.Widget]().WhereEq("name", card).First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	board, err := model.Query[models.Dashboard]().WhereEq("name", dashboard).First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	contains(t, member.Get(rendered(widget.ULID, dashboards+"/"+board.ULID)+"&mode=published").AssertOK().Body, `"dataSource":"rollup"`)
}

func TestSeedingLeavesADashboardOfTheSameName(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_SQLITE_ROOT": t.TempDir()})
	client.PostJSON("/api/v1/auth/register", map[string]any{
		"name": "Demo", "email": "demo@mad-dash.dev", "password": "mad-dash-demo", "organizationName": "Demo Org",
	}).AssertStatus(http.StatusCreated)
	member := entered(t, client)
	board := ulidOf(t, member.PostJSON(dashboards, map[string]any{"name": "Sales Demo"}).AssertStatus(http.StatusCreated).Body)
	for _, name := range []string{"demo", "showcase", "showcase"} {
		seed(client, name)
	}
	left(t, client, "dashboards", 2)
	member.Delete(dashboards + "/" + board)
	seed(client, "demo")
	left(t, client, "dashboards", 2)

	client = tests.New(t, map[string]string{"MD_SQLITE_ROOT": t.TempDir()})
	seed(client, "showcase")
	if _, err := db.Table("solution_installations").Delete(client.Context()); err != nil {
		t.Fatal(err)
	}
	seed(client, "showcase")
	left(t, client, "dashboards", 3)
}

// The password is public, so the account never enters what somebody else made.
func TestSeedingStaysOutOfTheOtherOrganizations(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_SQLITE_ROOT": t.TempDir()})
	client.PostJSON("/api/v1/auth/register", map[string]any{
		"name": "Ana", "email": "ana@example.com", "password": "a-long-password", "organizationName": "Demo",
	}).AssertStatus(http.StatusCreated)
	seed(client, "demo")
	left(t, client, "organizations", 2)
	left(t, client, "organization_user", 2)
	contains(t, entered(t, client).Get("/api/v1/auth/me").AssertOK().Body, `"Demo Org"`)
}
