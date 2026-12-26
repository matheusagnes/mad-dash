package connector

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const mailchimpAPI = "https://{place}.api.mailchimp.com/3.0"

var mailchimp = &lister{
	spec: Spec{
		Name: "mailchimp", Title: "Mailchimp", Category: Email, Version: "3.0", Docs: "https://mailchimp.com/developer/marketing/api/reports/list-campaign-reports/",
		// The service only limits how many are open at the same time, which is ten.
		Auth: Auth{Fields: typed("token!")}, Limits: []Limit{{Requests: 120, Per: time.Minute}}, Hours: 1,
	},
	who: func(ctx context.Context, s *Session) (*Identity, error) {
		account, err := s.Ask(ctx, mailchimpCall(s, "/", nil))
		if err != nil {
			return nil, err
		}

		return &Identity{ID: plain(At(account, "account_id")), Name: plain(At(account, "account_name"))}, nil
	},
	accounts: func(ctx context.Context, s *Session) ([]Account, error) {
		account, err := s.Ask(ctx, mailchimpCall(s, "/", nil))
		if err != nil {
			return nil, err
		}

		return []Account{{ID: plain(At(account, "account_id")), Name: plain(At(account, "account_name")), Timezone: plain(At(account, "account_timezone"))}}, nil
	},
	feeds: []feed{{
		Table: Table{Name: "mailings", Mode: Window, Date: "date", Key: []string{"mailing_id"}, Again: 30, History: 730, Part: 180, Columns: append(mailed(
			Column{Name: "date", Type: Date, From: "send_time"}, []Column{
				{Name: "mailing_id", Type: Text, From: "id"}, {Name: "mailing", Type: Text, From: "campaign_title"}, {Name: "subject", Type: Text, From: "subject_line"},
				{Name: "sent_at", Type: Moment, From: "send_time"}, {Name: "list_id", Type: Text}, {Name: "list", Type: Text, From: "list_name"},
			},
			"recipients", "emails_sent", "delivered", "", "opens", "opens.opens_total", "unique_opens", "opens.unique_opens", "clicks", "clicks.clicks_total",
			"unique_clicks", "clicks.unique_subscriber_clicks", "bounces", "", "unsubscribes", "unsubscribed", "spam_reports", "abuse_reports", "orders_count", "ecommerce.total_orders",
		), Column{Name: "revenue", Type: Number, From: "ecommerce.total_revenue"}, Column{Name: "currency", Type: Text, From: "ecommerce.currency_code", Rare: true})},
		calls: func(s *Session, r *Request) []*Call {
			first, last := edges(r)

			return []*Call{mailchimpCall(s, "/reports", url.Values{"since_send_time": {first.Format(time.RFC3339)}, "before_send_time": {last.Add(time.Second).Format(time.RFC3339)}})}
		},
		records: "reports", paging: mailchimpPages,
		made: values{
			"bounces":   sum("bounces.hard_bounces", "bounces.soft_bounces", "bounces.syntax_errors"),
			"delivered": less("emails_sent", "bounces.hard_bounces", "bounces.soft_bounces", "bounces.syntax_errors"),
		},
	}, {
		Table: Table{Name: "email_lists", Mode: Daily, Date: "date", Key: []string{"date", "list_id"}, Columns: []Column{
			{Name: "date", Type: Date}, {Name: "list_id", Type: Text, From: "id"}, {Name: "list", Type: Text, From: "name"},
			{Name: "subscribers", Type: Integer, From: "stats.member_count"}, {Name: "left_the_list", Type: Integer, From: "stats.unsubscribe_count"},
			{Name: "cleaned", Type: Integer, From: "stats.cleaned_count"},
		}},
		calls: func(s *Session, _ *Request) []*Call { return []*Call{mailchimpCall(s, "/lists", nil)} }, records: "lists", paging: mailchimpPages,
	}},
}

var mailchimpPages = Paging{Kind: ByOffset, Param: "offset", SizeParam: "count", Size: 500, Count: "total_items"}

// mailchimpPlace is where the account is, which is the end of its key.
var mailchimpPlace = regexp.MustCompile(`-([a-z]{2,5}[0-9]{1,4})$`)

func mailchimpCall(s *Session, path string, query url.Values) *Call {
	key := strings.TrimSpace(s.Fields["token"])
	address := s.Base(mailchimpAPI)
	if found := mailchimpPlace.FindStringSubmatch(key); found != nil {
		address = strings.Replace(address, "{place}", found[1], 1)
	}

	return &Call{URL: address + path, Query: query, Sign: func(r *http.Request) { r.SetBasicAuth("mad-dash", key) }}
}
