package connector

import (
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"
)

func TestCardapioWeb(t *testing.T) {
	f := withToken(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/identity/context" {
			fmt.Fprint(w, `{"user": {"id": "10", "name": "Maria"}, "company": {"id": "123", "name": "Pizzaria"}, "scopes": ["auth", "orders"]}`)

			return
		}
		if r.FormValue("filters[status_in]") != "closed" {
			t.Error(r.Form)
		}
		switch r.URL.Path + " " + r.FormValue("group_by") {
		case "/v1/orders/summary/grouped day":
			if r.FormValue("start_date") != "2026-01-05T00:00:00-03:00" || r.FormValue("end_date") != "2026-01-10T23:59:59-03:00" {
				t.Error(r.Form)
			}
			fmt.Fprint(w, `{"group_by": "day", "groups": [{"key": "2026-01-05", "label": "05/01", "total_order_count": 4, "total_revenue": 160.5, "average_order_value": 40.12}]}`)
		case "/v1/orders/summary/items ":
			next := 2
			if r.FormValue("page") == "2" {
				fmt.Fprint(w, `{"data": [{"item_id": null, "name": "Suco", "category_name": "Bebidas", "total_quantity": 1, "total_revenue": 9}], "meta": {"page": 2, "total_pages": 2}}`)

				return
			}
			fmt.Fprintf(w, `{"data": [{"item_id": 1, "name": "Pizza", "category_name": "Pizzas", "total_quantity": 2, "total_revenue": 90}], "meta": {"page": 1, "total_pages": %d}}`, next)
		default:
			t.Error(r.URL)
		}
	})
	s := f.of(cardapioAPI)
	stores, err := cardapioWeb.Accounts(t.Context(), s)
	if err != nil || len(stores) != 1 || stores[0].ID != "123" {
		t.Fatal(stores, err)
	}
	rows, _, err := readTable(t, cardapioWeb, s, &stores[0], "days", "date", "orders", "revenue")
	equal(t, rows, err, "2026-01-05 4 160.5")
	rows, _, err = readTable(t, cardapioWeb, s, &stores[0], "products_by_day", "date", "product", "quantity", "revenue")
	equal(t, rows, err, "2026-01-05 Pizza 2 90", "2026-01-05 Suco 1 9")
}

func TestAnAppWithoutASecret(t *testing.T) {
	var sent []string
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		sent = append(sent, r.URL.Path+" "+r.PostForm.Get("client_id"))
		if r.PostForm.Has("client_secret") {
			t.Error("a secret was sent")
		}
		if r.URL.Path == "/oauth/token" && r.PostForm.Get("code_verifier") != "v3rifier" {
			t.Error(r.PostForm)
		}
		fmt.Fprint(w, `{"access_token": "a", "refresh_token": "r", "expires_in": 7200}`)
	})
	s := f.session(nil)
	s.Bases = map[string]string{cardapioAPI + "/oauth/token": f.URL + "/oauth/token", cardapioAPI + "/oauth/revoke": f.URL + "/oauth/revoke"}
	s.Lock(cardapioWeb.Spec())
	login := cardapioWeb.Spec().Auth.OAuth
	tokens, err := login.Finish(t.Context(), s, &App{ClientID: "c1"}, "https://bi.example/connectors/callback", "code", "v3rifier", time.Now())
	if err != nil || tokens.Refresh != "r" {
		t.Fatal(tokens, err)
	}
	if err := login.Withdraw(t.Context(), s, "c1", tokens); err != nil {
		t.Error(err)
	}
	if !slices.Equal(sent, []string{"/oauth/token c1", "/oauth/revoke c1"}) {
		t.Error(sent)
	}
}
