package connector

import (
	"context"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var activeCampaign = &lister{
	spec: Spec{
		Name: "activecampaign", Title: "ActiveCampaign", Category: Email, Version: "3", Docs: "https://developers.activecampaign.com/reference/list-all-campaigns",
		// Each customer has an address, and the service asks not to guess it.
		Auth:   Auth{Fields: append([]Field{{Name: "url", Address: true, Required: true}}, typed("token!")...)},
		Limits: []Limit{{Requests: 4, Per: time.Second}}, Hours: 1,
	},
	who: func(ctx context.Context, s *Session) (*Identity, error) {
		_, err := s.Ask(ctx, activeCall(s, "/users/me"))

		return &Identity{ID: siteOf(s.Fields["url"]), Name: siteOf(s.Fields["url"])}, err
	},
	accounts: func(_ context.Context, s *Session) ([]Account, error) {
		site := siteOf(s.Fields["url"])

		return []Account{{ID: site, Name: site}}, nil
	},
	feeds: []feed{{
		// It is read whole: the e-mails of an automation go on being sent, on no day in particular, and the
		// service does not list by when they change.
		Table: Table{Name: "mailings", Mode: Whole, Key: []string{"mailing_id"}, Columns: mailed(
			Column{Name: "date", Type: Date, From: "sdate"}, []Column{
				{Name: "mailing_id", Type: Text, From: "id"}, {Name: "mailing", Type: Text, From: "name"}, {Name: "sent_at", Type: Moment, From: "sdate"},
				{Name: "mailing_type", Type: Text, From: "type"},
			},
			"recipients", "send_amt", "delivered", "", "opens", "opens", "unique_opens", "uniqueopens", "clicks", "linkclicks", "unique_clicks", "subscriberclicks",
			"bounces", "", "unsubscribes", "unsubscribes", "replies", "replies",
		)},
		calls: activeList("/campaigns", "", url.Values{"orders[cdate]": {"ASC"}}), records: "campaigns", paging: activePages,
		items: func(_ context.Context, _ *Session, record any) ([]any, error) {
			if sent := plain(At(record, "send_amt")); sent == "" || sent == "0" {
				return nil, nil // a draft
			}

			return []any{record}, nil
		},
		made: values{"bounces": sum("hardbounces", "softbounces"), "delivered": less("send_amt", "hardbounces", "softbounces")},
	}, {
		Table: Table{Name: "automations", Mode: Whole, Key: []string{"automation_id"}, Columns: []Column{
			{Name: "automation_id", Type: Text, From: "id"}, {Name: "automation", Type: Text, From: "name"}, {Name: "created_at", Type: Moment, From: "cdate"},
			{Name: "updated_at", Type: Moment, From: "mdate"}, {Name: "is_active", Type: Boolean}, {Name: "entered", Type: Integer}, {Name: "exited", Type: Integer},
		}},
		calls: activeList("/automations", "", nil), records: "automations", paging: activePages,
		made: values{"is_active": oneOf("status", "1")},
	}, {
		Table: Table{Name: "deals", Mode: Changed, Key: []string{"deal_id"}, Columns: []Column{
			{Name: "deal_id", Type: Text, From: "id"}, {Name: "created_at", Type: Moment, From: "cdate"}, {Name: "updated_at", Type: Moment, From: "mdate"},
			{Name: "status", Type: Text}, {Name: "is_won", Type: Boolean}, {Name: "is_lost", Type: Boolean},
			{Name: "amount", Type: Number, Money: true, From: "value", Divide: 100}, {Name: "currency", Type: Text},
			{Name: "pipeline", Type: Text}, {Name: "stage", Type: Text}, {Name: "owner", Type: Text},
			{Name: "contact_id", Type: Text, From: "contact"}, {Name: "company_id", Type: Text, From: "account"}, {Name: "deal_name", Type: Text, From: "title", Personal: true},
		}},
		calls: activeList("/deals", "filters[updated_after]", url.Values{"orders[cdate]": {"ASC"}}), records: "deals", paging: activePages,
		made: values{
			"is_won": oneOf("status", "1"), "is_lost": oneOf("status", "2"), "status": named("status", map[string]string{"0": "open", "1": "won", "2": "lost"}),
			"currency": func(_, item any) any { return orNothing(strings.ToUpper(plain(At(item, "currency")))) },
		},
		learn: func(ctx context.Context, s *Session, r *Request) (values, error) {
			list := func(id, path, records string, name func(any) string) func() (string, map[string]string, error) {
				return func() (string, map[string]string, error) {
					names, err := namesOf(ctx, s, activeCall(s, path), records, activePages, name)

					return id, names, err
				}
			}

			return learned(r, map[string]func() (string, map[string]string, error){
				"pipeline": list("group", "/dealGroups", "dealGroups", field("title")), "stage": list("stage", "/dealStages", "dealStages", field("title")),
				"owner": list("owner", "/users", "users", func(person any) string {
					return strings.TrimSpace(plain(At(person, "firstName")) + " " + plain(At(person, "lastName")))
				}),
			})
		},
	}},
}

var activePages = Paging{Kind: ByOffset, Param: "offset", SizeParam: "limit", Size: 100, Count: "meta.total"}

func activeCall(s *Session, path string) *Call {
	address, _, _ := strings.Cut(strings.TrimSpace(s.Fields["url"]), "/api/")

	return &Call{URL: strings.TrimRight(address, "/") + "/api/3" + path, Sign: func(r *http.Request) { r.Header.Set("Api-Token", strings.TrimSpace(s.Fields["token"])) }}
}

func activeList(path, since string, fixed url.Values) func(*Session, *Request) []*Call {
	return ask(activeCall, path, since, time.RFC3339, maps.Clone(fixed))
}
