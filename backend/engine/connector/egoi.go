package connector

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const egoiAPI = "https://api.egoiapp.com"

var egoi = &lister{
	spec: Spec{
		Name: "egoi", Title: "E-goi", Category: Email, Version: "V3", Docs: "https://developers.e-goi.com/api/v3/",
		// The service says in each answer how many are left, and not here. There is a request for each e-mail.
		Auth: Auth{Fields: typed("token!")}, Limits: []Limit{{Requests: 60, Per: time.Minute}}, Hours: 3,
	},
	who: func(ctx context.Context, s *Session) (*Identity, error) {
		account, err := s.Ask(ctx, egoiCall(s, "/my-account", nil))
		if err != nil {
			return nil, err
		}

		return &Identity{ID: plain(At(account, "general_info.client_id")), Name: plain(At(account, "general_info.name"))}, nil
	},
	accounts: func(ctx context.Context, s *Session) ([]Account, error) {
		account, err := s.Ask(ctx, egoiCall(s, "/my-account", nil))
		if err != nil {
			return nil, err
		}

		return []Account{{
			ID: plain(At(account, "general_info.client_id")), Name: plain(At(account, "general_info.name")), Currency: plain(At(account, "balance_info.currency")),
			Timezone: zones[strings.ToUpper(plain(At(account, "billing_info.country.country_code")))],
		}}, nil
	},
	feeds: []feed{{
		Table: Table{Name: "mailings", Mode: Window, Date: "date", Key: []string{"mailing_id"}, Again: 30, History: 365, Part: 90, Columns: append(mailed(
			Column{Name: "date", Type: Date, From: "^start_date"}, []Column{
				{Name: "mailing_id", Type: Text, From: "^campaign_hash"}, {Name: "mailing", Type: Text, From: "^internal_name"}, {Name: "subject", Type: Text, From: "^title"},
				{Name: "sent_at", Type: Moment, From: "^start_date"}, {Name: "list_id", Type: Text, From: "^list_id"}, {Name: "automation_id", Type: Text, From: "^automation_id", Rare: true},
			},
			"recipients", "overall.sends", "delivered", "", "opens", "overall.opens", "unique_opens", "overall.unique_opens", "clicks", "overall.clicks",
			"unique_clicks", "overall.unique_clicks", "bounces", "", "unsubscribes", "overall.unsubscriptions", "spam_reports", "overall.complaints", "orders_count", "overall.orders",
		), Column{Name: "revenue", Type: Number, Money: true, From: "overall.revenue"})},
		calls: func(s *Session, r *Request) []*Call {
			first, last := edges(r)

			return []*Call{egoiCall(s, "/campaigns", url.Values{
				"channel": {"email"}, "status": {"sent"}, "start_date_min": {first.Format(time.DateTime)}, "start_date_max": {last.Format(time.DateTime)},
				"order_by": {"created"}, "order": {"asc"},
			})}
		},
		records: "items", paging: Paging{Kind: ByOffset, Param: "offset", SizeParam: "limit", Size: 100, Count: "total_items"},
		items: func(ctx context.Context, s *Session, record any) ([]any, error) {
			report, err := s.Ask(ctx, egoiCall(s, "/reports/email/"+url.PathEscape(plain(At(record, "campaign_hash"))), nil))
			if err != nil && !Is(err, Missing) {
				return nil, err
			}

			return []any{report}, nil // an e-mail without a report has no numbers, and not zeros
		},
		made: values{"bounces": sum("overall.hard_bounces", "overall.soft_bounces"), "delivered": less("overall.sends", "overall.hard_bounces", "overall.soft_bounces")},
	}},
}

func egoiCall(s *Session, path string, query url.Values) *Call {
	return &Call{URL: s.Base(egoiAPI) + path, Query: query, Sign: func(r *http.Request) { r.Header.Set("Apikey", strings.TrimSpace(s.Fields["token"])) }}
}
