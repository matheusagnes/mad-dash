package connector

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const callrailAPI = "https://api.callrail.com/v3"

func callrailCall(s *Session, path string, query url.Values) *Call {
	return &Call{URL: s.Base(callrailAPI) + path, Query: query, Sign: func(r *http.Request) {
		r.Header.Set("Authorization", `Token token="`+strings.TrimSpace(s.Fields["token"])+`"`)
	}}
}

func callrailPages() Paging {
	return Paging{Kind: ByPage, Param: "page", SizeParam: "per_page", Size: 250, First: 1, Total: "total_pages"}
}

// callrail reads the calls to the numbers of a company. What was said and the recordings stay there.
var callrail = &lister{
	spec: Spec{
		Name: "callrail", Title: "CallRail", Category: Calls, Version: "v3", Docs: "https://apidocs.callrail.com/#listing-all-calls",
		Auth: Auth{Fields: typed("token!")}, Limits: []Limit{{Requests: 900, Per: time.Hour}, {Requests: 9000, Per: 24 * time.Hour}}, Hours: 1,
	},
	who: func(ctx context.Context, s *Session) (*Identity, error) {
		answer, err := s.Ask(ctx, callrailCall(s, "/a.json", nil))
		if err != nil {
			return nil, err
		}
		if plain(At(answer, "accounts.0.id")) == "" {
			return nil, fail(Missing, "accounts")
		}

		return &Identity{ID: plain(At(answer, "accounts.0.id")), Name: plain(At(answer, "accounts.0.name"))}, nil
	},
	accounts: func(ctx context.Context, s *Session) ([]Account, error) {
		var accounts []Account
		_, err := s.Each(ctx, callrailCall(s, "/a.json", nil), "accounts", callrailPages(), "", func(_ any, records []any) (bool, error) {
			for _, one := range records {
				accounts = append(accounts, Account{ID: plain(At(one, "id")), Name: plain(At(one, "name"))})
			}

			return true, nil
		})

		return accounts, err
	},
	feeds: []feed{{
		// The lead of a call is judged for some days after it.
		Table: Table{Name: "calls", Mode: Window, Date: "date", Key: []string{"call_id"}, Again: 30, History: 395, Part: 30, Columns: []Column{
			{Name: "date", Type: Date}, {Name: "started_at", Type: Moment, From: "start_time"}, {Name: "call_id", Type: Text, From: "id"},
			{Name: "direction", Type: Text}, {Name: "is_answered", Type: Boolean, From: "answered"}, {Name: "is_first_call", Type: Boolean, From: "first_call"},
			{Name: "has_voicemail", Type: Boolean, From: "voicemail"}, {Name: "duration_seconds", Type: Integer, From: "duration"},
			{Name: "source", Type: Text, From: "source_name"}, {Name: "campaign", Type: Text}, {Name: "lead_status", Type: Text}, {Name: "company", Type: Text, From: "company_name"},
			{Name: "region", Type: Text, From: "customer_state"}, {Name: "city", Type: Text, From: "customer_city"}, {Name: "country", Type: Text, From: "customer_country"},
			{Name: "tracking_number", Type: Text, From: "tracking_phone_number"},
			{Name: "customer_name", Type: Text, From: "customer_name", Personal: true}, {Name: "customer_phone", Type: Text, From: "customer_phone_number", Personal: true},
			{Name: "agent_email", Type: Text, From: "agent_email", Personal: true},
		}},
		calls: func(s *Session, r *Request) []*Call {
			return []*Call{callrailCall(s, "/a/"+url.PathEscape(r.Account.ID)+"/calls.json", url.Values{
				"start_date": {Day(r.Since)}, "end_date": {Day(r.Until.AddDate(0, 0, -1))}, "sort": {"start_time"}, "order": {"asc"},
				"fields": {"agent_email,campaign,company_name,first_call,lead_status,source_name"},
			})}
		},
		records: "calls", paging: callrailPages(),
		// The time comes with the offset of the account, whose day it is of.
		made: values{"date": func(record, _ any) any {
			day, _, _ := strings.Cut(plain(At(record, "start_time")), "T")

			return orNothing(day)
		}},
	}},
}
