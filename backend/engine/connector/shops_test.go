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

// entered is the way into a service that trades its keys for a token.
func entered(t *testing.T, c Connector, s *Session) {
	t.Helper()
	tokens, err := c.Spec().Auth.Enter(t.Context(), s, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	s.Token = tokens.Access
}

func equal(t *testing.T, got []string, err error, want ...string) {
	t.Helper()
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("%v\ngot  %q\nwant %q", err, got, want)
	}
}

func TestWooCommerce(t *testing.T) {
	order := func(id int, status, paid string) string {
		return fmt.Sprintf(`{"id": %d, "number": "%d", "status": %q, "currency": "BRL", "date_created_gmt": "2026-01-06T02:30:00", "date_modified_gmt": "2026-01-07T10:00:00",
			"date_paid_gmt": %s, "total": "110.00", "discount_total": "5.00", "shipping_total": "15.00", "total_tax": "0.00", "customer_id": 0, "payment_method_title": "Pix",
			"created_via": "checkout", "billing": {"first_name": "Bia", "last_name": "Lima", "city": "Recife", "state": "PE", "country": "BR", "email": "bia@shop.example", "phone": "1"},
			"refunds": [{"id": 1, "total": "-10.00"}, {"id": 2, "total": "-2.50"}],
			"line_items": [{"id": 1, "name": "Caneca", "product_id": 7, "variation_id": 0, "quantity": 2, "total": "80.00", "sku": "C1"},
				{"id": 2, "name": "Copo", "product_id": 8, "variation_id": 81, "quantity": 1, "total": "15.00", "sku": ""}]}`, id, 1000+id, status, paid)
	}
	broken := false
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if user, password, _ := r.BasicAuth(); user != "ck_1" || password != secret {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprintf(w, `{"code": "woocommerce_rest_cannot_view", "message": "the key %s", "data": {"status": 401}}`, secret)

			return
		}
		switch r.URL.Path {
		case "/loja/wp-json/":
			fmt.Fprint(w, `{"name": "Loja da Bia", "timezone_string": "", "gmt_offset": -3}`)
		case "/loja/wp-json/wc/v3/data/currencies/current":
			fmt.Fprint(w, `{"code": "BRL"}`)
		case "/loja/wp-json/wc/v3/orders":
			if broken {
				w.WriteHeader(http.StatusInternalServerError)

				return
			}
			if r.FormValue("orderby") != "id" || r.FormValue("status") != "any" || r.FormValue("per_page") != "100" {
				t.Errorf("it asked %s", r.URL)
			}
			var orders []string
			first := map[string]int{"1": 1, "2": 101}[r.FormValue("page")]
			for id := first; id < first+100 && id <= 102; id++ {
				orders = append(orders, order(id, "processing", `"2026-01-06T02:31:00"`))
			}
			fmt.Fprintf(w, "[%s]", strings.Join(orders, ","))
		default:
			fmt.Fprint(w, `[{"id": 7, "name": "Caneca", "categories": [{"name": "Casa"}, {"name": "Cozinha"}], "price": "", "date_created_gmt": "2026-01-01T00:00:00", "date_modified_gmt": null}]`)
		}
	})
	s := f.session(map[string]string{"url": f.URL + "/loja/", "consumerKey": "ck_1", "consumerSecret": secret})
	accounts, err := woocommerce.Accounts(t.Context(), s)
	if err != nil || len(accounts) != 1 || accounts[0].Name != "Loja da Bia" || accounts[0].Currency != "BRL" || accounts[0].Timezone != "Etc/GMT+3" {
		t.Fatalf("%+v %v", accounts, err)
	}
	account := &accounts[0]

	// The day is the one of the shop, where it was still the night before.
	rows, next, err := readTable(t, woocommerce, s, account, "orders", "date", "order_id", "created_at", "is_paid", "total", "refunded", "customer_id")
	if err != nil || len(rows) != 102 || rows[0] != "2026-01-05 1 2026-01-06 02:30:00 true 110 12.5 <nil>" || len(next.Missing) > 0 {
		t.Errorf("%d %q %+v %v", len(rows), rows, next, err)
	}
	if asked := f.asked[len(f.asked)-1]; asked.FormValue("modified_after") != "2026-01-05T00:00:00" || asked.FormValue("dates_are_gmt") != "true" {
		t.Error(asked.URL)
	}
	rows, _, err = readTable(t, woocommerce, s, account, "order_items", "date", "order_id", "item_id", "product", "variant_id", "quantity", "total")
	if err != nil || len(rows) != 204 || rows[1] != "2026-01-05 1 2 Copo 81 1 15" || rows[0] != "2026-01-05 1 1 Caneca <nil> 2 80" {
		t.Errorf("%d %v", len(rows), err)
	}
	rows, next, err = readTable(t, woocommerce, s, account, "products", "product_id", "category", "price", "updated_at", "stock")
	equal(t, rows, err, "7 Casa, Cozinha <nil> <nil> <nil>")
	if !slices.Equal(next.Missing, []string{"stock"}) { // the others are there, with nothing in them
		t.Error(next.Missing)
	}
	rows, _, err = readTable(t, woocommerce, s, account, "orders", "customer_name", "customer_email")
	if err != nil || rows[0] != "Bia Lima bia@shop.example" {
		t.Error(rows[:1], err)
	}

	broken = true
	if _, _, err := readTable(t, woocommerce, s, account, "orders", "order_id"); !Is(err, Unavailable) || len(f.slept) != tries-1 {
		t.Error(err, f.slept)
	}
	s.Fields["consumerSecret"] = "another"
	if _, err := woocommerce.Check(t.Context(), s); !Is(err, Unauthorized) || strings.Contains(err.Error(), secret) {
		t.Error(err)
	}
}

func TestNuvemshop(t *testing.T) {
	waits, backwards := 1, false
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			body, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(body), `"code":"c0de"`) {
				t.Errorf("%s", body)
			}
			fmt.Fprint(w, `{"access_token": "access", "token_type": "bearer", "scope": "read_orders", "user_id": "55"}`)

			return
		}
		if r.Header.Get("Authorization") != "Bearer access" || r.Header.Get("User-Agent") != "mad-dash (https://bi.example.com)" {
			w.WriteHeader(http.StatusBadRequest)

			return
		}
		switch r.URL.Path {
		case "/api/55/store":
			fmt.Fprint(w, `{"id": 55, "name": {"es": "Tienda", "pt": "Loja"}, "main_language": "pt", "main_currency": "BRL", "country": "BR"}`)
		case "/api/55/orders":
			if waits > 0 {
				waits--
				w.Header().Set("X-Rate-Limit-Reset", "2500")
				w.WriteHeader(http.StatusTooManyRequests)

				return
			}
			var from int
			fmt.Sscan(r.FormValue("since_id"), &from)
			var orders []string
			for id := from + 1; id <= min(from+200, 201); id++ {
				orders = append(orders, fmt.Sprintf(`{"id": %d, "number": %d, "created_at": "2026-01-06T02:30:00+0000", "payment_status": "paid", "total": "50.00", "currency": "BRL",
					"products": [{"id": %d, "product_id": "9", "name": "Boné", "quantity": "2", "price": "25.00"}]}`, id, 100+id, id*10))
			}
			if backwards {
				slices.Reverse(orders)
			}
			fmt.Fprintf(w, "[%s]", strings.Join(orders, ","))
		case "/api/55/products":
			fmt.Fprint(w, `[{"id": 9, "name": {"pt": "Boné"}, "visibility": "visible", "variants": [{"id": 91, "sku": "B-P", "price": "25.00", "stock": 3}, {"id": 92, "sku": "B-G", "price": "27.00", "stock": null}]}]`)
		}
	})
	s := f.session(map[string]string{})
	s.Site = "https://bi.example.com"
	login := nuvemshop.Spec().Auth.OAuth
	s.Bases = map[string]string{nuvemshopAPI: f.URL + "/api", login.Token: f.URL + "/token"}
	app := &App{ClientID: "321", ClientSecret: secret}
	if address := login.Start(s, app, "https://bi.example.com/back", "st4te", ""); !strings.HasPrefix(address, "https://www.nuvemshop.com.br/apps/321/authorize?") {
		t.Error(address)
	}
	tokens, err := login.Finish(t.Context(), s, app, "https://bi.example.com/back", "c0de", "", time.Now())
	if err != nil || tokens.Kept["store"] != "55" {
		t.Fatalf("%+v %v", tokens, err)
	}
	s.Token, s.Fields = tokens.Access, tokens.Kept
	accounts, err := nuvemshop.Accounts(t.Context(), s)
	if err != nil || accounts[0].Name != "Loja" || accounts[0].Timezone != "America/Sao_Paulo" {
		t.Fatalf("%+v %v", accounts, err)
	}
	rows, _, err := readTable(t, nuvemshop, s, &accounts[0], "orders", "date", "order_id", "is_paid", "total")
	if err != nil || len(rows) != 201 || rows[200] != "2026-01-05 201 true 50" || !slices.Equal(f.slept, []time.Duration{2500 * time.Millisecond}) {
		t.Errorf("%d %v %v", len(rows), err, f.slept)
	}
	rows, _, err = readTable(t, nuvemshop, s, &accounts[0], "products", "variant_id", "product_id", "product", "price", "stock")
	equal(t, rows, err, "91 9 Boné 25 3", "92 9 Boné 27 <nil>")
	rows, _, err = readTable(t, nuvemshop, s, &accounts[0], "order_items", "order_id", "item_id", "product", "total")
	if err != nil || rows[0] != "1 10 Boné 50" {
		t.Error(rows[:1], err)
	}
	// Going by the last id, a list that comes the other way around would leave most of it out.
	backwards = true
	if _, _, err := readTable(t, nuvemshop, s, &accounts[0], "orders", "order_id"); !Is(err, Unexpected) {
		t.Error(err)
	}
}

func TestShopify(t *testing.T) {
	throttled, denied := 1, false
	var queries []string
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/admin/oauth/access_token" {
			if r.FormValue("client_secret") != secret || r.FormValue("grant_type") != "client_credentials" {
				w.WriteHeader(http.StatusBadRequest)
				fmt.Fprint(w, `{"error": "application_cannot_be_found"}`)

				return
			}
			fmt.Fprint(w, `{"access_token": "access", "scope": "read_orders", "expires_in": 86399}`)

			return
		}
		if r.URL.Path != "/admin/api/2026-10/graphql.json" || r.Header.Get("X-Shopify-Access-Token") != "access" {
			w.WriteHeader(http.StatusUnauthorized)

			return
		}
		var asked struct {
			Query     string
			Variables struct{ After, Filter, ID string }
		}
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &asked, json.MatchCaseInsensitiveNames(true)); err != nil {
			t.Errorf("%s: %v", body, err)
		}
		queries = append(queries, asked.Query)
		switch {
		case strings.Contains(asked.Query, "shop {"):
			fmt.Fprint(w, `{"data": {"shop": {"id": "gid://shopify/Shop/1", "name": "Loja", "currencyCode": "BRL", "ianaTimezone": "America/Sao_Paulo"}}}`)
		case denied:
			fmt.Fprint(w, `{"data": null, "errors": [{"message": "This app is not approved", "extensions": {"code": "ACCESS_DENIED"}}]}`)
		case throttled > 0:
			throttled--
			fmt.Fprint(w, `{"errors": [{"message": "Throttled", "extensions": {"code": "THROTTLED"}}],
				"extensions": {"cost": {"requestedQueryCost": 900, "throttleStatus": {"maximumAvailable": 2000, "currentlyAvailable": 100, "restoreRate": 100}}}}`)
		case asked.Variables.ID != "":
			if asked.Variables.ID != "gid://shopify/Order/2" || asked.Variables.After != "i1" {
				t.Errorf("%+v", asked.Variables)
			}
			fmt.Fprint(w, `{"data": {"order": {"lineItems": {"pageInfo": {"hasNextPage": false, "endCursor": "i2"}, "nodes": [{"id": "L3", "name": "Meia", "quantity": 1, "discountedTotalSet": {"shopMoney": {"amount": "9.0"}}}]}}}}`)
		case asked.Variables.After == "":
			if asked.Variables.Filter != "updated_at:>='2026-01-05T00:00:00Z'" {
				t.Error(asked.Variables.Filter)
			}
			fmt.Fprint(w, `{"data": {"orders": {"pageInfo": {"hasNextPage": true, "endCursor": "o1"}, "nodes": [{"id": "gid://shopify/Order/1", "name": "#1001", "createdAt": "2026-01-06T02:30:00Z",
				"displayFinancialStatus": "PAID", "totalPriceSet": {"shopMoney": {"amount": "69.0"}}, "paymentGatewayNames": ["pix"],
				"lineItems": {"pageInfo": {"hasNextPage": false}, "nodes": [{"id": "L1", "name": "Camisa", "quantity": 1, "discountedTotalSet": {"shopMoney": {"amount": "69.0"}}}]}}]}}}`)
		default:
			fmt.Fprint(w, `{"data": {"orders": {"pageInfo": {"hasNextPage": false, "endCursor": "o2"}, "nodes": [{"id": "gid://shopify/Order/2", "name": "#1002", "createdAt": "2026-01-07T12:00:00Z",
				"displayFinancialStatus": "PENDING", "totalPriceSet": {"shopMoney": {"amount": "20.5"}}, "paymentGatewayNames": [],
				"lineItems": {"pageInfo": {"hasNextPage": true, "endCursor": "i1"}, "nodes": [{"id": "L2", "name": "Boné", "quantity": 1, "discountedTotalSet": {"shopMoney": {"amount": "11.5"}}}]}}]}}}`)
		}
	})
	s := f.session(map[string]string{"shop": "https://Minha-Loja.myshopify.com/admin", "clientId": "1", "clientSecret": secret})
	if host := shopifyHost(s); host != "https://minha-loja.myshopify.com" {
		t.Error(host)
	}
	s.Bases = map[string]string{shopifyHost(s): f.URL}
	entered(t, shopify, s)
	accounts, err := shopify.Accounts(t.Context(), s)
	if err != nil || accounts[0].Currency != "BRL" {
		t.Fatalf("%+v %v", accounts, err)
	}
	rows, _, err := readTable(t, shopify, s, &accounts[0], "orders", "date", "order_number", "is_paid", "total", "payment_method")
	equal(t, rows, err, "2026-01-05 #1001 true 69 pix", "2026-01-07 #1002 false 20.5 <nil>")
	if !slices.Equal(f.slept, []time.Duration{8 * time.Second}) { // 800 points at 100 in a second
		t.Error(f.slept)
	}
	// What is about people is not even asked for until somebody turns it on.
	if query := queries[len(queries)-1]; strings.Contains(query, "displayName") || strings.Contains(query, "email") {
		t.Error(query)
	}
	rows, _, err = readTable(t, shopify, s, &accounts[0], "order_items", "order_id", "item_id", "product", "total")
	equal(t, rows, err, "gid://shopify/Order/1 L1 Camisa 69", "gid://shopify/Order/2 L2 Boné 11.5", "gid://shopify/Order/2 L3 Meia 9")
	denied = true
	if _, _, err := readTable(t, shopify, s, &accounts[0], "orders", "order_id"); !Is(err, Forbidden) {
		t.Error(err)
	}
	s.Fields["clientSecret"] = "another"
	if _, err := shopify.Spec().Auth.Enter(t.Context(), s, time.Now()); !Is(err, Unauthorized) {
		t.Error(err)
	}
}

func TestSelection(t *testing.T) {
	if got := selection([]string{"id", "a.b.c", "a.d", "names.0", "a.b.e"}); got != "id a { b { c e } d } names" {
		t.Error(got)
	}
}

func TestOlist(t *testing.T) {
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access" {
			w.WriteHeader(http.StatusUnauthorized)

			return
		}
		switch r.URL.Path {
		case "/info":
			fmt.Fprint(w, `{"razaoSocial": "Loja LTDA", "cpfCnpj": "00.000.000/0001-00"}`)
		case "/pedidos":
			if r.FormValue("dataInicial") != "2026-01-05" || r.FormValue("dataFinal") != "2026-01-10" {
				t.Error(r.URL)
			}
			// It gives less in a page than what it was asked for.
			at := map[string]int{"": 1, "0": 1, "2": 3}[r.FormValue("offset")]
			var orders []string
			for id := at; id < at+2 && id <= 3; id++ {
				orders = append(orders, fmt.Sprintf(`{"id": %d, "numeroPedido": %d, "situacao": %d, "dataCriacao": "2026-01-0%d", "valor": "12.50", "cliente": {"nome": "Bia"}, "ecommerce": null}`, id, id, []int{0, 1, 2, 77}[id], 4+id))
			}
			fmt.Fprintf(w, `{"itens": [%s], "paginacao": {"limit": 2, "offset": %d, "total": 3}}`, strings.Join(orders, ","), at-1)
		}
	})
	s := f.session(nil)
	s.Token, s.Bases = "access", map[string]string{olistAPI: f.URL}
	accounts, err := olist.Accounts(t.Context(), s)
	if err != nil || accounts[0].Name != "Loja LTDA" {
		t.Fatalf("%+v %v", accounts, err)
	}
	rows, _, err := readTable(t, olist, s, &accounts[0], "orders", "date", "order_id", "status", "total", "sales_channel")
	equal(t, rows, err, "2026-01-05 1 Faturada 12.5 <nil>", "2026-01-06 2 Cancelada 12.5 <nil>", "2026-01-07 3 77 12.5 <nil>")
}

func TestHotmart(t *testing.T) {
	statuses := map[string]int{}
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login" {
			if user, password, _ := r.BasicAuth(); user != "id" || password != secret || r.FormValue("grant_type") != "client_credentials" {
				w.WriteHeader(http.StatusUnauthorized)

				return
			}
			fmt.Fprint(w, `{"access_token": "access", "token_type": "bearer", "expires_in": 172799}`)

			return
		}
		status := r.FormValue("transaction_status")
		switch r.URL.Path {
		case "/payments/api/v1/sales/history":
			statuses[status]++
			if r.FormValue("start_date") != "1767582000000" || r.FormValue("end_date") != "1768100399999" { // from midnight to midnight in São Paulo
				t.Error(r.URL)
			}
			switch {
			case status == "APPROVED" && r.FormValue("page_token") == "":
				fmt.Fprint(w, `{"items": [{"product": {"name": "Curso", "id": 2125812}, "buyer": {"name": "Bia", "ucode": "u1", "email": "bia@x.example"},
					"purchase": {"transaction": "HP1", "order_date": 1767661200000, "status": "APPROVED", "commission_as": "PRODUCER", "price": {"value": 100, "currency_code": "BRL"}}}],
					"page_info": {"total_results": 2, "next_page_token": "n2"}}`)
			case status == "APPROVED":
				fmt.Fprint(w, `{"items": [{"product": {"name": "Curso", "id": 2125812}, "purchase": {"transaction": "HP2", "order_date": 1767661200000, "status": "APPROVED",
					"commission_as": "COPRODUCER", "price": {"value": 50, "currency_code": "USD"}}}], "page_info": {"total_results": 2}}`)
			case status == "REFUNDED":
				fmt.Fprint(w, `{"items": [{"product": {"name": "Curso", "id": 2125812}, "purchase": {"transaction": "HP3", "order_date": 1767747600000, "status": "REFUNDED",
					"commission_as": "PRODUCER", "price": {"value": 100, "currency_code": "BRL"}}}], "page_info": {}}`)
			default:
				fmt.Fprint(w, `{"items": [], "page_info": {}}`)
			}
		case "/payments/api/v1/sales/commissions":
			if status != "APPROVED" {
				fmt.Fprint(w, `{"items": [], "page_info": {}}`)

				return
			}
			fmt.Fprint(w, `{"items": [{"transaction": "HP1", "commissions": [{"commission": {"currency_value": "BRL", "value": 88.4}, "source": "PRODUCER"}, {"commission": {"currency_value": "BRL", "value": 5}, "source": "AFFILIATE"}]},
				{"transaction": "HP2", "commissions": [{"commission": {"currency_value": "USD", "value": 1}, "source": "COPRODUCER"}, {"commission": {"currency_value": "USD", "value": 2}, "source": "COPRODUCER"}]}], "page_info": {}}`)
		}
	})
	s := f.session(map[string]string{"clientId": "id", "clientSecret": secret})
	s.Bases = map[string]string{hotmartAPI: f.URL, hotmartLogin: f.URL + "/login"}
	entered(t, hotmart, s)
	account := &Account{ID: "id", Timezone: "America/Sao_Paulo"}
	rows, next, err := readTable(t, hotmart, s, account, "sales", "date", "order_id", "is_paid", "currency", "total", "net")
	// Of the two that share the second sale, nobody says which one is this account.
	equal(t, rows, err, "2026-01-05 HP1 true BRL 100 88.4", "2026-01-05 HP2 true USD 50 <nil>", "2026-01-06 HP3 false BRL 100 <nil>")
	if len(next.Missing) > 0 || len(statuses) != len(hotmartStatuses) {
		t.Error(next.Missing, statuses)
	}
}

func TestKiwifyAndEduzz(t *testing.T) {
	refused := false
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/kiwify/oauth/token", "/login":
			fmt.Fprint(w, `{"access_token": "access", "token_type": "Bearer"}`)
		case "/kiwify/sales":
			if refused {
				w.WriteHeader(http.StatusBadRequest)
				fmt.Fprint(w, `{"error": "auth_error", "message": "Invalid token: access token is invalid"}`)

				return
			}
			if r.Header.Get("x-kiwify-account-id") != "acc" || r.FormValue("start_date") != "2026-01-05T03:00:00.000Z" || r.FormValue("end_date") != "2026-01-11T02:59:59.999Z" {
				t.Error(r.URL, r.Header)
			}
			page := r.FormValue("page_number")
			if page == "3" {
				fmt.Fprint(w, `{"pagination": {"count": 0, "page_number": 3, "page_size": 1}, "data": []}`)

				return
			}
			fmt.Fprintf(w, `{"pagination": {"count": 1, "page_number": %s, "page_size": 1}, "data": [{"id": "k%s", "created_at": "2026-01-06T16:53:05.119Z", "status": "paid",
				"customer": {"cpf": null, "cnpj": "00"}, "payment": {"charge_amount": 10388, "net_amount": 8853}}]}`, page, page)
		case "/eduzz/accounts/v1/me":
			fmt.Fprint(w, `{"id": "e1", "name": "Bia", "email": "bia@x.example"}`)
		case "/eduzz/myeduzz/v1/sales":
			if r.FormValue("referenceDate") != "createdAt" {
				t.Error(r.URL)
			}
			fmt.Fprintf(w, `{"pages": 2, "page": %s, "itemsPerPage": 25, "totalItems": 2, "items": [{"id": "z%s", "createdAt": "2026-01-07T12:00:00Z", "status": "waitingRefund", "total": {"currency": "BRL", "value": 301.5}, "netGain": {"value": 200}}]}`,
				r.FormValue("page"), r.FormValue("page"))
		}
	})
	s := f.session(map[string]string{"clientId": "id", "clientSecret": secret, "accountId": "acc"})
	s.Bases = map[string]string{kiwifyAPI: f.URL + "/kiwify", eduzzAPI: f.URL + "/eduzz", eduzzLogin: f.URL + "/login"}
	account := &Account{ID: "1", Timezone: "America/Sao_Paulo"}
	entered(t, kiwify, s)
	rows, _, err := readTable(t, kiwify, s, account, "sales", "order_id", "is_paid", "total", "net", "customer_document")
	equal(t, rows, err, "k1 true 103.88 88.53 00", "k2 true 103.88 88.53 00")
	entered(t, eduzz, s)
	rows, _, err = readTable(t, eduzz, s, account, "sales", "date", "order_id", "is_paid", "total", "net")
	equal(t, rows, err, "2026-01-07 z1 false 301.5 200", "2026-01-07 z2 false 301.5 200")
	refused = true
	if _, _, err := readTable(t, kiwify, s, account, "sales", "order_id"); !Is(err, Unauthorized) {
		t.Error(err)
	}
}
