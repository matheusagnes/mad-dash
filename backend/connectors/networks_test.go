package connectors_test

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"app/models"
	"app/services"
)

// graph is the address of the API of Meta. The rest of the answers are in engine/connector.
const graph = "https://graph.facebook.com/v27.0"

// network connects Ana to one of the services of Meta, which is a server of the test.
func network(t *testing.T, a *agency, name string, answer http.HandlerFunc) models.ConnectorConnectionSummary {
	t.Helper()
	server := start(t)
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/access_token":
			fmt.Fprint(w, `{"access_token": "m3ta-t0ken", "token_type": "bearer", "expires_in": 5183944}`)
		case "/me":
			fmt.Fprint(w, `{"id": "77", "name": "Ana"}`)
		case "/me/permissions":
			var granted []string
			for _, scope := range strings.Fields("ads_read pages_show_list pages_read_engagement read_insights instagram_basic instagram_manage_insights") {
				granted = append(granted, fmt.Sprintf(`{"permission": %q, "status": "granted"}`, scope))
			}
			fmt.Fprintf(w, `{"data": [%s]}`, strings.Join(granted, ","))
		default:
			answer(w, r)
		}
	})
	in := services.From(a.client.Context()).Accounts
	// A year of days is more than fits in a minute, so the wait has to move the clock.
	in.Sleep = func(_ context.Context, d time.Duration) error { a.client.Travel(d); return nil }
	in.Bases = map[string]string{graph: server.URL, graph + "/oauth/access_token": server.URL + "/oauth/access_token"}
	a.as(a.ana).PutJSON(base+"/apps/meta", map[string]any{"clientId": "1", "clientSecret": appSecret}).AssertOK()
	address, err := url.Parse(data[struct {
		URL string `json:"url"`
	}](t, a.as(a.ana).PostJSON(base+"/logins", map[string]any{"connector": name}).AssertOK()).URL)
	if err != nil || address.Host != "www.facebook.com" {
		t.Fatal(address, err)
	}
	connection := data[models.ConnectorConnectionSummary](t, a.finish(a.ana, address.Query().Get("state")).AssertOK())
	if connection.Status != "active" {
		t.Fatalf("%+v", connection)
	}

	return connection
}

// daysOf answers with the same numbers for each of the days that were asked for.
func daysOf(w http.ResponseWriter, r *http.Request, numbers string, days ...string) {
	var period struct {
		Since string `json:"since"`
		Until string `json:"until"`
	}
	_ = json.Unmarshal([]byte(r.FormValue("time_range")), &period)
	var rows []string
	for _, day := range days {
		if day >= period.Since && day <= period.Until {
			rows = append(rows, fmt.Sprintf(`{"date_start": %q, %s}`, day, numbers))
		}
	}
	fmt.Fprintf(w, `{"data": [%s]}`, strings.Join(rows, ","))
}

func TestAdsOfTwoCurrenciesAndADayThatIsNotOver(t *testing.T) {
	a := open(t, nil)
	windows := ""
	connection := network(t, a, "meta_ads", func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/me/adaccounts":
			fmt.Fprint(w, `{"data": [{"account_id": "10", "name": "Loja", "currency": "BRL", "timezone_name": "America/Sao_Paulo"},
				{"account_id": "11", "name": "Shop", "currency": "USD", "timezone_name": "America/New_York"}]}`)
		case strings.HasSuffix(r.URL.Path, "/insights") && r.FormValue("level") == "account":
			windows = r.FormValue("action_attribution_windows")
			daysOf(w, r, `"spend": "10.50", "actions": [{"action_type": "lead", "value": "3", "1d_click": "1"}]`, "2026-01-09", "2026-01-10")
		default:
			fmt.Fprint(w, `{"data": []}`)
		}
	})
	wanted := func(references ...string) map[string]any {
		var list []any
		for _, one := range references {
			list = append(list, map[string]any{"reference": one, "options": map[string]any{"attribution": "account"}})
		}

		return map[string]any{"connection": connection.ULID, "hours": 24, "dataSourceName": "Clients", "accounts": list}
	}
	refused(t, a.as(a.ana).PostJSON(accounts, wanted("10", "11")), 409, "connector.currency")
	wrong := wanted("10")
	wrong["accounts"].([]any)[0].(map[string]any)["options"] = map[string]any{"attribution": "forever"}
	refused(t, a.as(a.ana).PostJSON(accounts, wrong), 422, "validation.failed")

	account := data[[]models.ConnectorAccountSummary](t, a.as(a.ana).PostJSON(accounts, wanted("10")).AssertStatus(http.StatusCreated))[0]
	if got := rows(t, a.shelf(account), "SELECT date, spend, leads, is_complete FROM meta_ads_totals ORDER BY date"); got != "2026-01-09/10.5/3/true 2026-01-10/10.5/3/false" &&
		got != "2026-01-09/10.5/3/1 2026-01-10/10.5/3/0" {
		t.Error(got)
	}
	if shown := a.show(account.ULID); shown.Titles["totals"] == "" || *shown.Currency != "BRL" {
		t.Errorf("%+v", shown)
	}
	later := wanted("11")
	delete(later, "dataSourceName")
	later["dataSourceUlid"] = account.DataSource.ULID
	refused(t, a.as(a.ana).PostJSON(accounts, later), 409, "connector.currency")

	// To count in another way reads all of it again.
	a.as(a.ana).PatchJSON(accounts+"/"+account.ULID, map[string]any{"options": map[string]any{"attribution": "1d_click"}}).AssertOK()
	if got := rows(t, a.shelf(account), "SELECT sum(leads) FROM meta_ads_totals"); got != "2" || windows != `["1d_click"]` {
		t.Error(got, windows)
	}
}

// The people of two days are not the ones of the two together, so no number made by itself says that.
func TestPeopleOfTwoDaysAreNotAddedUp(t *testing.T) {
	a := open(t, nil)
	connection := network(t, a, "meta_ads", func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/me/adaccounts":
			fmt.Fprint(w, `{"data": [{"account_id": "10", "name": "Loja", "currency": "BRL", "timezone_name": "America/Sao_Paulo"}]}`)
		case strings.HasSuffix(r.URL.Path, "/insights") && r.FormValue("level") == "account":
			daysOf(w, r, `"spend": "10.50", "reach": "100", "frequency": "1.2"`, "2026-01-09")
		default:
			fmt.Fprint(w, `{"data": []}`)
		}
	})
	account := data[[]models.ConnectorAccountSummary](t, a.as(a.ana).PostJSON(accounts, map[string]any{
		"connection": connection.ULID, "hours": 24, "dataSourceName": "Clients",
		"accounts": []any{map[string]any{"reference": "10", "options": map[string]any{"attribution": "account"}}},
	}).AssertStatus(http.StatusCreated))[0]
	table := map[string]any{"datasource": account.DataSource.ULID, "table": "meta_ads_totals"}

	made := data[struct {
		Definition struct {
			Fields []struct {
				Name        string `json:"name"`
				Description string `json:"description"`
			} `json:"fields"`
			Metrics []struct {
				Agg   string `json:"agg"`
				Field string `json:"field"`
			} `json:"metrics"`
		} `json:"definition"`
	}](t, a.as(a.ana).PostJSON("/api/v1/browse/models", table).AssertStatus(http.StatusCreated)).Definition
	added := map[string]bool{}
	for _, metric := range made.Metrics {
		added[metric.Field] = true
	}
	if !added["spend"] || added["reach"] || added["frequency"] {
		t.Errorf("%+v", made.Metrics)
	}
	for _, field := range made.Fields {
		if (field.Name == "reach" || field.Name == "frequency") && field.Description == "" {
			t.Errorf("%s does not say why", field.Name)
		}
	}

	// Looking at the table has the highest and the lowest day, and no sum.
	ask := func(metric string) map[string]any {
		return map[string]any{
			"dataSourceUlid": account.DataSource.ULID, "table": "meta_ads_totals", "kind": "model",
			"spec": map[string]any{"query": map[string]any{"metrics": []string{metric}, "dimensions": []any{}}, "display": map[string]any{"type": "table"}},
		}
	}
	a.as(a.ana).PostJSON("/api/v1/widgets/preview", ask("max_reach")).AssertOK()
	a.as(a.ana).PostJSON("/api/v1/widgets/preview", ask("sum_spend")).AssertOK()
	a.as(a.ana).PostJSON("/api/v1/widgets/preview", ask("sum_reach")).AssertStatus(http.StatusUnprocessableEntity)
	a.as(a.ana).PostJSON("/api/v1/widgets/preview", ask("avg_frequency")).AssertStatus(http.StatusUnprocessableEntity)

	kit := map[string]any{"kit": "sales", "name": "Reach", "mapping": map[string]any{"date": "date", "value": "reach"}}
	kit["datasource"], kit["table"] = account.DataSource.ULID, "meta_ads_totals"
	refused(t, a.as(a.ana).PostJSON("/api/v1/browse/business-kits/preview", kit), 422, "validation.failed")
}

// The network forgets a story after a day.
func TestAStoryThatIsGoneStaysHere(t *testing.T) {
	a := open(t, nil)
	stories := `{"id": "s1", "media_product_type": "STORY", "timestamp": "2026-01-10T12:00:00+0000"}, {"id": "s2", "media_product_type": "STORY", "timestamp": "2026-01-10T13:00:00+0000"}`
	connection := network(t, a, "instagram", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/me/accounts":
			fmt.Fprint(w, `{"data": [{"instagram_business_account": {"id": "9", "username": "padaria"}}]}`)
		case "/9":
			fmt.Fprint(w, `{"followers_count": 1200, "follows_count": 80, "media_count": 45}`)
		case "/9/stories":
			fmt.Fprintf(w, `{"data": [%s]}`, stories)
		case "/s1/insights", "/s2/insights", "/s3/insights":
			fmt.Fprint(w, `{"data": [{"name": "views", "values": [{"value": 31}]}]}`)
		default:
			fmt.Fprint(w, `{"data": []}`)
		}
	})
	account := a.add(a.ana, connection.ULID, map[string]any{"accounts": []any{map[string]any{"reference": "9"}}})[0]
	// Eight days later all of the table is read again, and what is not at the network any more is not deleted.
	stories = `{"id": "s3", "media_product_type": "STORY", "timestamp": "2026-01-18T12:00:00+0000"}`
	a.tick(8 * 24 * time.Hour)
	if got := rows(t, a.shelf(account), "SELECT post_id, views FROM instagram_stories ORDER BY post_id"); got != "s1/31 s2/31 s3/31" {
		t.Error(got)
	}
	if got := rows(t, a.shelf(account), "SELECT date, followers FROM instagram_followers ORDER BY date"); got != "2026-01-10/1200 2026-01-18/1200" {
		t.Error(got)
	}
}
