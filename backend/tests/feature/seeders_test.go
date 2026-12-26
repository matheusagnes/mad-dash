package feature_test

import (
	"database/sql"
	"encoding/json/v2"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
	seed(client, "enterprise")
	member := entered(t, client)
	found, err := model.Query[models.Dashboard]().OrderBy("id").Get(client.Context())
	if err != nil || len(found) != 6 {
		t.Fatal(len(found), err)
	}
	cards := map[string]int{"Sales Demo": 7, "Customer detail": 1, "Visão Executiva": 17, "Galeria de gráficos": 18, "Recurring Revenue": 27, "Customer Portal": 4}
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

// A card that fails only leaves a warning in the file, which nobody would see here.
func TestEveryCardOfTheSeededDashboardsIsInTheirPages(t *testing.T) {
	settings, seen := printer(t)
	settings["MD_SQLITE_ROOT"] = t.TempDir()
	client := tests.New(t, settings)
	seed(client, "showcase")
	seed(client, "enterprise")
	member := entered(t, client)
	found, err := model.Query[models.Dashboard]().OrderBy("id").Get(client.Context())
	if err != nil || len(found) != 6 {
		t.Fatal(len(found), err)
	}
	for _, board := range found {
		body := member.PostJSON(dashboards+"/"+board.ULID+"/exports", map[string]any{"locale": "en"}).AssertStatus(http.StatusAccepted).Body
		if made := summaryOf(t, body); made.Status != models.ExportReady {
			t.Errorf("%s: %s", board.Name, body)
			continue
		}
		page := seen()
		contains(t, page, `"title":"`+board.Name+`"`)
		for _, wrong := range []string{"This card could not be drawn.", "You do not have access to this card.", "too many points"} {
			if n := strings.Count(page, wrong); n > 0 {
				t.Errorf("%s: %d cards say %q", board.Name, n, wrong)
			}
		}
	}
}

func TestSeedingAgainLeavesWhatPeopleDid(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_SQLITE_ROOT": t.TempDir()})
	seed(client, "showcase")
	member := entered(t, client)
	for _, table := range []string{"dashboards", "dashboard_versions"} {
		left(t, client, table, 4)
	}
	board, err := model.Query[models.Dashboard]().WhereEq("name", "Sales Demo").First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	member.PatchJSON(dashboards+"/"+board.ULID, map[string]any{"name": "Mine"}).AssertOK()

	seed(client, "enterprise")
	member.PatchJSON("/api/v1/organizations/current", map[string]any{"locale": "pt-BR"}).AssertOK()
	for _, name := range []string{"showcase", "demo", "enterprise"} {
		seed(client, name)
	}
	contains(t, member.Get("/api/v1/organizations/current").AssertOK().Body, `"locale":"pt-BR"`)
	for table, count := range map[string]int{
		"users": 1, "organizations": 1, "data_sources": 2, "datasets": 4, "widgets": 74, "dashboards": 6, "dashboard_versions": 6,
		"dataset_rollups": 2, "timelines": 2, "timeline_events": 6, "favorites": 2, "pinned_items": 2, "public_links": 2,
	} {
		left(t, client, table, count)
	}
	contains(t, member.Get(dashboards+"/"+board.ULID).AssertOK().Body, `"name":"Mine"`)
}

func TestTheExamplesEndToday(t *testing.T) {
	root := t.TempDir()
	client := tests.New(t, map[string]string{"MD_SQLITE_ROOT": root})
	client.TravelTo(time.Date(2027, 3, 9, 15, 0, 0, 0, time.UTC))
	seed(client, "demo")
	found, err := filepath.Glob(filepath.Join(root, "demo", "*.sqlite"))
	if err != nil || len(found) != 1 {
		t.Fatal(found, err)
	}
	file, err := sql.Open("sqlite", found[0])
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	var last, first string
	var count int
	if err := file.QueryRow("SELECT max(created_at), min(created_at), count(*) FROM orders").Scan(&last, &first, &count); err != nil {
		t.Fatal(err)
	}
	if last > "2027-03-09" || last < "2027-03-01" || first > "2026-04-05" || count < 800 {
		t.Errorf("%d orders from %s to %s", count, first, last)
	}
}

func TestTheBooksOfTheEnterprise(t *testing.T) {
	root := t.TempDir()
	client := tests.New(t, map[string]string{"MD_SQLITE_ROOT": root})
	seed(client, "enterprise")
	precomputed(t, client, "Recurring Revenue", "Recurring revenue", "ARR by region (model)")
	file, err := sql.Open("sqlite", filepath.Join(root, "demo", "acme.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	for what, statement := range map[string]string{
		"it has 48 months":       "SELECT count(DISTINCT month) = 48 AND max(month) = strftime('%Y-%m', 'now') FROM subscription_months",
		"it is of a company":     "SELECT (SELECT count(*) FROM accounts) > 1000 AND (SELECT count(*) FROM tickets) > 20000",
		"every month adds up":    `SELECT max(abs(total - before - moved)) < 1 FROM (SELECT sum(arr) AS total, coalesce(lag(sum(arr)) OVER (ORDER BY month), 0) AS before, (SELECT sum(arr_delta) FROM arr_movements m WHERE m.month = s.month) AS moved FROM subscription_months s GROUP BY month)`,
		"the portal has its one": "SELECT count(*) = 1 FROM accounts WHERE name = 'Aurora Health Group' AND churned_month IS NULL",
	} {
		var right bool
		if err := file.QueryRow(statement).Scan(&right); err != nil || !right {
			t.Errorf("%s: %v, %v", what, right, err)
		}
	}
}

// The portal is the example of a page inside another product, so it never adds the
// customers up.
func TestThePortalOfTheEnterpriseIsOfOneCustomer(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_SQLITE_ROOT": t.TempDir()})
	seed(client, "enterprise")
	member := entered(t, client)
	portal, err := model.Query[models.Dashboard]().WhereEq("slug", "customer-portal").First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	cards, err := model.Query[models.Widget]().WhereLike("name", "%— portal", false).Get(client.Context())
	if err != nil || len(cards) != 4 {
		t.Fatal(len(cards), err)
	}
	var issued struct{ Data struct{ Token string } }
	body := member.PostJSON(dashboards+"/"+portal.ULID+"/embed-token", map[string]any{"params": map[string]string{"account": "Nobody"}}).
		AssertStatus(http.StatusCreated).Body
	if err := json.Unmarshal([]byte(body), &issued, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}
	visitor := client.WithToken(issued.Data.Token)
	for _, card := range cards {
		shown := member.Get(rendered(card.ULID, dashboards+"/"+portal.ULID)).AssertOK().Body
		nobody := visitor.Get(embed + "/widgets/" + card.ULID + "/render" + bySending("account", "Aurora Health Group")).AssertOK().Body
		if shown == nobody || strings.Contains(card.Spec, "IS NULL") {
			t.Errorf("%s: %s", card.Name, nobody)
		}
		everybody := member.Get(rendered(card.ULID, dashboards+"/"+portal.ULID) + "&filters[account]=")
		if everybody.Status == http.StatusOK && everybody.Body != shown {
			t.Errorf("%s without a customer: %s", card.Name, everybody.Body)
		}
	}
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
	left(t, client, "dashboards", 3)
	member.Delete(dashboards + "/" + board)
	seed(client, "demo")
	left(t, client, "dashboards", 3)

	client = tests.New(t, map[string]string{"MD_SQLITE_ROOT": t.TempDir()})
	seed(client, "showcase")
	seed(client, "enterprise")
	if _, err := db.Table("solution_installations").Delete(client.Context()); err != nil {
		t.Fatal(err)
	}
	seed(client, "showcase")
	seed(client, "enterprise")
	left(t, client, "dashboards", 6)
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
