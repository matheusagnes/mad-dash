package connectors_test

import (
	"database/sql"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go.laravel.com/model"

	"app/engine/connector"
	"app/models"
	"app/permissions"
	"app/ready"
	"app/services"
	"app/solutions"
	"app/tenant"
	"app/tests"
)

// filled makes the tables of a connector, with two accounts, forty days and two groups in each day.
func filled(t *testing.T, path string, tables []connector.Table) map[string]string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	file, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	names := map[string]string{}
	for _, table := range tables {
		names[table.Name] = "of_" + table.Name
		columns, values := []string{"account_id TEXT", "account_name TEXT"}, []string{"a.id", "'Shop ' || a.id"}
		for _, column := range table.Columns {
			kind, value := "TEXT", "'"+column.Name+" ' || g.id"
			switch column.Type {
			case connector.Integer:
				kind, value = "INTEGER", "10 * g.id"
			case connector.Number:
				kind, value = "REAL", "2.5 * g.id"
			case connector.Boolean:
				kind, value = "BOOLEAN", "1"
			case connector.Date, connector.Moment:
				kind, value = "TEXT", "date('2026-01-10', '-' || d.value || ' days')"
			}
			columns, values = append(columns, `"`+column.Name+`" `+kind), append(values, value)
		}
		for _, statement := range []string{
			fmt.Sprintf(`CREATE TABLE "of_%s" (%s)`, table.Name, strings.Join(columns, ", ")),
			fmt.Sprintf(`INSERT INTO "of_%s" SELECT %s FROM (SELECT 1 id UNION SELECT 2) a, (SELECT 1 id UNION SELECT 2) g,
				(WITH RECURSIVE n(value) AS (SELECT 0 UNION ALL SELECT value + 1 FROM n WHERE value < 69) SELECT value FROM n) d`, table.Name, strings.Join(values, ", ")),
		} {
			if _, err := file.Exec(statement); err != nil {
				t.Fatal(statement, err)
			}
		}
	}

	return names
}

func TestEveryServiceHasADashboardThatDraws(t *testing.T) {
	a := open(t, nil)
	ctx := tenant.WithMembership(a.client.Context(), &models.Membership{Organization: &a.ana.Organization, UserID: a.ana.User.ID, Role: models.Owner})
	may, err := permissions.Of(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, service := range connector.All {
		if service == (ads{}) {
			continue
		}
		name := service.Spec().Name
		_, explorer := service.(connector.Explorer)
		if explorer == ready.Has(name) {
			t.Errorf("%s: %v", name, ready.Has(name))
		}
		if explorer {
			continue
		}
		t.Run(name, func(t *testing.T) {
			tables, err := connector.Tables(service, &connector.Account{Options: map[string]any{}})
			if err != nil {
				t.Fatal(err)
			}
			source := models.DataSource{Name: "Accounts", Engine: "sqlite", Mode: "direct", ReadOnly: true, Status: "ok"}
			if err := tenant.Create(ctx, &source); err != nil {
				t.Fatal(err)
			}
			path := services.From(ctx).Databases.AccountsFile(ctx, &source)
			if err := model.Update(ctx, &source, map[string]any{"database": path}); err != nil {
				t.Fatal(err)
			}
			names := filled(t, path, tables)

			// As a file, for another organization, it is a package like any other.
			for _, language := range []string{"en", "pt-BR", "es", "fr"} {
				document, err := ready.Document(name, names, language, "BRL")
				if err != nil {
					t.Fatal(err)
				}
				written, err := json.Marshal(document)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := solutions.Read(ctx, written); err != nil {
					t.Errorf("%s: %v", language, err)
				}
				if empty := regexp.MustCompile(`"(label|name|title)":\s*"\s*"`).FindString(string(written)); empty != "" || strings.Contains(string(written), "%!") {
					t.Errorf("%s: something has no name", language)
				}
			}

			made, err := ready.Make(ctx, may, &source, name, names, "pt-BR", "BRL", []byte("secret"))
			if err != nil {
				t.Fatal(err)
			}
			board := a.as(a.ana).Get("/api/v1/dashboards/" + made.ULID).AssertOK().Body
			cards := regexp.MustCompile(`"widget":\s*"([0-9a-z]{26})"`).FindAllStringSubmatch(board, -1)
			if len(cards) < 6 {
				t.Fatalf("%d cards", len(cards))
			}
			for _, card := range cards {
				drawn := a.as(a.ana).Get("/api/v1/widgets/" + card[1] + "/render")
				if drawn.Status != http.StatusOK || strings.Contains(drawn.Body, `"rows":[]`) {
					t.Errorf("%d %s", drawn.Status, drawn.Body)
				}
			}
			again, err := ready.Make(ctx, may, &source, name, names, "pt-BR", "BRL", []byte("secret"))
			if err != nil || again.ULID != made.ULID {
				t.Error(again, err)
			}
		})
	}
}

// A ratio of a period is of the sums, and a position is weighed. The rows of the two groups would give
// another average: 10 and 20 impressions, at the positions 2.5 and 5.
func TestTheRatiosOfAReadyDashboard(t *testing.T) {
	document, err := ready.Document("google_search_console", map[string]string{"totals": "gsc_totals"}, "en", "")
	if err != nil {
		t.Fatal(err)
	}
	written := string(document.Models[0].Definition)
	for _, wanted := range []string{
		`"expression":"total_clicks / nullif(total_impressions, 0)"`, `"expression":"position * impressions"`,
		`"expression":"total_weighed_position / nullif(total_impressions, 0)"`,
	} {
		if !strings.Contains(written, wanted) {
			t.Errorf("%s is not in %s", wanted, written)
		}
	}
	if strings.Contains(written, "total_position") || strings.Contains(written, "total_click_rate") {
		t.Error("it adds up what cannot be added")
	}
	if len(document.Models) != 1 || len(document.Widgets) != 3 {
		t.Error("a card has no table")
	}
}

func TestAnAccountOfACustomer(t *testing.T) {
	a := open(t, nil)
	carl := tests.Join(t, a.client, "carl@example.com", models.Editor, &a.ana.Organization)
	kilo := data[struct {
		ULID string `json:"ulid"`
	}](t, a.as(a.ana).PostJSON("/api/v1/customers", map[string]any{"name": "Kilo"}).AssertStatus(http.StatusCreated)).ULID
	a.as(a.ana).PutJSON("/api/v1/customers/"+kilo+"/team", map[string]any{"userIds": []string{a.eva.User.ULID}}).AssertOK()
	connection := network(t, a, "meta_ads", func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/me/adaccounts":
			fmt.Fprint(w, `{"data": [{"account_id": "10", "name": "Loja", "currency": "BRL", "timezone_name": "America/Sao_Paulo"},
				{"account_id": "11", "name": "Shop", "currency": "USD", "timezone_name": "America/New_York"}]}`)
		case strings.HasSuffix(r.URL.Path, "/insights") && r.FormValue("level") == "account":
			daysOf(w, r, `"spend": "10.50", "clicks": "7", "impressions": "100"`, "2026-01-09")
		default:
			fmt.Fprint(w, `{"data": []}`)
		}
	})
	wanted := map[string]any{"connection": connection.ULID, "hours": 24, "customerUlid": kilo, "accounts": []any{map[string]any{"reference": "10"}}}
	account := data[[]models.ConnectorAccountSummary](t, a.as(a.ana).PostJSON(accounts, wanted).AssertStatus(http.StatusCreated))[0]
	if account.Customer == nil || account.Customer.Name != "Kilo" || !account.Ready || account.Dashboard != nil {
		t.Fatalf("%+v", account)
	}

	// Who does not work for the customer finds nothing of it, by any name.
	address := accounts + "/" + account.ULID
	for _, person := range []tests.Person{carl, a.leo, a.bia} {
		if body := a.as(person).Get(accounts).AssertOK().Body; strings.Contains(body, "Loja") || strings.Contains(body, "Kilo") {
			t.Error(body)
		}
		a.as(person).Get(address).AssertNotFound()
	}
	refused(t, a.as(carl).PostJSON(address+"/dashboard", nil), http.StatusNotFound, "resource.not_found")
	refused(t, a.as(a.leo).PostJSON(address+"/dashboard", nil), http.StatusForbidden, "auth.forbidden")
	refused(t, a.as(a.bia).PostJSON(address+"/dashboard", nil), http.StatusNotFound, "resource.not_found")

	// Who does makes the dashboard, which is of the customer too.
	made := data[solutions.Opened](t, a.as(a.eva).PostJSON(address+"/dashboard", nil).AssertStatus(http.StatusCreated))
	if again := data[solutions.Opened](t, a.as(a.ana).PostJSON(address+"/dashboard", nil).AssertStatus(http.StatusCreated)); again != made {
		t.Error(again, made)
	}
	if shown := a.show(account.ULID); shown.Dashboard == nil || shown.Dashboard.ULID != made.ULID {
		t.Errorf("%+v", shown.Dashboard)
	}
	a.as(a.eva).Get("/api/v1/dashboards/" + made.ULID).AssertOK()
	a.as(carl).Get("/api/v1/dashboards/" + made.ULID).AssertNotFound()
	for _, list := range []string{"/api/v1/dashboards", "/api/v1/widgets", "/api/v1/datasets", "/api/v1/collections", "/api/v1/search?q=Meta"} {
		if body := a.as(carl).Get(list).Body; strings.Contains(body, "Meta Ads") || strings.Contains(body, "Kilo") {
			t.Errorf("%s has %s", list, body)
		}
	}

	// Another account in the table has to be in the same currency, so that no card adds two.
	other := map[string]any{"connection": connection.ULID, "hours": 24, "dataSourceUlid": account.DataSource.ULID, "accounts": []any{map[string]any{"reference": "11"}}}
	refused(t, a.as(a.ana).PostJSON(accounts, other), http.StatusConflict, "connector.currency")

	// Who may not know of the one that there is does not make another, nor learns its name. The team
	// of a customer knows of everything that is of the customer, so this account is of none.
	free := data[[]models.ConnectorAccountSummary](t, a.as(a.ana).PostJSON(accounts,
		map[string]any{"connection": connection.ULID, "hours": 24, "accounts": []any{map[string]any{"reference": "11"}}}).AssertStatus(http.StatusCreated))[0]
	ofFree := accounts + "/" + free.ULID + "/dashboard"
	kept := data[solutions.Opened](t, a.as(a.ana).PostJSON(ofFree, nil).AssertStatus(http.StatusCreated))
	if again := data[solutions.Opened](t, a.as(carl).PostJSON(ofFree, nil).AssertStatus(http.StatusCreated)); again != kept {
		t.Error(again, kept)
	}
	closed := data[struct {
		ULID string `json:"ulid"`
	}](t, a.as(a.ana).PostJSON("/api/v1/collections", map[string]any{"name": "Closed"}).AssertStatus(http.StatusCreated)).ULID
	a.as(a.ana).PutJSON("/api/v1/collections/"+closed+"/access", map[string]any{"restricted": true, "userIds": []string{}}).AssertOK()
	a.as(a.ana).PatchJSON("/api/v1/dashboards/"+kept.ULID, map[string]any{"collectionUlid": closed}).AssertOK()
	a.as(carl).Get("/api/v1/dashboards/" + kept.ULID).AssertNotFound()
	hidden := a.as(carl).PostJSON(ofFree, nil)
	refused(t, hidden, http.StatusConflict, "connector.dashboard_hidden")
	if strings.Contains(hidden.Body, kept.Name) || strings.Contains(hidden.Body, kept.ULID) {
		t.Error(hidden.Body)
	}

	// One that was deleted is made again.
	a.as(a.ana).Delete("/api/v1/dashboards/" + made.ULID).AssertStatus(http.StatusNoContent)
	if other := data[solutions.Opened](t, a.as(a.eva).PostJSON(address+"/dashboard", nil).AssertStatus(http.StatusCreated)); other.ULID == made.ULID {
		t.Error("it is the one in the trash")
	}
}
