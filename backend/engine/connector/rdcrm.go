package connector

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const (
	rdAPI   = "https://api.rd.services"
	rdLogin = "https://accounts.rdstation.com/oauth/authorize"
)

// rdCRM has an app of its own: the ones of RD Station are for one product each.
var rdCRM = &lister{
	spec: Spec{
		Name: "rd_crm", Title: "RD Station CRM", Category: CRM, Version: "v2", Docs: "https://developers.rdstation.com/reference/crm-v2-introduction",
		Auth: Auth{OAuth: &OAuth{
			App: "rd_crm", Authorize: rdLogin, Token: rdAPI + "/oauth2/token", Lasts: 14 * 24 * time.Hour,
			WritesToo: true,
		}, Asks: []Ask{{http.MethodGet, rdAPI, "/crm/v2/*"}, {http.MethodGet, rdAPI, "/crm/v2/pipelines/*/stages"}}},
		// The service takes 120.
		Limits: []Limit{{Requests: 100, Per: time.Minute}}, Hours: 1,
	},
	who: func(ctx context.Context, s *Session) (*Identity, error) {
		_, err := s.Ask(ctx, rdCall(s, "/pipelines", url.Values{"page[size]": {"1"}}))

		return &Identity{}, err // the service does not say whose the account is
	},
	accounts: func(ctx context.Context, s *Session) ([]Account, error) {
		// The first person of the account is what it has that lasts.
		first, id := "", ""
		_, err := s.Each(ctx, rdCall(s, "/users", nil), "data", rdPages, "", func(_ any, people []any) (bool, error) {
			for _, person := range people {
				if since := plain(At(person, "created_at")); id == "" || since < first {
					first, id = since, plain(At(person, "id"))
				}
			}

			return true, nil
		})
		if err != nil || id == "" {
			return nil, err
		}

		return []Account{{ID: id, Name: "RD Station CRM", Currency: "BRL", Timezone: zones["BR"]}}, nil
	},
	feeds: []feed{{
		Table: Table{Name: "deals", Mode: Changed, Key: []string{"deal_id"}, Columns: []Column{
			{Name: "deal_id", Type: Text, From: "id"}, {Name: "created_at", Type: Moment}, {Name: "updated_at", Type: Moment}, {Name: "closed_at", Type: Moment},
			{Name: "expected_close_date", Type: Date}, {Name: "status", Type: Text}, {Name: "is_won", Type: Boolean}, {Name: "is_lost", Type: Boolean},
			{Name: "amount", Type: Number, Money: true, From: "total_price"}, {Name: "one_time_amount", Type: Number, Money: true, From: "one_time_price"},
			{Name: "recurring_amount", Type: Number, Money: true, From: "recurrence_price"},
			{Name: "pipeline", Type: Text}, {Name: "stage", Type: Text}, {Name: "owner", Type: Text}, {Name: "source", Type: Text}, {Name: "campaign", Type: Text},
			{Name: "lost_reason", Type: Text}, {Name: "contact_id", Type: Text, From: "contact_ids.0"}, {Name: "company_id", Type: Text, From: "organization_id"},
			{Name: "deal_name", Type: Text, From: "name", Personal: true},
		}},
		changes: rdChanged("/deals"), records: "data",
		made: values{"is_won": oneOf("status", "won"), "is_lost": oneOf("status", "lost")},
		learn: func(ctx context.Context, s *Session, r *Request) (values, error) {
			list := func(id, path string) func() (string, map[string]string, error) {
				return func() (string, map[string]string, error) {
					names, err := namesOf(ctx, s, rdCall(s, path, nil), "data", rdPages, field("name"))

					return id, names, err
				}
			}

			return learned(r, map[string]func() (string, map[string]string, error){
				"pipeline": list("pipeline_id", "/pipelines"), "owner": list("owner_id", "/users"), "source": list("source_id", "/sources"),
				"campaign": list("campaign_id", "/campaigns"), "lost_reason": list("lost_reason_id", "/lost_reasons"),
				"stage": func() (string, map[string]string, error) {
					stages := map[string]string{}
					_, err := s.Each(ctx, rdCall(s, "/pipelines", nil), "data", rdPages, "", func(_ any, pipelines []any) (bool, error) {
						for _, pipeline := range pipelines {
							names, err := namesOf(ctx, s, rdCall(s, "/pipelines/"+url.PathEscape(plain(At(pipeline, "id")))+"/stages", nil), "data", rdPages, field("name"))
							if err != nil {
								return false, err
							}
							for id, name := range names {
								stages[id] = name
							}
						}

						return true, nil
					})

					return "stage_id", stages, err
				},
			})
		},
	}, {
		Table: Table{Name: "contacts", Mode: Changed, Key: []string{"contact_id"}, Columns: []Column{
			{Name: "contact_id", Type: Text, From: "id"}, {Name: "created_at", Type: Moment}, {Name: "updated_at", Type: Moment},
			{Name: "job_title", Type: Text}, {Name: "company_id", Type: Text, From: "organization_id"},
			{Name: "contact_name", Type: Text, From: "name", Personal: true}, {Name: "contact_email", Type: Text, From: "emails.0.email", Personal: true},
			{Name: "contact_phone", Type: Text, From: "phones.0.phone", Personal: true},
		}},
		changes: rdChanged("/contacts"), records: "data",
	}},
}

var rdPages = Paging{Kind: ByPage, Param: "page[number]", SizeParam: "page[size]", Size: 100, First: 1}

func rdCall(s *Session, path string, query url.Values) *Call {
	return &Call{URL: s.Base(rdAPI) + "/crm/v2" + path, Query: query, Sign: s.Bearer}
}

func rdChanged(path string) *changes {
	const size = 100

	return &changes{field: "updated_at", size: size, call: func(s *Session, _ *Request, since time.Time, page int) *Call {
		query := url.Values{"sort[updated_at]": {"asc"}, "page[size]": {strconv.Itoa(size)}, "page[number]": {strconv.Itoa(page + 1)}}
		if !since.IsZero() {
			query.Set("filter", `updated_at:>="`+since.UTC().Format(time.DateTime)+`"`)
		}

		return rdCall(s, path, query)
	}}
}
