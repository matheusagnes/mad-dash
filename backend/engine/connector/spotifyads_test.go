package connector

import (
	"fmt"
	"net/http"
	"slices"
	"testing"
)

func TestSpotifyAds(t *testing.T) {
	f := withToken(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/businesses":
			fmt.Fprint(w, `{"businesses": [{"id": "b1", "name": "Loja"}]}`)
		case "/businesses/b1/ad_accounts":
			fmt.Fprint(w, `{"ad_accounts": [{"id": "a1", "name": "Loja BR", "currency_code": "BRL"}]}`)
		case "/ad_accounts/a1/aggregate_reports":
			if !slices.Equal(r.Form["fields"], []string{"SPEND", "CLICKS", "PURCHASES"}) || r.FormValue("report_end") != "2026-01-10T00:00:00Z" {
				t.Error(r.Form)
			}
			next, day := `"more"`, 5
			if r.FormValue("continuation_token") == "more" {
				next, day = "null", 6
			}
			fmt.Fprintf(w, `{"continuation_token": %s, "rows": [{"entity_type": "CAMPAIGN", "entity_id": "c1", "entity_name": "Natal", "entity_status": "ACTIVE",
				"start_time": "2026-01-0%dT00:00:00Z", "stats": [{"field_type": "CLICKS", "field_value": 9}, {"field_type": "SPEND", "field_value": 17.482913}, {"field_type": "PURCHASES", "field_value": -5}]}]}`, next, day)
		default:
			t.Error(r.URL)
		}
	})
	s := f.of(spotifyAdsAPI)
	accounts, err := spotifyAds.Accounts(t.Context(), s)
	if err != nil || len(accounts) != 1 || accounts[0].Currency != "BRL" {
		t.Fatal(accounts, err)
	}
	rows, _, err := readTable(t, spotifyAds, s, &accounts[0], "by_campaign", "date", "campaign_id", "campaign", "spend", "clicks", "purchases")
	equal(t, rows, err, "2026-01-05 c1 Natal 17.482913 9 <nil>", "2026-01-06 c1 Natal 17.482913 9 <nil>")
}
