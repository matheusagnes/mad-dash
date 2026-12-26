package connector

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

func TestKwaiAds(t *testing.T) {
	status := 200
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login" {
			if r.Method != http.MethodPost || r.FormValue("refresh_token") != "first" || r.FormValue("client_secret") != "s3cret" {
				t.Error(r.Form)
			}
			fmt.Fprintf(w, `{"access_token": %q, "token_type": "bearer", "refresh_token": "second", "expires_in": 3599, "scope": "ad_mapi_report"}`, secret)

			return
		}
		if r.Header.Get("Access-Token") != secret {
			t.Error(r.Header)
		}
		if status != 200 {
			fmt.Fprintf(w, `{"status": %d, "message": "Token is inValid"}`, status)

			return
		}
		asked := body(t, r)
		if asked["pageNo"] != 1.0 {
			t.Error(asked)
		}
		switch r.URL.Path {
		case "/crmAccountQueryByAgentOrCorp":
			if asked["corpId"] != 459.0 || asked["agentId"] != nil {
				t.Error(asked)
			}
			fmt.Fprint(w, `{"status": 200, "data": {"total": 1, "data": [{"accountId": 60120001, "accountName": "", "legalEntityName": "Loja", "currency": "BRL"}]}}`)
		case "/dspCampaignEffectQuery":
			// The days are the ones of the zone, as in the example of the documentation.
			if asked["accountId"] != 60120001.0 || asked["timeZoneIana"] != "UTC-3" || asked["dataBeginTime"] != 1767582000000.0 || asked["dataEndTime"] != 1768100399999.0 {
				t.Error(asked)
			}
			fmt.Fprint(w, `{"status": 200, "data": {"total": 1, "data": [{"time": 1767582000000, "accountId": 60120001, "campaignId": 13142794851, "campaignName": "Natal",
				"cost": 12500000, "exposure": 100, "click": 10, "action": 1, "play3s": 7, "playFinished": 2, "registration": 0, "addToCart": 0, "activation": 5, "pageView": 0}]}}`)
		default:
			t.Error(r.URL)
		}
	})
	s := f.session(map[string]string{"clientId": "c1", "clientSecret": "s3cret", "refreshToken": "first", "corpId": "459", "agentId": "7"})
	s.Bases = map[string]string{kwaiLogin: f.URL + "/login", kwaiAPI: f.URL}
	s.Lock(kwaiAds.Spec())
	tokens, err := kwaiAds.Spec().Auth.Enter(t.Context(), s, time.Now())
	if err != nil || tokens.Kept["refreshToken"] != "second" {
		t.Fatal(tokens, err)
	}
	s.Token = tokens.Access
	accounts, err := kwaiAds.Accounts(t.Context(), s)
	if err != nil || len(accounts) != 1 || accounts[0].Name != "Loja" {
		t.Fatal(accounts, err)
	}
	rows, _, err := readTable(t, kwaiAds, s, &accounts[0], "by_campaign", "date", "campaign_id", "campaign", "spend", "impressions", "video_views", "installs")
	equal(t, rows, err, "2026-01-05 13142794851 Natal 12.5 100 7 5")
	for theirs, ours := range map[int]string{401: Unauthorized, 412: Forbidden, 500: Unavailable, 400: Rejected} {
		status = theirs
		if _, err := kwaiAds.Accounts(t.Context(), s); !Is(err, ours) {
			t.Error(theirs, err)
		}
	}
	if _, err := s.Ask(t.Context(), &Call{URL: f.URL + "/dspCampaignUpdatePerformance", JSON: map[string]any{}}); !Is(err, Refused) {
		t.Error(err)
	}
}
