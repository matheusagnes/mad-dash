package connector

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const twilioAPI = "https://api.twilio.com"

func twilioCall(s *Session, path string, query url.Values) *Call {
	account := strings.TrimSpace(s.Fields["accountId"])

	return &Call{URL: s.Base(twilioAPI) + "/2010-04-01/Accounts/" + url.PathEscape(account) + path, Query: query, Sign: func(r *http.Request) {
		r.SetBasicAuth(strings.TrimSpace(s.Fields["keySid"]), strings.TrimSpace(s.Fields["keySecret"]))
	}}
}

var twilioPages = Paging{Kind: ByLink, Next: "next_page_uri", SizeParam: "PageSize", Size: 1000}

// twilioUses are the kinds of use that have no other one inside of them, so that they add up.
var twilioUses = []string{"calls", "calls-client", "calls-sip", "sms", "mms", "phonenumbers", "recordings", "transcriptions"}

// twilio reads what the calls and the messages of an account cost. What was said is never read.
var twilio = &lister{
	spec: Spec{
		Name: "twilio", Title: "Twilio", Category: Calls, Version: "2010-04-01", Docs: "https://www.twilio.com/docs/usage/api/usage-record",
		Auth: Auth{Fields: typed("accountId", "keySid", "keySecret!")}, Limits: []Limit{{Requests: 60, Per: time.Minute}}, Hours: 3,
	},
	who: func(ctx context.Context, s *Session) (*Identity, error) {
		account := strings.TrimSpace(s.Fields["accountId"])
		_, err := s.Ask(ctx, twilioCall(s, "/Usage/Records/Today.json", url.Values{"Category": {"totalprice"}}))
		if err != nil {
			return nil, err
		}

		return &Identity{ID: account, Name: account}, nil
	},
	accounts: func(ctx context.Context, s *Session) ([]Account, error) {
		account := strings.TrimSpace(s.Fields["accountId"])
		answer, err := s.Ask(ctx, twilioCall(s, "/Usage/Records/Today.json", url.Values{"Category": {"totalprice"}}))
		if err != nil {
			return nil, err
		}

		return []Account{{ID: account, Name: "Twilio " + account, Currency: strings.ToUpper(plain(At(answer, "usage_records.0.price_unit")))}}, nil
	},
	feeds: []feed{{
		Table: Table{Name: "totals", Mode: Window, Date: "date", Key: []string{"date"}, Again: 7, History: 395, Part: 30, Settles: 2, Columns: []Column{
			{Name: "date", Type: Date, From: "start_date"}, {Name: "spend", Type: Number, Money: true, From: "price"},
		}},
		calls: twilioDays("totalprice"), records: "usage_records", paging: twilioPages,
	}, {
		Table: Table{Name: "usage", Mode: Window, Date: "date", Key: []string{"date", "service"}, Again: 7, History: 395, Part: 30, Settles: 2, Columns: []Column{
			{Name: "date", Type: Date, From: "start_date"}, {Name: "service", Type: Text, From: "category"}, {Name: "uses", Type: Number, From: "count"},
			{Name: "spend", Type: Number, Money: true, From: "price"},
		}},
		calls: twilioDays(twilioUses...), records: "usage_records", paging: twilioPages,
	}},
}

func twilioDays(categories ...string) func(*Session, *Request) []*Call {
	return func(s *Session, r *Request) []*Call {
		calls := make([]*Call, len(categories))
		for i, category := range categories {
			calls[i] = twilioCall(s, "/Usage/Records/Daily.json", url.Values{
				"Category": {category}, "StartDate": {Day(r.Since)}, "EndDate": {Day(r.Until.AddDate(0, 0, -1))},
			})
		}

		return calls
	}
}
