package connector

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

func TestRepediu(t *testing.T) {
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/od/v2/oauth/token" {
			if sent := body(t, r); sent["grant_type"] != "client_credentials" || sent["client_secret"] != "s3cret" {
				w.WriteHeader(http.StatusUnauthorized)
				fmt.Fprint(w, `{"code": "UNAUTHORIZED"}`)

				return
			}
			fmt.Fprintf(w, `{"access_token": %q, "token_type": "Bearer", "expires_in": 3600}`, secret)

			return
		}
		if r.Header.Get("Authorization") != "Bearer "+secret {
			w.WriteHeader(http.StatusUnauthorized)

			return
		}
		switch r.URL.Path {
		case "/od/v2/merchants":
			fmt.Fprint(w, `{"merchants": [{"id": "m1", "name": "Pastelaria", "status": "OPEN"}], "pagination": {"page": 1, "pageSize": 200, "total": 1}}`)
		case "/v1/stores/m1/campaigns":
			fmt.Fprint(w, `{"items": [{"campaignId": 12, "name": "Volte a pedir!"}], "nextCursor": null}`)
		case "/v1/stores/m1/campaign-stats":
			if r.FormValue("from") != "2026-01-05" || r.FormValue("to") != "2026-01-10" {
				t.Error(r.Form)
			}
			fmt.Fprint(w, `{"items": [{"campaignId": 12, "date": "2026-01-05", "sent": 430, "delivered": 415, "read": 288, "clicked": null, "unsubscribed": 2, "totalCost": 150.5}]}`)
		case "/v1/stores/m1/conversions":
			next, id := `"c2"`, 1
			if r.FormValue("cursor") == "c2" {
				next, id = "null", 2
			}
			fmt.Fprintf(w, `{"items": [{"conversionId": %d, "saleId": 9, "convertedAt": "2026-01-06T23:30:00", "amount": 75.9, "isReactivation": true, "campaignId": null}], "nextCursor": %s}`, id, next)
		default:
			t.Error(r.URL)
		}
	})
	s := f.session(map[string]string{"clientId": "c1", "clientSecret": "s3cret"})
	s.Bases = map[string]string{repediuAPI: f.URL, repediuAPI + "/od/v2/oauth/token": f.URL + "/od/v2/oauth/token"}
	tokens, err := repediu.Spec().Auth.Enter(t.Context(), s, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	s.Token = tokens.Access
	stores, err := repediu.Accounts(t.Context(), s)
	if err != nil || len(stores) != 1 {
		t.Fatal(stores, err)
	}
	rows, _, err := readTable(t, repediu, s, &stores[0], "by_campaign", "date", "campaign", "messages", "clicks", "spend")
	equal(t, rows, err, "2026-01-05 Volte a pedir! 430 <nil> 150.5")
	rows, _, err = readTable(t, repediu, s, &stores[0], "conversions_list", "date", "conversion_id", "amount", "is_recovered", "campaign")
	equal(t, rows, err, "2026-01-06 1 75.9 true <nil>", "2026-01-06 2 75.9 true <nil>")
	s.Fields["clientSecret"] = "old"
	if _, err := repediu.Spec().Auth.Enter(t.Context(), s, time.Now()); !Is(err, Unauthorized) {
		t.Error(err)
	}
}
