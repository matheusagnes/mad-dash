package connector

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

func TestIFood(t *testing.T) {
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login" {
			if r.FormValue("grantType") != "client_credentials" || r.FormValue("clientSecret") != "s3cret" {
				w.WriteHeader(http.StatusUnauthorized)
				fmt.Fprint(w, `{"error": {"code": "Unauthorized", "message": "Bad credentials"}}`)

				return
			}
			fmt.Fprintf(w, `{"accessToken": %q, "type": "bearer", "expiresIn": 21600}`, secret)

			return
		}
		if r.Header.Get("Authorization") != "Bearer "+secret {
			w.WriteHeader(http.StatusUnauthorized)

			return
		}
		switch r.URL.Path {
		case "/merchant/merchants":
			fmt.Fprint(w, `[{"id": "m1", "name": "Pastelaria", "corporateName": "Pastelaria LTDA"}]`)
		case "/financial/merchants/m1/sales":
			if r.FormValue("beginSalesDate") != "2026-01-05" || r.FormValue("endSalesDate") != "2026-01-10" {
				t.Error(r.Form)
			}
			switch r.FormValue("page") {
			case "": // the first page is called 0 in one place of the documentation, and 1 in another
				fmt.Fprint(w, `[{"page": 1, "size": 1, "sales": [{"id": "o1", "shortId": "7114", "createdAt": "2026-01-06T01:28:45.876Z", "salesChannel": "IFOOD", "currentStatus": "CONCLUDED",
					"saleGrossValue": {"bag": 21, "deliveryFee": 5, "serviceFee": 0.99}, "payments": {"methods": [{"method": "PIX", "value": 26.99}]}, "billingSummary": {"saleBalance": 18.5}}], "total": 2, "pageCount": 2}]`)
			case "2":
				fmt.Fprint(w, `[{"page": 2, "size": 1, "sales": [{"id": "o2", "shortId": "7115", "createdAt": "2026-01-06T12:00:00Z", "salesChannel": "IFOOD", "currentStatus": "CANCELLED",
					"saleGrossValue": {"bag": 10, "deliveryFee": 0, "serviceFee": 0}, "payments": {"methods": []}, "billingSummary": {"saleBalance": 0}}], "total": 2, "pageCount": 2}]`)
			default:
				t.Error(r.Form)
			}
		case "/financial/merchants/m1/financial-events":
			fmt.Fprint(w, `{"page": 1, "size": 100, "hasNextPage": false, "financialEvents": [{"id": "e1", "name": "ORDER_COMMISSION", "description": "FULLSERVICE_COMMISSION", "trigger": "SALE_CONCLUDED",
				"dateTime": "2026-01-09T07:00:00Z", "reference": {"type": "ORDER", "id": "o1"}, "hasTransferImpact": true, "amount": {"value": "-4.8"}, "settlement": {"expectedDate": "2026-02-04"}}]}`)
		case "/financial/merchants/m1/settlements":
			fmt.Fprint(w, `{"balance": 90, "settlements": [{"startDateCalculation": "2025-12-29", "endDateCalculation": "2026-01-04", "closingItems": [
				{"id": "s1", "type": "REPASSE", "amount": 100, "status": "SUCCEED", "paymentDate": "2026-01-07"}, {"id": "s2", "type": "BOLETO", "amount": -10, "status": "SUCCEED", "paymentDate": "2026-01-07"}]}]}`)
		case "/analytics/merchants/m1/orders/kpis":
			asked := body(t, r)
			if day := asked["filter"].(map[string]any)["referenceDate"].(map[string]any); day["gte"] != "2026-01-05 00:00:00" || day["lte"] != "2026-01-05 23:59:59" || asked["page"] != 1.0 {
				t.Error(asked)
			}
			fmt.Fprint(w, `{"currentPage": 1, "data": [{"gmv": {"sum": 450.5}, "groupByKey": {"count": 15, "value": {"salesChannel": "IFOOD"}}}], "size": 100, "totalItems": 1, "totalPages": 1}`)
		default:
			t.Error(r.URL)
		}
	})
	s := f.session(map[string]string{"clientId": "c1", "clientSecret": "s3cret"})
	s.Bases = map[string]string{ifoodLogin: f.URL + "/login", ifoodMerchants: f.URL + "/merchant", ifoodMoney: f.URL + "/financial", ifoodNumbers: f.URL + "/analytics"}
	s.Lock(ifood.Spec())
	now := time.Now()
	tokens, err := ifood.Spec().Auth.Enter(t.Context(), s, now)
	if err != nil || !tokens.Until.Equal(now.Add(6*time.Hour)) {
		t.Fatal(tokens, err)
	}
	s.Token = tokens.Access
	stores, err := ifood.Accounts(t.Context(), s)
	if err != nil || len(stores) != 1 {
		t.Fatal(stores, err)
	}
	rows, _, err := readTable(t, ifood, s, &stores[0], "orders", "date", "order_id", "is_concluded", "payment_method", "total", "net")
	equal(t, rows, err, "2026-01-05 o1 true PIX 26.99 18.5", "2026-01-06 o2 false <nil> 10 0")
	rows, _, err = readTable(t, ifood, s, &stores[0], "charges", "date", "charge", "order_id", "amount", "is_in_payout", "payout_on")
	equal(t, rows, err, "2026-01-09 ORDER_COMMISSION o1 -4.8 true 2026-02-04")
	rows, _, err = readTable(t, ifood, s, &stores[0], "payouts", "date", "payout_id", "is_payout", "amount", "from_day")
	equal(t, rows, err, "2026-01-07 s1 true 100 2025-12-29", "2026-01-07 s2 false -10 2025-12-29")
	rows, _, err = readTable(t, ifood, s, &stores[0], "by_channel", "date", "channel", "orders", "revenue")
	equal(t, rows, err, "2026-01-05 IFOOD 15 450.5")
	s.Fields["clientSecret"] = "old"
	if _, err := ifood.Spec().Auth.Enter(t.Context(), s, now); !Is(err, Unauthorized) {
		t.Error(err)
	}
}
