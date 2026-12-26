package connectors_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"app/models"
	"app/solutions"
)

// daysBack are the ones from some days ago to others, before the day of the tests.
func daysBack(from, to int) []string {
	var days []string
	for ago := from; ago >= to; ago-- {
		days = append(days, noon.AddDate(0, 0, -ago).Format(time.DateOnly))
	}

	return days
}

func TestTheHealthOfAnAdAccount(t *testing.T) {
	a := open(t, nil)
	busy := true
	connection := network(t, a, "meta_ads", func(w http.ResponseWriter, r *http.Request) {
		insights := strings.HasSuffix(r.URL.Path, "/insights")
		switch {
		case r.URL.Path == "/me/adaccounts":
			fmt.Fprint(w, `{"data": [{"account_id": "10", "name": "Loja", "currency": "BRL", "timezone_name": "America/Sao_Paulo"},
				{"account_id": "11", "name": "Nova", "currency": "BRL", "timezone_name": "America/Sao_Paulo"}]}`)
		case strings.HasPrefix(r.URL.Path, "/act_11/"):
			fmt.Fprint(w, `{"data": []}`)
		case insights && r.FormValue("breakdowns") == "age,gender" && busy:
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error": {"code": 17, "message": "User request limit reached"}}`)
		case insights && r.FormValue("level") == "account":
			daysOf(w, r, `"spend": "100", "impressions": "1000", "clicks": "20", "actions": [{"action_type": "lead", "value": "5"}]`, daysBack(60, 0)...)
		case insights && r.FormValue("level") == "ad":
			daysOf(w, r, `"spend": "10", "impressions": "500", "clicks": "10", "ad_id": "1", "campaign_id": "7", "campaign_name": "Verão <b>", "objective": "OUTCOME_LEADS"`, daysBack(60, 0)...)
		default:
			fmt.Fprint(w, `{"data": []}`)
		}
	})
	both := data[[]models.ConnectorAccountSummary](t, a.as(a.ana).PostJSON(accounts, map[string]any{
		"connection": connection.ULID, "hours": 24, "dataSourceName": "Ads", "accounts": []any{map[string]any{"reference": "10"}, map[string]any{"reference": "11"}},
	}).AssertStatus(http.StatusCreated))
	account := both[0]

	// It is only judged when everything was read.
	if got := states(a.show(account.ULID)); !strings.Contains(got, "performance:done") || strings.Contains(got, "audience:done") || strings.Contains(got, "health:done") || strings.Contains(got, "health_findings:done") {
		t.Fatal(got)
	}
	busy = false
	a.tick(time.Hour)
	for range 3 {
		a.tick(2 * time.Minute)
	}
	if got := states(a.show(account.ULID)); strings.Contains(got, "waiting") || strings.Contains(got, "reading") || strings.Contains(got, "failed") {
		t.Fatal(got)
	}
	shelf := a.shelf(account)
	if got := rows(t, shelf, "SELECT account_id, date, health_score, findings, severe_findings FROM meta_ads_health WHERE account_id = '10'"); got != "10/2026-01-10/75/1/1" {
		t.Error(got)
	}
	// An account with nothing in it has no score, which is not a zero.
	if got := rows(t, shelf, "SELECT count(*), count(health_score) FROM meta_ads_health WHERE account_id = '11'"); got != "1/0" {
		t.Error(got)
	}
	if got := rows(t, shelf, "SELECT finding_code, campaign_id, campaign, points FROM meta_ads_health_findings"); got != "campaign_without_results/7/Verão <b>/25" {
		t.Error(got)
	}

	// The studio says the same as the cards, with the numbers.
	address := accounts + "/" + account.ULID + "/health"
	type answer struct {
		Score    *int    `json:"score"`
		Grade    *string `json:"grade"`
		Until    string  `json:"until"`
		Findings []struct {
			Campaign struct {
				ID string `json:"id"`
			} `json:"campaign"`
			Evidence []struct {
				Value float64 `json:"value"`
				Text  string  `json:"text"`
			} `json:"evidence"`
		} `json:"findings"`
		Checks []struct {
			Code   string `json:"code"`
			Result string `json:"result"`
		} `json:"checks"`
	}
	shown := data[answer](t, a.as(a.eva).Get(address).AssertOK())
	if shown.Score == nil || *shown.Score != 75 || *shown.Grade != "fair" || shown.Until != "2026-01-09" || len(shown.Findings) != 1 || shown.Findings[0].Campaign.ID != "7" {
		t.Fatalf("%+v", shown)
	}
	if numbers := shown.Findings[0].Evidence; numbers[0].Value != 280 || !strings.Contains(numbers[0].Text, "280") || numbers[2].Value != 20 {
		t.Errorf("%+v", numbers)
	}
	results := map[string]string{}
	for _, check := range shown.Checks {
		results[check.Code] = check.Result
	}
	if results["campaign_without_results"] != "found" || results["cost_per_result_rose"] != "passed" || results["sells_less_than_it_spends"] != "few_data" {
		t.Error(results)
	}
	if empty := data[answer](t, a.as(a.eva).Get(accounts+"/"+both[1].ULID+"/health").AssertOK()); empty.Score != nil || empty.Grade != nil || len(empty.Findings) > 0 {
		t.Errorf("%+v", empty)
	}

	refused(t, a.as(a.leo).Get(address), http.StatusForbidden, "auth.forbidden")
	refused(t, a.as(a.bia).Get(address), http.StatusNotFound, "resource.not_found")

	// Another score of the same day takes the place of the first, and another day is another row.
	a.as(a.eva).PostJSON(accounts+"/"+account.ULID+"/sync", nil).AssertOK()
	a.tick(24 * time.Hour)
	if got := rows(t, shelf, "SELECT date FROM meta_ads_health WHERE account_id = '10' ORDER BY date"); got != "2026-01-10 2026-01-11" {
		t.Error(got)
	}

	// The dashboard of the service has the score and what was found.
	made := data[solutions.Opened](t, a.as(a.ana).PostJSON(accounts+"/"+account.ULID+"/dashboard", nil).AssertStatus(http.StatusCreated))
	board := a.as(a.ana).Get("/api/v1/dashboards/" + made.ULID).AssertOK().Body
	found := false
	for _, part := range strings.Split(board, `"widget":"`)[1:] {
		// Only what was found has its numbers in a sentence.
		drawn := a.as(a.ana).Get("/api/v1/widgets/" + part[:26] + "/render").AssertOK().Body
		found = found || strings.Contains(drawn, "Verão") && strings.Contains(drawn, "R$")
	}
	if !found {
		t.Error("no card has what was found")
	}
}

func TestOnlyAnAdAccountHasHealth(t *testing.T) {
	a := open(t, nil)
	a.register(a.ana)
	account := a.add(a.ana, a.connect(a.ana).ULID, nil)[0]
	refused(t, a.as(a.ana).Get(accounts+"/"+account.ULID+"/health"), http.StatusNotFound, "resource.not_found")
}
