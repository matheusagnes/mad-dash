package connector

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// askedOf is the JSON that a service was sent.
type askedOf struct {
	Query, PageToken    string
	Dimensions, Metrics []any
	DateRanges          []struct{ StartDate, EndDate string }
	Offset, Limit       int
	StartDate, EndDate  string
	StartRow, RowLimit  int
	DataState           string
}

// openGoogle has the servers of the documentation of each service in one.
func openGoogle(t *testing.T, answer func(w http.ResponseWriter, r *http.Request, asked *askedOf)) (*fake, *Session) {
	t.Helper()
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access" {
			t.Errorf("%s was asked without the access", r.URL)
		}
		asked := &askedOf{}
		if body, _ := io.ReadAll(r.Body); len(body) > 0 {
			if err := json.Unmarshal(body, asked, json.MatchCaseInsensitiveNames(true)); err != nil {
				t.Errorf("%s: %v", body, err)
			}
		}
		answer(w, r, asked)
	})
	s := f.session(nil)
	s.Token = "access"
	s.Bases = map[string]string{googleAdsAPI: f.URL + "/ads", analyticsAdmin: f.URL + "/admin", analyticsData: f.URL + "/data", searchAPI: f.URL + "/search"}

	return f, s
}

func TestGoogleAds(t *testing.T) {
	refusal := `{"error": {"code": 403, "message": "about %s", "status": "PERMISSION_DENIED", "details": [{"@type": "type.googleapis.com/google.ads.googleads.v26.errors.GoogleAdsFailure",
		"errors": [{"errorCode": {"authorizationError": "%s"}, "message": "no"}]}]}}`
	var last *askedOf
	f, s := openGoogle(t, func(w http.ResponseWriter, r *http.Request, asked *askedOf) {
		last = asked
		login := r.Header.Get("login-customer-id")
		switch r.URL.Path {
		case "/ads:listAccessibleCustomers":
			fmt.Fprint(w, `{"resourceNames": ["customers/900", "customers/111", "customers/555"]}`)
		case "/ads/900/googleAds:search":
			fmt.Fprint(w, `{"results": [{"customerClient": {"id": "900", "descriptiveName": "Agência", "currencyCode": "BRL", "timeZone": "America/Sao_Paulo", "manager": true}},
				{"customerClient": {"id": "111", "descriptiveName": "Loja", "currencyCode": "BRL", "timeZone": "America/Sao_Paulo", "manager": false}}]}`)
		case "/ads/555/googleAds:search":
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprintf(w, refusal, secret, "CUSTOMER_NOT_ENABLED")
		case "/ads/111/googleAds:search":
			switch {
			case strings.Contains(asked.Query, "customer_client"):
				fmt.Fprint(w, `{"results": [{"customerClient": {"id": "111", "descriptiveName": "Loja", "currencyCode": "BRL", "timeZone": "America/Sao_Paulo", "manager": false}}]}`)
			case login != "900":
				t.Errorf("the manager was %q", login)
			case asked.PageToken == "":
				fmt.Fprint(w, `{"results": [{"segments": {"date": "2026-01-05"}, "campaign": {"id": "7", "name": "Natal", "status": "ENABLED"},
					"metrics": {"costMicros": "12340000", "impressions": "1000", "clicks": "40", "conversions": 2.5, "conversionsValue": 250.75}}], "nextPageToken": "p2"}`)
			default:
				fmt.Fprint(w, `{"results": [{"segments": {"date": "2026-01-06"}, "campaign": {"id": "7", "name": "Natal", "status": "ENABLED"},
					"metrics": {"costMicros": "0", "impressions": "10", "clicks": "0", "conversions": 0}}]}`)
			}
		}
	})
	accounts, err := googleAds{}.Accounts(t.Context(), s)
	if err != nil || len(accounts) != 1 || accounts[0].ID != "111" || accounts[0].Details["login"] != "900" || accounts[0].Currency != "BRL" {
		t.Fatal(accounts, err)
	}
	rows, _, err := readTable(t, googleAds{}, s, &accounts[0], "by_campaign", "date", "campaign_id", "campaign", "spend", "clicks", "conversions", "conversion_value")
	if err != nil || !slices.Equal(rows, []string{"2026-01-05 7 Natal 12.34 40 2.5 250.75", "2026-01-06 7 Natal 0 0 0 <nil>"}) {
		t.Errorf("%q %v", rows, err)
	}
	if want := "SELECT segments.date, campaign.id, campaign.name, metrics.cost_micros, metrics.clicks, metrics.conversions, metrics.conversions_value FROM campaign " +
		"WHERE segments.date BETWEEN '2026-01-05' AND '2026-01-10'"; last.Query != want || last.PageToken != "p2" {
		t.Errorf("%+v", last)
	}
	f.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprintf(w, refusal, secret, "CLOUD_PROJECT_NOT_APPROVED_FOR_PRODUCTION")
	})
	if _, err := (googleAds{}).Accounts(t.Context(), s); !Is(err, Forbidden) || err.(*Failure).Reason != "CLOUD_PROJECT_NOT_APPROVED_FOR_PRODUCTION" || strings.Contains(err.Error(), secret) {
		t.Error(err)
	}
}

func TestGoogleAnalytics(t *testing.T) {
	gone := ""
	f, s := openGoogle(t, func(w http.ResponseWriter, r *http.Request, asked *askedOf) {
		if r.URL.Path == "/admin/accountSummaries" {
			if r.FormValue("pageToken") == "" {
				fmt.Fprint(w, `{"accountSummaries": [{"displayName": "Loja", "propertySummaries": [{"property": "properties/321", "displayName": "Site"}]}], "nextPageToken": "x"}`)
			} else {
				fmt.Fprint(w, `{"accountSummaries": [{"displayName": "Vazia"}, {"displayName": "Outra", "propertySummaries": [{"property": "properties/654", "displayName": "Blog"}]}]}`)
			}

			return
		}
		if r.URL.Path != "/data/properties/321:runReport" {
			t.Error(r.URL)
		}
		var values []string
		for _, metric := range asked.Metrics {
			name := Plain(metric.(map[string]any)["name"])
			if name == gone {
				w.WriteHeader(http.StatusBadRequest)
				fmt.Fprint(w, `{"error": {"code": 400, "message": "Field is not a valid metric.", "status": "INVALID_ARGUMENT"}}`)

				return
			}
			values = append(values, fmt.Sprintf(`{"value": "%d"}`, len(name)))
		}
		var rows []string
		for i := asked.Offset; i < 3 && i < asked.Offset+2; i++ {
			dimensions := []string{fmt.Sprintf(`{"value": "2026010%d"}`, i+5)}
			for range max(1, len(asked.Dimensions)) - 1 {
				dimensions = append(dimensions, `{"value": "(not set)"}`)
			}
			rows = append(rows, fmt.Sprintf(`{"dimensionValues": [%s], "metricValues": [%s]}`, strings.Join(dimensions, ","), strings.Join(values, ",")))
		}
		fmt.Fprintf(w, `{"rows": [%s], "rowCount": 3, "metadata": {"currencyCode": "BRL", "timeZone": "America/Sao_Paulo", "subjectToThresholding": true, "dataLossFromOtherRow": %t}}`, strings.Join(rows, ","), asked.Offset > 0)
	})
	accounts, err := analytics{}.Accounts(t.Context(), s)
	if err != nil || len(accounts) != 2 || accounts[0].ID != "321" || accounts[1].Name != "Blog" {
		t.Fatal(accounts, err)
	}
	if err := (analytics{}).Detail(t.Context(), s, &accounts[0]); err != nil || accounts[0].Currency != "BRL" || accounts[0].Timezone != "America/Sao_Paulo" {
		t.Error(accounts[0], err)
	}
	rows, first, err := readTable(t, analytics{}, s, &accounts[0], "channels", "date", "channel", "source", "medium", "campaign", "sessions", "users")
	if err != nil || len(rows) != 2 || rows[0] != "2026-01-05 (not set) (not set) (not set) (not set) 8 10" {
		t.Errorf("%q %v", rows, err)
	}
	// The second page is the one that says that something was grouped.
	if !slices.Contains(first.Notes, Hidden) || !slices.Contains(first.Notes, Grouped) || len(first.Notes) != 2 {
		t.Error(first.Notes)
	}
	gone = "ecommercePurchases"
	before := len(f.asked)
	rows, next, err := readTable(t, analytics{}, s, &accounts[0], "totals", "date", "sessions", "purchases")
	if err != nil || len(rows) != 2 || rows[0] != "2026-01-05 8 <nil>" || !slices.Equal(next.Missing, []string{"purchases"}) || len(f.asked) != before+4 {
		t.Errorf("%q %+v %v", rows, next, err)
	}
}

// A report with more rows than fit in an answer goes on from where it was.
func TestPagesInTheBodyOfAQuestion(t *testing.T) {
	var offsets []int
	_, s := openGoogle(t, func(w http.ResponseWriter, r *http.Request, asked *askedOf) {
		offsets = append(offsets, asked.Offset)
		fmt.Fprintf(w, `{"rows": [%s]}`, strings.Join(slices.Repeat([]string{`{"v": 1}`}, min(2, 5-asked.Offset)), ","))
	})
	question := map[string]any{"name": "x"}
	count := 0
	_, err := s.Each(t.Context(), &Call{URL: s.Bases[analyticsData], JSON: question, Sign: s.Bearer}, "rows", Paging{Kind: ByOffset, Param: "offset", SizeParam: "limit", Size: 2}, "",
		func(_ any, records []any) (bool, error) { count += len(records); return true, nil })
	if err != nil || count != 5 || !slices.Equal(offsets, []int{0, 2, 4}) || len(question) != 1 {
		t.Error(err, count, offsets, question)
	}
}

func TestGoogleSearchConsole(t *testing.T) {
	var last *askedOf
	f, s := openGoogle(t, func(w http.ResponseWriter, r *http.Request, asked *askedOf) {
		if r.URL.Path == "/search/sites" {
			fmt.Fprint(w, `{"siteEntry": [{"siteUrl": "https://loja.example/", "permissionLevel": "siteOwner"}, {"siteUrl": "sc-domain:loja.example", "permissionLevel": "siteFullUser"},
				{"siteUrl": "https://other.example/", "permissionLevel": "siteUnverifiedUser"}]}`)

			return
		}
		last = asked
		if r.URL.EscapedPath() != "/search/sites/https%3A%2F%2Floja.example%2F/searchAnalytics/query" {
			t.Error(r.URL.EscapedPath())
		}
		fmt.Fprint(w, `{"rows": [{"keys": ["2026-01-05", "<img src=x onerror=alert(1)>"], "clicks": 3, "impressions": 40, "ctr": 0.075, "position": 4.2}], "responseAggregationType": "byProperty"}`)
	})
	accounts, err := searchConsole{}.Accounts(t.Context(), s)
	if err != nil || len(accounts) != 2 || accounts[1].Name != "loja.example" {
		t.Fatal(accounts, err)
	}
	rows, _, err := readTable(t, searchConsole{}, s, &accounts[0], "queries", "date", "query", "clicks", "click_rate", "position")
	if err != nil || !slices.Equal(rows, []string{"2026-01-05 <img src=x onerror=alert(1)> 3 0.075 4.2"}) || last.StartDate != "2026-01-05" || last.EndDate != "2026-01-10" || last.RowLimit != 25000 {
		t.Errorf("%q %v %+v", rows, err, last)
	}
	// A site without any search has no list at all.
	f.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"responseAggregationType": "byProperty"}`)
	})
	if rows, _, err := readTable(t, searchConsole{}, s, &accounts[0], "totals", "date", "clicks"); err != nil || len(rows) != 0 {
		t.Errorf("%q %v", rows, err)
	}
}

func TestAPermissionThatThePersonLeftOut(t *testing.T) {
	scope := "https://www.googleapis.com/auth/adwords"
	granted := "openid https://www.googleapis.com/auth/userinfo.email"
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"access_token": "a", "refresh_token": "r", "expires_in": 3599, "scope": "%s"}`, granted)
	})
	s, login := f.session(nil), googleAds{}.Spec().Auth.OAuth
	s.Bases = map[string]string{login.Token: f.URL}
	finish := func() (*Tokens, error) {
		return login.Finish(t.Context(), s, &App{ClientID: "1", ClientSecret: "2"}, "https://bi.example/connectors/callback", "code", "verifier", time.Now())
	}
	if _, err := finish(); !Is(err, Forbidden) || err.(*Failure).Reason != "scope" {
		t.Error(err)
	}
	granted += " " + scope
	if tokens, err := finish(); err != nil || tokens.Refresh != "r" {
		t.Error(tokens, err)
	}
}
