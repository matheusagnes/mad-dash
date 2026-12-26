package connector

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// changed is a list of numbered records in the order in which they changed, one each second. The
// ones from together to its end changed at the same time.
func changed(since time.Time, size, page, all, together int, write func(id int, at time.Time) string) string {
	first := time.Date(2026, 1, 6, 0, 0, 0, 0, time.UTC)
	var found []string
	for id := 1; id <= all; id++ {
		at := first.Add(time.Duration(min(id, together)) * time.Second)
		if !at.Before(since) {
			found = append(found, write(id, at))
		}
	}
	from := min(page*size, len(found))

	return strings.Join(found[from:min(from+size, len(found))], ",")
}

func ids(rows []string) (string, int) {
	different := map[string]bool{}
	for _, row := range rows {
		different[row] = true
	}

	return rows[len(rows)-1], len(different)
}

func TestReadingByWhatChanged(t *testing.T) {
	asked := 0
	list := &changes{field: "at", size: 10, call: func(s *Session, _ *Request, since time.Time, page int) *Call {
		return &Call{URL: s.Fields["url"] + "?since=" + since.Format(time.RFC3339) + "&page=" + strconv.Itoa(page)}
	}}
	order := "%d"
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		asked++
		since, _ := time.Parse(time.RFC3339, r.FormValue("since"))
		page, _ := strconv.Atoi(r.FormValue("page"))
		fmt.Fprintf(w, "[%s]", changed(since, 10, page, 58, 25, func(id int, at time.Time) string {
			return fmt.Sprintf(`{"id": `+order+`, "at": %q}`, id, at.Format(time.RFC3339))
		}))
	})
	s := f.session(map[string]string{"url": f.URL})
	seen := map[string]bool{}
	each := func(record any) error { seen[plain(At(record, "id"))] = true; return nil }
	// Thirty-four of them changed in the same second, which is more than three pages.
	next, err := list.read(t.Context(), s, &Request{}, "", each)
	if err != nil || next != "" || len(seen) != 58 || asked > 9 {
		t.Errorf("%d records in %d requests: %q %v", len(seen), asked, next, err)
	}
	// It goes on from where it stopped.
	seen = map[string]bool{}
	if _, err := list.read(t.Context(), s, &Request{Page: "2026-01-06T00:00:25Z 1"}, "", each); err != nil || len(seen) != 24 {
		t.Error(len(seen), err)
	}
	if _, err := list.read(t.Context(), s, &Request{Page: "2"}, "", each); !Is(err, Unexpected) {
		t.Error(err)
	}
	// Out of order, a record could be left out and nobody would know.
	mixed := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `[{"id": 1, "at": "2026-01-06T00:00:05Z"}, {"id": 2, "at": "2026-01-06T00:00:01Z"}]`)
	})
	if _, err := list.read(t.Context(), mixed.session(map[string]string{"url": mixed.URL}), &Request{}, "", each); !Is(err, Unexpected) {
		t.Error(err)
	}
}

func TestRDStationCRM(t *testing.T) {
	waits := 1
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access" {
			w.WriteHeader(http.StatusUnauthorized)

			return
		}
		switch strings.TrimPrefix(r.URL.Path, "/crm/v2") {
		case "/users":
			fmt.Fprint(w, `{"data": [{"id": "u2", "name": "Bia", "created_at": "2025-01-02T00:00:00Z"}, {"id": "u1", "name": "Ana", "created_at": "2024-01-02T00:00:00Z"}], "links": {}}`)
		case "/pipelines":
			fmt.Fprint(w, `{"data": [{"id": "p1", "name": "Vendas"}], "links": {}}`)
		case "/pipelines/p1/stages":
			fmt.Fprint(w, `{"data": [{"id": "s1", "name": "Proposta"}], "links": {}}`)
		case "/sources", "/campaigns":
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `{"errors": []}`)
		case "/lost_reasons":
			fmt.Fprint(w, `{"data": []}`)
		case "/deals":
			if waits > 0 {
				waits--
				w.Header().Set("Retry-After", "7")
				w.WriteHeader(http.StatusTooManyRequests)

				return
			}
			if r.FormValue("sort[updated_at]") != "asc" {
				t.Error(r.URL)
			}
			filter, _ := strings.CutPrefix(r.FormValue("filter"), `updated_at:>=`)
			since, err := time.Parse(time.DateTime, strings.Trim(filter, `"`))
			if err != nil {
				t.Error(filter, err)
			}
			page, _ := strconv.Atoi(r.FormValue("page[number]"))
			fmt.Fprintf(w, `{"data": [%s], "links": {}}`, changed(since, 100, page-1, 150, 1000, func(id int, at time.Time) string {
				return fmt.Sprintf(`{"id": "d%d", "name": "Deal of Bia", "total_price": 10.5, "status": "won", "pipeline_id": "p1", "stage_id": "s1", "owner_id": "u2", "source_id": "f1", "updated_at": %q}`, id, at.Format(time.RFC3339))
			}))
		}
	})
	s := f.session(nil)
	s.Token, s.Bases = "access", map[string]string{rdAPI: f.URL}
	accounts, err := rdCRM.Accounts(t.Context(), s)
	if err != nil || len(accounts) != 1 || accounts[0].ID != "u1" {
		t.Fatalf("%+v %v", accounts, err)
	}
	rows, _, err := readTable(t, rdCRM, s, &accounts[0], "deals", "deal_id", "is_won", "is_lost", "amount", "pipeline", "stage", "owner", "source")
	if err != nil {
		t.Fatal(err)
	}
	// Who may not see the sources still gets the deals.
	if last, different := ids(rows); last != "d150 true false 10.5 Vendas Proposta Bia f1" || different != 150 {
		t.Error(last, different)
	}
	if !slices.Equal(f.slept, []time.Duration{7 * time.Second}) {
		t.Error(f.slept)
	}
}

func TestPipedrive(t *testing.T) {
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-token") != secret {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"success": false, "error": "unauthorized access", "errorCode": 401}`)

			return
		}
		switch r.URL.Path {
		case "/v1/users/me":
			fmt.Fprint(w, `{"success": true, "data": {"id": 1, "company_id": 9, "company_name": "Loja", "timezone_name": "America/Sao_Paulo"}}`)
		case "/v1/users":
			fmt.Fprint(w, `{"success": true, "data": [{"id": 1, "name": "Ana"}]}`)
		case "/v2/pipelines":
			fmt.Fprint(w, `{"success": true, "data": [{"id": 1, "name": "Vendas"}], "additional_data": {"next_cursor": null}}`)
		case "/v2/stages":
			fmt.Fprint(w, `{"success": true, "data": [{"id": 1, "name": "Proposta"}], "additional_data": {"next_cursor": null}}`)
		case "/v2/deals":
			if r.FormValue("updated_since") != "2026-01-05T00:00:00Z" || r.FormValue("sort_by") != "update_time" || r.FormValue("limit") != "500" {
				t.Error(r.URL)
			}
			if r.FormValue("cursor") == "" {
				fmt.Fprint(w, `{"success": true, "data": [{"id": 5, "title": "Bia", "owner_id": 1, "pipeline_id": 1, "stage_id": 1, "value": 100.5, "currency": "BRL", "status": "open", "add_time": "2026-01-06T10:00:00Z", "close_time": null}],
					"additional_data": {"next_cursor": "c2"}}`)

				return
			}
			fmt.Fprint(w, `{"success": true, "data": [{"id": 6, "title": "Rui", "owner_id": 8, "pipeline_id": 1, "stage_id": 1, "value": 70, "currency": "USD", "status": "lost", "add_time": "2026-01-06T10:00:00Z", "close_time": "2026-01-07T10:00:00Z"}],
				"additional_data": {"next_cursor": null}}`)
		case "/v2/persons":
			fmt.Fprint(w, `{"success": true, "data": [{"id": 3, "name": "Bia", "owner_id": 1, "emails": [{"value": "bia@x.example", "primary": true}], "phones": []}], "additional_data": {"next_cursor": null}}`)
		}
	})
	s := f.session(map[string]string{"token": secret})
	s.Bases = map[string]string{pipedriveAPI: f.URL + "/v2", pipedriveOld: f.URL + "/v1"}
	accounts, err := pipedrive.Accounts(t.Context(), s)
	if err != nil || accounts[0].ID != "9" || accounts[0].Name != "Loja" {
		t.Fatalf("%+v %v", accounts, err)
	}
	rows, _, err := readTable(t, pipedrive, s, &accounts[0], "deals", "deal_id", "closed_at", "is_won", "is_lost", "amount", "currency", "pipeline", "stage", "owner")
	equal(t, rows, err, "5 <nil> false false 100.5 BRL Vendas Proposta Ana", "6 2026-01-07 10:00:00 false true 70 USD Vendas Proposta 8")
	rows, _, err = readTable(t, pipedrive, s, &accounts[0], "contacts", "contact_id", "contact_email", "contact_phone")
	equal(t, rows, err, "3 bia@x.example <nil>")
	s.Fields["token"] = "another"
	if _, err := pipedrive.Check(t.Context(), s); !Is(err, Unauthorized) {
		t.Error(err)
	}
}

func TestHubSpot(t *testing.T) {
	down := 1
	var properties []string
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/account-info/2026-09/details":
			fmt.Fprint(w, `{"portalId": 123456, "timeZone": "America/Sao_Paulo", "companyCurrency": "BRL"}`)
		case "/crm/pipelines/2026-09/deals":
			fmt.Fprint(w, `{"results": [{"id": "default", "label": "Vendas", "stages": [{"id": "closedwon", "label": "Ganho"}, {"id": "s1", "label": "Proposta"}]}]}`)
		case "/crm/owners/2026-09":
			if r.FormValue("after") == "" {
				fmt.Fprint(w, `{"results": [{"id": "1", "firstName": "Ana", "lastName": "Reis"}], "paging": {"next": {"after": "o2"}}}`)

				return
			}
			fmt.Fprint(w, `{"results": [{"id": "2", "firstName": "Rui", "lastName": ""}]}`)
		case "/crm/objects/2026-09/deals/search":
			if down > 0 {
				down--
				w.WriteHeader(http.StatusBadGateway)

				return
			}
			var asked struct {
				Limit        int
				After        string
				Properties   []string
				FilterGroups []struct {
					Filters []struct{ PropertyName, Operator, Value string }
				}
			}
			body, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(body, &asked, json.MatchCaseInsensitiveNames(true)); err != nil || asked.Limit != 200 {
				t.Errorf("%s: %v", body, err)
			}
			properties = asked.Properties
			filter := asked.FilterGroups[0].Filters[0]
			since, _ := strconv.ParseInt(filter.Value, 10, 64)
			after, _ := strconv.Atoi(asked.After)
			if filter.Operator != "GTE" || filter.PropertyName != "hs_lastmodifieddate" || after+200 > 10_000 {
				t.Errorf("%s", body)
			}
			fmt.Fprintf(w, `{"total": 450, "results": [%s]}`, changed(time.UnixMilli(since), 200, after/200, 450, 1000, func(id int, at time.Time) string {
				closed, stage := id == 450, "s1"
				if closed {
					stage = "closedwon"
				}

				return fmt.Sprintf(`{"id": "%d", "properties": {"hs_lastmodifieddate": %q, "closedate": "2026-02-01T12:00:00Z", "hs_is_closed": "%v", "hs_is_closed_won": "%v", "hs_is_closed_lost": "false",
					"amount": "100", "amount_in_home_currency": "540.5", "deal_currency_code": "USD", "pipeline": "default", "dealstage": %q, "hubspot_owner_id": "2"}}`, id, at.Format(time.RFC3339), closed, closed, stage)
			}))
		}
	})
	s := f.session(map[string]string{"token": secret})
	s.Bases = map[string]string{hubspotAPI: f.URL}
	accounts, err := hubspot.Accounts(t.Context(), s)
	if err != nil || accounts[0].Currency != "BRL" || accounts[0].ID != "123456" {
		t.Fatalf("%+v %v", accounts, err)
	}
	rows, next, err := readTable(t, hubspot, s, &accounts[0], "deals", "deal_id", "closed_at", "expected_close_date", "is_won", "amount", "original_amount", "stage", "owner")
	if err != nil || len(next.Missing) > 0 {
		t.Fatal(next, err)
	}
	last, different := ids(rows)
	if rows[0] != "1 <nil> 2026-02-01 false 540.5 100 Proposta Rui" || last != "450 2026-02-01 12:00:00 <nil> true 540.5 100 Ganho Rui" || different != 450 {
		t.Error(rows[0], last, different)
	}
	if slices.Contains(properties, "dealname") {
		t.Error("the name was asked for before somebody turned it on")
	}
}

func TestKommo(t *testing.T) {
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch strings.TrimPrefix(r.URL.Path, "/api/v4") {
		case "/account":
			fmt.Fprint(w, `{"id": 77, "name": "Loja", "currency": "BRL", "country": "BR"}`)
		case "/leads/pipelines":
			fmt.Fprint(w, `{"_embedded": {"pipelines": [{"id": 5, "name": "Vendas", "_embedded": {"statuses": [{"id": 142, "name": "Venda ganha"}, {"id": 10, "name": "Contato"}]}}]}}`)
		case "/users":
			fmt.Fprint(w, `{"_embedded": {"users": [{"id": 1, "name": "Ana"}]}}`)
		case "/leads":
			if r.FormValue("order[updated_at]") != "asc" || r.FormValue("filter[updated_at][from]") != "1767571200" {
				t.Error(r.URL)
			}
			fmt.Fprint(w, `{"_embedded": {"leads": [{"id": 1, "name": "Bia", "price": 500, "responsible_user_id": 1, "status_id": 142, "pipeline_id": 5, "created_at": 1767661200, "updated_at": 1767661200, "closed_at": 1767661200,
				"_embedded": {"tags": [{"name": "vip"}, {"name": "novo"}], "contacts": [{"id": 8}], "companies": []}},
				{"id": 2, "name": "Rui", "price": 0, "responsible_user_id": 1, "status_id": 10, "pipeline_id": 5, "created_at": 1767661200, "updated_at": 1767661201, "closed_at": null, "_embedded": {"tags": []}}]}}`)
		case "/contacts":
			w.WriteHeader(http.StatusNoContent) // which is how it says that there is none
		}
	})
	s := f.session(map[string]string{"workspace": "https://Loja.kommo.com/", "token": secret})
	s.Bases = map[string]string{"https://loja.kommo.com": f.URL}
	accounts, err := kommo.Accounts(t.Context(), s)
	if err != nil || accounts[0].Timezone != "America/Sao_Paulo" {
		t.Fatalf("%+v %v", accounts, err)
	}
	rows, _, err := readTable(t, kommo, s, &accounts[0], "deals", "deal_id", "closed_at", "is_won", "is_lost", "amount", "stage", "pipeline", "owner", "tags", "contact_id")
	equal(t, rows, err, "1 2026-01-06 01:00:00 true false 500 Venda ganha Vendas Ana vip, novo 8", "2 <nil> false false 0 Contato Vendas Ana <nil> <nil>")
	rows, _, err = readTable(t, kommo, s, &accounts[0], "contacts", "contact_id")
	equal(t, rows, err)
}

func TestGoHighLevel(t *testing.T) {
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Version") != "2021-07-28" {
			t.Error(r.Header)
		}
		switch r.URL.Path {
		case "/locations/L1":
			fmt.Fprint(w, `{"location": {"id": "L1", "name": "Loja", "timezone": "America/Sao_Paulo"}}`)
		case "/opportunities/pipelines":
			fmt.Fprint(w, `{"pipelines": [{"id": "p", "name": "Vendas", "stages": [{"id": "s", "name": "Proposta"}]}]}`)
		case "/users/":
			w.WriteHeader(http.StatusForbidden)
		case "/opportunities/search":
			body, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(body), `"gte":"2026-01-05T00:00:00.000Z"`) || !strings.Contains(string(body), `"locationId":"L1"`) {
				t.Errorf("%s", body)
			}
			w.WriteHeader(http.StatusCreated)
			fmt.Fprint(w, `{"opportunities": [{"id": "o1", "name": "Bia", "monetaryValue": 500, "pipelineId": "p", "pipelineStageId": "s", "assignedTo": "u", "status": "won", "lastStatusChangeAt": "2026-01-07T04:55:17.355Z",
				"createdAt": "2026-01-06T04:55:17.355Z", "updatedAt": "2026-01-07T04:55:17.355Z"},
				{"id": "o2", "name": "Rui", "pipelineId": "p", "pipelineStageId": "s", "status": "open", "lastStatusChangeAt": "2026-01-07T04:55:17.355Z", "createdAt": "2026-01-06T04:55:17.355Z", "updatedAt": "2026-01-07T04:55:18.355Z"}], "total": 2}`)
		case "/contacts/search":
			fmt.Fprint(w, `{"contacts": [{"id": "c1", "firstName": "bia", "lastName": "lima", "tags": ["vip", "novo"], "dateUpdated": "2026-01-06T04:55:17.355Z"}], "total": 1}`)
		}
	})
	s := f.session(map[string]string{"location": "L1", "token": secret})
	s.Bases = map[string]string{highlevelAPI: f.URL}
	accounts, err := highlevel.Accounts(t.Context(), s)
	if err != nil || accounts[0].Name != "Loja" {
		t.Fatalf("%+v %v", accounts, err)
	}
	rows, _, err := readTable(t, highlevel, s, &accounts[0], "deals", "deal_id", "closed_at", "is_won", "amount", "pipeline", "stage", "owner")
	equal(t, rows, err, "o1 2026-01-07 04:55:17 true 500 Vendas Proposta u", "o2 <nil> false <nil> Vendas Proposta <nil>")
	rows, _, err = readTable(t, highlevel, s, &accounts[0], "contacts", "contact_id", "tags", "contact_name")
	equal(t, rows, err, "c1 vip, novo bia lima")
}
