package connector

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

const (
	pipedriveAPI = "https://api.pipedrive.com/api/v2"
	pipedriveOld = "https://api.pipedrive.com/v1" // still the only one with the people of the company
)

var pipedrive = &lister{
	spec: Spec{
		Name: "pipedrive", Title: "Pipedrive", Category: CRM, Version: "v2", Docs: "https://developers.pipedrive.com/docs/api/v1/Deals#getDeals",
		Auth: Auth{Fields: typed("token!")}, Limits: []Limit{{Requests: 15, Per: 2 * time.Second}}, Hours: 1,
	},
	who: func(ctx context.Context, s *Session) (*Identity, error) {
		me, err := s.Ask(ctx, pipedriveCall(s, pipedriveOld, "/users/me"))
		if err != nil {
			return nil, err
		}

		return &Identity{ID: plain(At(me, "data.company_id")), Name: plain(At(me, "data.company_name"))}, nil
	},
	accounts: func(ctx context.Context, s *Session) ([]Account, error) {
		me, err := s.Ask(ctx, pipedriveCall(s, pipedriveOld, "/users/me"))
		if err != nil {
			return nil, err
		}
		me = At(me, "data")

		return []Account{{
			ID: plain(At(me, "company_id")), Name: plain(At(me, "company_name")), Timezone: plain(At(me, "timezone_name")),
		}}, nil
	},
	feeds: []feed{{
		Table: Table{Name: "deals", Mode: Changed, Key: []string{"deal_id"}, Columns: []Column{
			{Name: "deal_id", Type: Text, From: "id"}, {Name: "created_at", Type: Moment, From: "add_time"}, {Name: "updated_at", Type: Moment, From: "update_time"},
			{Name: "closed_at", Type: Moment, From: "close_time"}, {Name: "won_at", Type: Moment, From: "won_time"}, {Name: "stage_changed_at", Type: Moment, From: "stage_change_time"},
			{Name: "expected_close_date", Type: Date}, {Name: "status", Type: Text}, {Name: "is_won", Type: Boolean}, {Name: "is_lost", Type: Boolean},
			{Name: "amount", Type: Number, Money: true, From: "value"}, {Name: "currency", Type: Text},
			{Name: "pipeline", Type: Text}, {Name: "stage", Type: Text}, {Name: "owner", Type: Text},
			{Name: "source", Type: Text, From: "origin"}, {Name: "lost_reason", Type: Text}, {Name: "contact_id", Type: Text, From: "person_id"},
			{Name: "company_id", Type: Text, From: "org_id"}, {Name: "deal_name", Type: Text, From: "title", Personal: true},
		}},
		calls: pipedriveChanged("/deals"), records: "data", paging: pipedrivePages,
		made: values{"is_won": oneOf("status", "won"), "is_lost": oneOf("status", "lost")},
		learn: func(ctx context.Context, s *Session, r *Request) (values, error) {
			return learned(r, map[string]func() (string, map[string]string, error){
				"pipeline": func() (string, map[string]string, error) {
					names, err := namesOf(ctx, s, pipedriveCall(s, pipedriveAPI, "/pipelines"), "data", pipedrivePages, field("name"))

					return "pipeline_id", names, err
				},
				"stage": func() (string, map[string]string, error) {
					names, err := namesOf(ctx, s, pipedriveCall(s, pipedriveAPI, "/stages"), "data", pipedrivePages, field("name"))

					return "stage_id", names, err
				},
				"owner": func() (string, map[string]string, error) { return pipedriveOwners(ctx, s) },
			})
		},
	}, {
		Table: Table{Name: "contacts", Mode: Changed, Key: []string{"contact_id"}, Columns: []Column{
			{Name: "contact_id", Type: Text, From: "id"}, {Name: "created_at", Type: Moment, From: "add_time"}, {Name: "updated_at", Type: Moment, From: "update_time"},
			{Name: "owner", Type: Text}, {Name: "company_id", Type: Text, From: "org_id"}, {Name: "job_title", Type: Text, Rare: true},
			{Name: "contact_name", Type: Text, From: "name", Personal: true}, {Name: "contact_email", Type: Text, From: "emails.0.value", Personal: true},
			{Name: "contact_phone", Type: Text, From: "phones.0.value", Personal: true},
		}},
		calls: pipedriveChanged("/persons"), records: "data", paging: pipedrivePages,
		learn: func(ctx context.Context, s *Session, r *Request) (values, error) {
			return learned(r, map[string]func() (string, map[string]string, error){
				"owner": func() (string, map[string]string, error) { return pipedriveOwners(ctx, s) },
			})
		},
	}},
}

var pipedrivePages = Paging{Kind: ByCursor, Param: "cursor", SizeParam: "limit", Size: 500, Next: "additional_data.next_cursor"}

func pipedriveCall(s *Session, base, path string) *Call {
	return &Call{URL: s.Base(base) + path, Sign: func(r *http.Request) { r.Header.Set("x-api-token", s.Fields["token"]) }}
}

func pipedriveChanged(path string) func(*Session, *Request) []*Call {
	return ask(func(s *Session, path string) *Call { return pipedriveCall(s, pipedriveAPI, path) }, path,
		"updated_since", "2006-01-02T15:04:05Z", url.Values{"sort_by": {"update_time"}, "sort_direction": {"asc"}})
}

func pipedriveOwners(ctx context.Context, s *Session) (string, map[string]string, error) {
	names, err := namesOf(ctx, s, pipedriveCall(s, pipedriveOld, "/users"), "data", Paging{Kind: OnePage}, field("name"))

	return "owner_id", names, err
}

// learned writes ids of the service as names, only for the columns that somebody reads.
func learned(r *Request, lists map[string]func() (string, map[string]string, error)) (values, error) {
	found := values{}
	for column, list := range lists {
		if !r.Wants(column) {
			continue
		}
		path, names, err := list()
		if err != nil {
			return nil, err
		}
		found[column] = named(path, names)
	}

	return found, nil
}
