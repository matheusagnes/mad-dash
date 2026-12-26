package connector

import (
	"fmt"
	"net/http"
	"testing"
)

func TestBusinessProfile(t *testing.T) {
	f := withToken(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/accounts":
			if r.FormValue("pageToken") == "" {
				fmt.Fprint(w, `{"accounts": [{"name": "accounts/1"}], "nextPageToken": "p2"}`)
			} else {
				fmt.Fprint(w, `{"accounts": [{"name": "accounts/2"}]}`)
			}
		case "/accounts/1/locations", "/accounts/2/locations":
			fmt.Fprint(w, `{"locations": [{"name": "locations/8", "title": "Padaria", "storefrontAddress": {"locality": "Recife"}}]}`)
		case "/locations/8:fetchMultiDailyMetricsTimeSeries":
			if r.FormValue("dailyRange.end_date.day") != "10" || len(r.Form["dailyMetrics"]) != 2 {
				t.Error(r.Form)
			}
			fmt.Fprint(w, `{"multiDailyMetricTimeSeries": [{"dailyMetricTimeSeries": [
				{"dailyMetric": "WEBSITE_CLICKS", "timeSeries": {"datedValues": [{"date": {"year": 2026, "month": 1, "day": 5}, "value": "12"}, {"date": {"year": 2026, "month": 1, "day": 6}}]}},
				{"dailyMetric": "CALL_CLICKS", "timeSeries": {"datedValues": [{"date": {"year": 2026, "month": 1, "day": 5}, "value": "3"}]}}]}]}`)
		default:
			t.Error(r.URL)
		}
	})
	s := f.of(profileAccounts, profileLocations, profileNumbers)
	places, err := businessProfile{}.Accounts(t.Context(), s)
	if err != nil || len(places) != 1 || places[0].Name != "Padaria (Recife)" {
		t.Fatal(places, err)
	}
	rows, _, err := readTable(t, businessProfile{}, s, &places[0], "days", "date", "website_clicks", "call_clicks")
	equal(t, rows, err, "2026-01-05 12 3", "2026-01-06 0 <nil>")
}
