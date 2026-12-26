package connector

import (
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestMailchimp(t *testing.T) {
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if _, key, _ := r.BasicAuth(); key != "k3y-us21" {
			w.WriteHeader(http.StatusUnauthorized)

			return
		}
		switch r.URL.Path {
		case "/":
			fmt.Fprint(w, `{"account_id": "a1", "account_name": "Loja", "account_timezone": "America/Sao_Paulo"}`)
		case "/reports":
			if r.FormValue("since_send_time") != "2026-01-05T00:00:00-03:00" || r.FormValue("before_send_time") != "2026-01-11T00:00:00-03:00" {
				t.Error(r.URL)
			}
			fmt.Fprint(w, `{"total_items": 2, "reports": [
				{"id": "m1", "campaign_title": "Natal", "send_time": "2026-01-06T01:00:00+00:00", "emails_sent": 100, "bounces": {"hard_bounces": 3, "soft_bounces": 2, "syntax_errors": 0},
					"opens": {"opens_total": 60, "unique_opens": 40}, "clicks": {"clicks_total": 12, "unique_clicks": 10, "unique_subscriber_clicks": 9}, "ecommerce": {"total_revenue": 99.9, "currency_code": "BRL"}},
				{"id": "m2", "campaign_title": "Rock", "send_time": "2026-01-11T03:00:00+00:00", "emails_sent": 5}]}`)
		case "/lists":
			fmt.Fprint(w, `{"total_items": 1, "lists": [{"id": "l1", "name": "Todos", "stats": {"member_count": 900, "unsubscribe_count": 10, "cleaned_count": 4}}]}`)
		}
	})
	s := f.session(map[string]string{"token": "k3y-us21"})
	s.Bases = map[string]string{mailchimpAPI: f.URL}
	accounts, err := mailchimp.Accounts(t.Context(), s)
	if err != nil || accounts[0].ID != "a1" {
		t.Fatalf("%+v %v", accounts, err)
	}
	// The second one is of the next day at midnight, which the next period has.
	rows, _, err := readTable(t, mailchimp, s, &accounts[0], "mailings", "date", "mailing_id", "recipients", "delivered", "bounces", "unique_opens", "unique_clicks", "revenue")
	equal(t, rows, err, "2026-01-05 m1 100 95 5 40 9 99.9")
	rows, _, err = readTable(t, mailchimp, s, &accounts[0], "email_lists", "list", "subscribers", "left_the_list")
	equal(t, rows, err, "Todos 900 10")

	for key, host := range map[string]string{
		"k3y-us21": "us21.api.mailchimp.com", "k3y-us21.evil.example/": "{place}.api.mailchimp.com", "k3y": "{place}.api.mailchimp.com",
	} {
		if call := mailchimpCall(&Session{Fields: map[string]string{"token": key}}, "/", nil); call.URL != "https://"+host+"/3.0/" {
			t.Error(key, call.URL)
		}
	}
}

func TestActiveCampaign(t *testing.T) {
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Api-Token") != secret {
			w.WriteHeader(http.StatusForbidden)

			return
		}
		offset := r.FormValue("offset")
		switch strings.TrimPrefix(r.URL.Path, "/api/3") {
		case "/users/me":
			fmt.Fprint(w, `{"user": {"id": "1"}}`)
		case "/campaigns":
			if offset == "0" || offset == "" {
				fmt.Fprint(w, `{"campaigns": [{"id": "1", "name": "Rascunho", "send_amt": "0", "sdate": null}, {"id": "2", "name": "Natal", "type": "single", "send_amt": "100", "hardbounces": "1", "softbounces": "2", "uniqueopens": "40", "subscriberclicks": "9", "sdate": "2025-12-20T10:00:00-05:00"}], "meta": {"total": "3"}}`)

				return
			}
			fmt.Fprint(w, `{"campaigns": [{"id": "3", "name": "Boas-vindas", "type": "responder", "send_amt": "7", "hardbounces": "0", "softbounces": "0", "uniqueopens": "5", "subscriberclicks": "1", "sdate": null}], "meta": {"total": "3"}}`)
		case "/dealGroups":
			fmt.Fprint(w, `{"dealGroups": [{"id": "1", "title": "Vendas"}], "meta": {"total": "1"}}`)
		case "/dealStages":
			fmt.Fprint(w, `{"dealStages": [{"id": "2", "title": "Proposta"}], "meta": {"total": "1"}}`)
		case "/users":
			fmt.Fprint(w, `{"users": [{"id": "1", "firstName": "Ana", "lastName": "Reis"}], "meta": {"total": "1"}}`)
		case "/deals":
			if r.FormValue("filters[updated_after]") != "2026-01-05T00:00:00Z" {
				t.Error(r.URL)
			}
			fmt.Fprint(w, `{"deals": [{"id": "46", "title": "Bia", "value": "1872151", "currency": "brl", "status": "1", "group": "1", "stage": "2", "owner": "1", "mdate": "2026-01-06T11:29:48-05:00"}], "meta": {"total": "1"}}`)
		}
	})
	s := f.session(map[string]string{"url": f.URL + "/api/3/", "token": secret})
	accounts, err := activeCampaign.Accounts(t.Context(), s)
	if err != nil || len(accounts) != 1 {
		t.Fatalf("%+v %v", accounts, err)
	}
	rows, _, err := readTable(t, activeCampaign, s, &accounts[0], "mailings", "mailing_id", "date", "recipients", "delivered", "unique_opens", "unique_clicks")
	equal(t, rows, err, "2 2025-12-20 100 97 40 9", "3 <nil> 7 7 5 1")
	rows, _, err = readTable(t, activeCampaign, s, &accounts[0], "deals", "deal_id", "status", "is_won", "is_lost", "amount", "currency", "pipeline", "stage", "owner")
	equal(t, rows, err, "46 won true false 18721.51 BRL Vendas Proposta Ana Reis")
}

func TestEgoi(t *testing.T) {
	busy := 1
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/my-account":
			fmt.Fprint(w, `{"general_info": {"client_id": "9", "name": "Loja"}, "billing_info": {"country": {"country_code": "BR"}}, "balance_info": {"currency": "BRL"}}`)
		case "/campaigns":
			if r.FormValue("status") != "sent" || r.FormValue("start_date_min") != "2026-01-05 00:00:00" {
				t.Error(r.URL)
			}
			fmt.Fprint(w, `{"total_items": 2, "items": [{"campaign_hash": "h1", "internal_name": "Natal", "title": "Oferta", "start_date": "2026-01-06 09:00:00", "list_id": 1},
				{"campaign_hash": "h2", "internal_name": "Sumiu", "start_date": "2026-01-07 09:00:00", "list_id": 1}]}`)
		case "/reports/email/h1":
			if busy > 0 {
				busy--
				w.Header().Set("X-RateLimit-Reset", "3")
				w.WriteHeader(http.StatusTooManyRequests)

				return
			}
			fmt.Fprint(w, `{"campaign_hash": "h1", "overall": {"sends": 100, "opens": 60, "unique_opens": 40, "clicks": 12, "unique_clicks": 9, "hard_bounces": 1, "soft_bounces": 1, "complaints": 0, "unsubscriptions": 2, "revenue": 10.5, "orders": 1}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	s := f.session(map[string]string{"token": secret})
	s.Bases = map[string]string{egoiAPI: f.URL}
	accounts, err := egoi.Accounts(t.Context(), s)
	if err != nil || accounts[0].Timezone != "America/Sao_Paulo" {
		t.Fatalf("%+v %v", accounts, err)
	}
	rows, _, err := readTable(t, egoi, s, &accounts[0], "mailings", "date", "mailing", "recipients", "delivered", "unique_opens", "unsubscribes", "revenue")
	equal(t, rows, err, "2026-01-06 Natal 100 98 40 2 10.5", "2026-01-07 Sumiu <nil> <nil> <nil> <nil> <nil>")
	if !slices.Equal(f.slept, []time.Duration{3 * time.Second}) {
		t.Error(f.slept)
	}
}

func TestRDStationMarketing(t *testing.T) {
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access" {
			w.WriteHeader(http.StatusUnauthorized)

			return
		}
		if r.FormValue("start_date") != "2026-01-05" && strings.HasSuffix(r.URL.Path, "emails") || r.FormValue("end_date") == "2026-01-11" {
			t.Error(r.URL)
		}
		switch strings.TrimPrefix(r.URL.Path, "/platform/analytics/") {
		case "funnel":
			fmt.Fprint(w, `{"account_id": 7, "funnel": [{"reference_day": "2026-01-05", "visitors_count": 1000, "contacts_count": 100, "qualified_contacts_count": 85, "opportunities_count": 50, "sales_count": 10}]}`)
		case "emails":
			fmt.Fprint(w, `{"account_id": 7, "emails": [{"campaign_id": 61, "campaign_name": "Desconto", "send_at": "2026-01-06T17:26:39-03:00", "contacts_count": 1000, "email_delivered_count": 997, "email_opened_count": 500}]}`)
		case "conversions":
			fmt.Fprint(w, `{"account_id": 7, "conversions": [{"asset_id": 14, "asset_identifier": "Ebook", "asset_type": "LandingPage", "visits_count": 1500, "conversions_count": 150}]}`)
		}
	})
	s := f.session(nil)
	s.Token, s.Bases = "access", map[string]string{rdAPI: f.URL}
	accounts, err := rdMarketing.Accounts(t.Context(), s)
	if err != nil || accounts[0].ID != "7" {
		t.Fatalf("%+v %v", accounts, err)
	}
	rows, _, err := readTable(t, rdMarketing, s, &accounts[0], "mailings", "date", "mailing", "recipients", "delivered", "unique_opens")
	equal(t, rows, err, "2026-01-06 Desconto 1000 997 500")
	rows, _, err = readTable(t, rdMarketing, s, &accounts[0], "funnel", "date", "visitors", "leads", "sales_count")
	equal(t, rows, err, "2026-01-05 1000 100 10")
	// The service does not say the day of these.
	rows, _, err = readTable(t, rdMarketing, s, &accounts[0], "conversion_pages", "date", "page", "visits", "conversions")
	equal(t, rows, err, "2026-01-05 Ebook 1500 150")
}

func TestHubSpotMarketing(t *testing.T) {
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/marketing/emails/2026-09":
			if r.FormValue("includeStats") != "true" {
				t.Error(r.URL)
			}
			if r.FormValue("after") == "" {
				fmt.Fprint(w, `{"total": 2, "results": [{"id": "1", "name": "Natal", "subject": "Oferta", "publishDate": "2026-01-06T12:00:00Z", "stats": {"counters": {"sent": 100, "delivered": 98, "open": 40, "click": 9, "bounce": 2}}}], "paging": {"next": {"after": "x"}}}`)

				return
			}
			fmt.Fprint(w, `{"total": 2, "results": [{"id": "2", "name": "Boas-vindas", "publishDate": "2025-01-06T12:00:00Z", "stats": {"counters": {"sent": 7, "delivered": 7, "open": 5, "click": 0, "bounce": 0}}}]}`)
		}
	})
	s := f.session(map[string]string{"token": secret})
	s.Bases = map[string]string{hubspotAPI: f.URL}
	rows, _, err := readTable(t, hubspotMarketing, s, &Account{ID: "1"}, "mailings", "date", "mailing", "recipients", "delivered", "unique_opens", "unique_clicks", "bounces")
	equal(t, rows, err, "2026-01-06 Natal 100 98 40 9 2", "2025-01-06 Boas-vindas 7 7 5 0 0")
}

func TestKlaviyo(t *testing.T) {
	metric, asked := "Placed Order", ""
	var f *fake
	f = serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Revision") != klaviyoDate || r.Header.Get("Authorization") != "Klaviyo-API-Key "+secret {
			t.Error(r.Header)
		}
		switch r.URL.Path {
		case "/accounts":
			fmt.Fprint(w, `{"data": [{"type": "account", "id": "AB12", "attributes": {"contact_information": {"organization_name": "Loja"}, "timezone": "America/Sao_Paulo", "preferred_currency": "BRL"}}]}`)
		case "/metrics":
			if r.FormValue("page[cursor]") == "" {
				fmt.Fprintf(w, `{"data": [{"id": "M0", "attributes": {"name": "Opened Email"}}], "links": {"next": "%s/metrics?page%%5Bcursor%%5D=x"}}`, f.URL)

				return
			}
			fmt.Fprintf(w, `{"data": [{"id": "M1", "attributes": {"name": %q}}], "links": {"next": null}}`, metric)
		case "/campaign-messages":
			fmt.Fprint(w, `{"data": [{"id": "m1", "attributes": {"definition": {"send_options": {"send_time": "2026-01-06T01:00:00+00:00"}}}, "relationships": {"campaign": {"data": {"id": "c1"}}}},
				{"id": "m2", "attributes": {"definition": {"send_options": {"send_time": null, "send_times": {"b": "2026-01-08T12:00:00+00:00", "a": "2026-01-07T12:00:00+00:00"}}}}, "relationships": {"campaign": {"data": {"id": "c1"}}}}],
				"included": [{"type": "campaign", "id": "c1", "attributes": {"definition": {"name": "Natal"}}}], "links": {"next": null}}`)
		case "/campaign-values-reports":
			body, _ := io.ReadAll(r.Body)
			asked = string(body)
			fmt.Fprint(w, `{"data": {"attributes": {"results": [{"groupings": {"campaign_message_id": "m1", "send_channel": "email"}, "statistics": {"recipients": 100, "opens_unique": 40, "conversion_value": 99.9}},
				{"groupings": {"campaign_message_id": "m2", "send_channel": "sms"}, "statistics": {"recipients": 10, "opens_unique": 0, "conversion_value": 0}}]}}, "links": {"next": null}}`)
		case "/flow-series-reports":
			fmt.Fprint(w, `{"data": {"attributes": {"date_times": ["2026-01-05T00:00:00-03:00", "2026-01-06T00:00:00-03:00"], "results": [
				{"groupings": {"flow_id": "f1", "flow_name": "Carrinho", "flow_message_id": "x"}, "statistics": {"recipients": [3, 0], "opens_unique": [2, 0]}},
				{"groupings": {"flow_id": "f1", "flow_name": "Carrinho", "flow_message_id": "y"}, "statistics": {"recipients": [0, 4], "opens_unique": [0, 1]}}]}}, "links": {"next": null}}`)
		}
	})
	s := f.session(map[string]string{"token": secret})
	s.Bases = map[string]string{klaviyoAPI: f.URL}
	accounts, err := klaviyo.Accounts(t.Context(), s)
	if err != nil || accounts[0].Currency != "BRL" || accounts[0].Name != "Loja" {
		t.Fatalf("%+v %v", accounts, err)
	}
	columns := []string{"date", "mailing_id", "mailing", "channel", "recipients", "unique_opens", "revenue"}
	rows, _, err := readTable(t, klaviyo, s, &accounts[0], "mailings", columns...)
	equal(t, rows, err, "2026-01-05 m1 Natal email 100 40 99.9", "2026-01-07 m2 Natal sms 10 0 0")
	if !strings.Contains(asked, `"conversion_metric_id":"M1"`) || !strings.Contains(asked, `"end":"2026-01-10T23:59:59+00:00"`) || !strings.Contains(asked, `"conversion_value"`) {
		t.Error(asked)
	}
	rows, _, err = readTable(t, klaviyo, s, &accounts[0], "automation_mailings", "date", "automation", "mailing_id", "recipients", "unique_opens")
	equal(t, rows, err, "2026-01-05 Carrinho x 3 2", "2026-01-06 Carrinho y 4 1")

	// Without a shop, what another event counts is not a sale.
	metric = "Clicked Email"
	if _, _, err := readTable(t, klaviyo, s, &accounts[0], "mailings", columns...); err != nil || !strings.Contains(asked, `"conversion_metric_id":"M0"`) || strings.Contains(asked, `"conversion_value"`) {
		t.Error(asked, err)
	}
}

func TestAirtable(t *testing.T) {
	const app, table = "appABCDEFGHIJKLMN", "tblABCDEFGHIJKLMN"
	gone := false
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+secret {
			w.WriteHeader(http.StatusUnauthorized)

			return
		}
		switch r.URL.Path {
		case "/meta/whoami":
			fmt.Fprint(w, `{"id": "usr1"}`)
		case "/meta/bases":
			fmt.Fprint(w, `{"bases": []}`)
		case "/meta/bases/" + app + "/tables":
			value := `{"id": "fldValue", "name": "Valor", "type": "currency"},`
			if gone {
				value = `{"id": "fldNew", "name": "Total", "type": "currency"},`
			}
			fmt.Fprint(w, `{"tables": [{"id": "tblOther", "name": "Outra", "fields": [{"id": "fldX", "name": "X", "type": "singleLineText"}]},
				{"id": "`+table+`", "name": "Vendas", "fields": [`+value+` {"id": "fldDay", "name": "Dia", "type": "date"}, {"id": "fldPaid", "name": "Pago?", "type": "checkbox"},
				{"id": "fldWho", "name": "Vendedor", "type": "singleCollaborator"}, {"id": "fldSum", "name": "Soma", "type": "formula", "options": {"result": {"type": "number"}}}, {"id": "fldTags", "name": "A.B", "type": "multipleSelects"}]}]}`)
		case "/" + app + "/" + table:
			if r.FormValue("returnFieldsByFieldId") != "true" || gone && slices.Contains(r.Form["fields[]"], "fldValue") {
				w.WriteHeader(http.StatusUnprocessableEntity)

				return
			}
			field := "fldValue"
			if gone {
				field = "fldNew"
			}
			if r.FormValue("offset") == "" {
				fmt.Fprint(w, `{"records": [{"id": "rec1", "createdTime": "2026-01-05T10:00:00.000Z", "fields": {"`+field+`": 10.5, "fldDay": "2026-01-05", "fldPaid": true, "fldWho": {"id": "usr1", "email": "a@example.com", "name": "Ana"}, "fldSum": {"error": "#ERROR!"}, "fldTags": ["x", "y"]}}], "offset": "o/2"}`)

				return
			}
			fmt.Fprint(w, `{"records": [{"id": "rec2", "createdTime": "2026-01-05T10:00:00.000Z", "fields": {"`+field+`": 7}}]}`)
		}
	})
	s := f.session(map[string]string{"token": secret})
	s.Bases = map[string]string{airtableAPI: f.URL}
	if who, err := (airtable{}).Check(t.Context(), s); err != nil || who.ID != "usr1" {
		t.Error(who, err)
	}
	options := map[string]any{"base": "https://airtable.com/" + app + "/" + table + "/viw1?blocks=hide"}
	preview, err := airtable{}.Explore(t.Context(), s, options)
	if err != nil || !slices.Equal(preview.Places, []string{"Outra", "Vendas"}) || !slices.Equal(preview.Key, []string{"record_id"}) || len(preview.Columns) != 8 {
		t.Fatalf("%+v %v", preview, err)
	}
	if value, who, total := preview.Columns[2], preview.Columns[5], preview.Columns[6]; !value.Money || value.Name != "valor" || !who.Personal || total.Type != Number || preview.Rows[0][7] != "x, y" {
		t.Errorf("%+v", preview)
	}

	var columns, known []any
	for _, column := range preview.Columns {
		columns = append(columns, map[string]any{"name": column.Name, "from": column.From, "label": column.Label, "type": string(column.Type)})
		known = append(known, column.From)
	}
	options["table"], options["columns"], options["key"], options["known"] = "vendas", columns, []any{"record_id"}, known
	account := &Account{Options: options}
	rows, next, err := readTable(t, airtable{}, s, account, "vendas", "record_id", "valor", "dia", "pago", "soma", "a_b")
	equal(t, rows, err, "rec1 10.5 2026-01-05 true <nil> x, y", "rec2 7 <nil> false <nil> <nil>")
	if len(next.Missing)+len(next.New) > 0 {
		t.Errorf("%+v", next)
	}
	gone = true
	rows, next, err = readTable(t, airtable{}, s, account, "vendas", "record_id", "valor")
	if equal(t, rows, err, "rec1 <nil>", "rec2 <nil>"); !slices.Equal(next.Missing, []string{"valor"}) || !slices.Equal(next.New, []string{"Total"}) {
		t.Errorf("%+v", next)
	}
	for _, wrong := range []string{"", "https://evil.example/" + app, app + "x", "../meta"} {
		if _, err := (airtable{}).Explore(t.Context(), s, map[string]any{"base": wrong}); !Is(err, Rejected) {
			t.Error(wrong, err)
		}
	}
}
