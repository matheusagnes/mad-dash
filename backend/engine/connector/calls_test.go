package connector

import (
	"fmt"
	"net/http"
	"slices"
	"testing"
)

func TestCallRail(t *testing.T) {
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != `Token token="`+secret+`"` {
			w.WriteHeader(http.StatusUnauthorized)

			return
		}
		if r.URL.Path == "/a.json" {
			fmt.Fprint(w, `{"page": 1, "total_pages": 1, "accounts": [{"id": "ACC1", "name": "Loja"}]}`)

			return
		}
		if r.URL.Path != "/a/ACC1/calls.json" || r.FormValue("start_date") != "2026-01-05" || r.FormValue("end_date") != "2026-01-10" {
			t.Error(r.URL)
		}
		// Eleven at night there is another day in UTC.
		id, at := "CAL1", "2026-01-05T23:27:48.119-05:00"
		if r.FormValue("page") == "2" {
			id, at = "CAL2", "2026-01-10T01:00:00.000-05:00"
		}
		fmt.Fprintf(w, `{"page": 1, "total_pages": 2, "calls": [{"id": %q, "start_time": %q, "answered": true, "first_call": false, "duration": 16, "direction": "inbound",
			"customer_name": "Ana", "customer_phone_number": "+1", "source_name": null}]}`, id, at)
	})
	s := f.session(map[string]string{"token": secret})
	s.Bases = map[string]string{callrailAPI: f.URL}
	accounts, err := callrail.Accounts(t.Context(), s)
	if err != nil || len(accounts) != 1 {
		t.Fatal(accounts, err)
	}
	rows, next, err := readTable(t, callrail, s, &accounts[0], "calls", "date", "call_id", "is_answered", "duration_seconds", "source", "campaign")
	equal(t, rows, err, "2026-01-05 CAL1 true 16 <nil> <nil>", "2026-01-10 CAL2 true 16 <nil> <nil>")
	if !slices.Equal(next.Missing, []string{"campaign"}) {
		t.Error(next.Missing)
	}
	tables, _ := callrail.Tables(&accounts[0])
	for _, name := range []string{"customer_name", "customer_phone", "agent_email"} {
		if !tables[0].Column(name).Personal {
			t.Error(name, "is not personal")
		}
	}
	s.Fields["token"] = "old"
	if _, err := callrail.Check(t.Context(), s); !Is(err, Unauthorized) {
		t.Error(err)
	}
}

func TestTwilio(t *testing.T) {
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if user, password, _ := r.BasicAuth(); user != "SK1" || password != secret {
			w.WriteHeader(http.StatusUnauthorized)

			return
		}
		category := r.FormValue("Category")
		switch r.URL.Path {
		case "/2010-04-01/Accounts/AC1/Usage/Records/Today.json":
			fmt.Fprint(w, `{"usage_records": [{"category": "totalprice", "price": "0", "price_unit": "usd"}], "next_page_uri": null}`)
		case "/2010-04-01/Accounts/AC1/Usage/Records/Daily.json":
			next, day := `"/2010-04-01/Accounts/AC1/Usage/Records/Daily.json?Category=`+category+`&Page=1"`, "2026-01-05"
			if r.FormValue("Page") == "1" {
				next, day = "null", "2026-01-06"
			}
			fmt.Fprintf(w, `{"usage_records": [{"category": %q, "count": "3", "price": "0.75", "start_date": %q, "end_date": %[2]q}], "next_page_uri": %s}`, category, day, next)
		default:
			t.Error(r.URL)
		}
	})
	s := f.session(map[string]string{"accountId": "AC1", "keySid": "SK1", "keySecret": secret})
	s.Bases = map[string]string{twilioAPI: f.URL}
	accounts, err := twilio.Accounts(t.Context(), s)
	if err != nil || accounts[0].Currency != "USD" {
		t.Fatal(accounts, err)
	}
	rows, _, err := readTable(t, twilio, s, &accounts[0], "totals", "date", "spend")
	equal(t, rows, err, "2026-01-05 0.75", "2026-01-06 0.75")
	rows, _, err = readTable(t, twilio, s, &accounts[0], "usage", "date", "service", "uses")
	if err != nil || len(rows) != 2*len(twilioUses) || rows[0] != "2026-01-05 calls 3" {
		t.Error(rows, err)
	}
}

func TestAhrefs(t *testing.T) {
	f := withToken(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/management/projects" && r.URL.Path != "/rank-tracker/overview" && (r.FormValue("target") != "loja.example/" || r.Form.Has("project_id")) {
			t.Error(r.Form)
		}
		switch r.URL.Path {
		case "/management/projects":
			fmt.Fprint(w, `{"projects": [{"project_id": "7", "project_name": "Loja", "url": "loja.example/", "mode": "subdomains", "protocol": "both"}]}`)
		case "/site-explorer/metrics-history":
			if r.FormValue("mode") != "subdomains" {
				t.Error(r.Form)
			}
			fmt.Fprint(w, `{"metrics": [{"date": "2026-01-05", "org_traffic": 900, "paid_traffic": 3, "org_cost": 100, "paid_cost": 0}]}`)
		case "/site-explorer/domain-rating-history":
			if r.Form.Has("mode") {
				t.Error(r.Form)
			}
			fmt.Fprint(w, `{"domain_ratings": [{"date": "2026-01-05", "domain_rating": 41.5}]}`)
		case "/rank-tracker/overview":
			fmt.Fprint(w, `{"overviews": [{"keyword": "bolo", "country": "br", "location": "Brazil", "language": "pt", "position": 3, "volume": 1000, "url": "https://loja.example/bolo"},
				{"keyword": "torta", "country": "br", "location": "Brazil", "language": "pt", "position": null, "volume": 10, "url": null}]}`)
		}
	})
	s := f.of(ahrefsAPI)
	s.Fields["token"] = secret
	accounts, err := ahrefs.Accounts(t.Context(), s)
	if err != nil || accounts[0].ID != "7" {
		t.Fatal(accounts, err)
	}
	rows, _, err := readTable(t, ahrefs, s, &accounts[0], "search_traffic", "date", "organic_visits", "paid_visits")
	equal(t, rows, err, "2026-01-05 900 3")
	rows, _, err = readTable(t, ahrefs, s, &accounts[0], "authority", "date", "domain_rating")
	equal(t, rows, err, "2026-01-05 41.5")
	rows, _, err = readTable(t, ahrefs, s, &accounts[0], "keywords", "date", "keyword_id", "ranked", "rank")
	equal(t, rows, err, "2026-01-05 bolo / Brazil / pt 1 3", "2026-01-05 torta / Brazil / pt 0 <nil>")
}

func TestKeywordCom(t *testing.T) {
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != secret {
			w.WriteHeader(http.StatusUnauthorized)

			return
		}
		switch r.URL.EscapedPath() {
		case "/groups/active":
			fmt.Fprint(w, `{"data": [{"type": "group", "id": "Loja Nova", "attributes": {"name": "Loja Nova", "auth": "x"}}]}`)
		case "/groups/Loja%20Nova/keywords/":
			id, rank := "1", 5
			if r.FormValue("page") == "2" {
				id, rank = "2", 0
			}
			fmt.Fprintf(w, `{"data": [{"type": "keyword", "id": %q, "attributes": {"kw": "bolo", "region": "google.com.br", "language": "pt", "grank_int": %d, "ms": 1500, "rankingurl": "https://loja.example/"}}],
				"meta": {"pagination": {"current_page": 1, "total_pages": 2}}}`, id, rank)
		default:
			t.Error(r.URL)
		}
	})
	s := f.session(map[string]string{"token": secret})
	s.Bases = map[string]string{keywordAPI: f.URL}
	accounts, err := keywordCom.Accounts(t.Context(), s)
	if err != nil || accounts[0].Name != "Loja Nova" {
		t.Fatal(accounts, err)
	}
	rows, _, err := readTable(t, keywordCom, s, &accounts[0], "keywords", "date", "keyword_id", "keyword", "ranked", "rank", "search_volume")
	equal(t, rows, err, "2026-01-05 1 bolo 1 5 1500", "2026-01-05 2 bolo 0 <nil> 1500")
}
