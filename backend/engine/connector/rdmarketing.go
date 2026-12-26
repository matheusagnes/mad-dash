package connector

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// rdPast is how far the numbers go for a customer of the plan Pro. The one above it has no end,
// and gets the older days with "read a period again".
const rdPast = 44

var rdMarketing = &lister{
	spec: Spec{
		Name: "rd_marketing", Title: "RD Station Marketing", Category: Email, Version: "2.0", Docs: "https://developers.rdstation.com/reference/estatisticas",
		Auth: Auth{OAuth: &OAuth{
			App: "rd_marketing", Authorize: rdAPI + "/auth/dialog", Token: rdAPI + "/auth/token", JSON: true,
			WritesToo: true,
		}, Asks: []Ask{{http.MethodGet, rdAPI, "/platform/analytics/*"}}},
		Limits: []Limit{{Requests: 100, Per: time.Minute}}, Hours: 1,
	},
	who: func(ctx context.Context, s *Session) (*Identity, error) {
		id, err := rdAccount(ctx, s)

		return &Identity{ID: id}, err
	},
	accounts: func(ctx context.Context, s *Session) ([]Account, error) {
		id, err := rdAccount(ctx, s)
		if err != nil {
			return nil, err
		}

		return []Account{{ID: id, Name: "RD Station Marketing", Currency: "BRL", Timezone: zones["BR"]}}, nil
	},
	feeds: []feed{{
		Table: Table{Name: "mailings", Mode: Window, Date: "date", Key: []string{"mailing_id"}, Again: 30, History: rdPast, Part: 30, Columns: mailed(
			Column{Name: "date", Type: Date, From: "send_at"}, []Column{
				{Name: "mailing_id", Type: Text, From: "campaign_id"}, {Name: "mailing", Type: Text, From: "campaign_name"}, {Name: "sent_at", Type: Moment, From: "send_at"},
			},
			"recipients", "contacts_count", "delivered", "email_delivered_count", "unique_opens", "email_opened_count", "unique_clicks", "email_clicked_count",
			"bounces", "email_bounced_count", "dropped", "email_dropped_count", "unsubscribes", "email_unsubscribed_count", "spam_reports", "email_spam_reported_count",
		)},
		calls: rdNumbers("emails", nil), records: "emails", paging: Paging{Kind: OnePage},
	}, {
		Table: Table{Name: "funnel", Mode: Window, Date: "date", Key: []string{"date"}, Again: 30, History: rdPast, Part: 30, Columns: []Column{
			{Name: "date", Type: Date, From: "reference_day"}, {Name: "visitors", Type: Integer, From: "visitors_count"}, {Name: "leads", Type: Integer, From: "contacts_count"},
			{Name: "qualified_leads", Type: Integer, From: "qualified_contacts_count"}, {Name: "opportunities", Type: Integer, From: "opportunities_count"},
			{Name: "sales_count", Type: Integer},
		}},
		calls: rdNumbers("funnel", url.Values{"grouped_by": {"daily"}}), records: "funnel", paging: Paging{Kind: OnePage},
	}, {
		// The rest is one number for the whole period that was asked for, so each day is asked alone.
		Table: Table{Name: "conversion_pages", Mode: Window, Date: "date", Key: []string{"date", "page_id"}, Again: 3, History: rdPast, Part: 1, Columns: []Column{
			{Name: "date", Type: Date}, {Name: "page_id", Type: Text, From: "asset_id"}, {Name: "page", Type: Text, From: "asset_identifier"}, {Name: "format", Type: Text, From: "asset_type"},
			{Name: "visits", Type: Integer, From: "visits_count"}, {Name: "conversions", Type: Integer, From: "conversions_count"},
		}},
		calls: rdNumbers("conversions", nil), records: "conversions", paging: Paging{Kind: OnePage}, learn: onItsDay,
	}, {
		Table: Table{Name: "automation_mailings", Mode: Window, Date: "date", Key: []string{"date", "mailing_id"}, Again: 7, History: rdPast, Part: 1, Columns: mailed(
			Column{Name: "date", Type: Date}, []Column{
				{Name: "automation_id", Type: Text, From: "workflow_id"}, {Name: "automation", Type: Text, From: "workflow_name"},
				{Name: "mailing_id", Type: Text, From: "workflow_action_id"}, {Name: "mailing", Type: Text, From: "email_name"},
			},
			"delivered", "email_delivered_count", "unique_opens", "email_opened_unique_count", "unique_clicks", "email_clicked_unique_count",
			"bounces", "email_bounced_unique_count", "dropped", "email_dropped_count", "unsubscribes", "email_unsubscribed_count", "spam_reports", "email_spam_reported_count",
		)},
		calls: rdNumbers("workflow_emails", nil), records: "workflow_email_statistics", paging: Paging{Kind: OnePage}, learn: onItsDay,
	}},
}

// onItsDay gives the day of the question to rows that do not say it.
func onItsDay(_ context.Context, _ *Session, r *Request) (values, error) {
	day := Day(r.Since)

	return values{r.Table.Date: func(_, _ any) any { return day }}, nil
}

func rdNumbers(of string, fixed url.Values) func(*Session, *Request) []*Call {
	return func(s *Session, r *Request) []*Call {
		query := url.Values{"start_date": {Day(r.Since)}, "end_date": {Day(r.Until.AddDate(0, 0, -1))}}
		for name, value := range fixed {
			query[name] = value
		}

		return []*Call{{URL: s.Base(rdAPI) + "/platform/analytics/" + of, Query: query, Sign: s.Bearer}}
	}
}

// rdAccount finds whose the access is in the numbers of a day, which every answer has.
func rdAccount(ctx context.Context, s *Session) (string, error) {
	day := time.Now().AddDate(0, 0, -2)
	answer, err := s.Ask(ctx, rdNumbers("funnel", nil)(s, &Request{Since: day, Until: day.AddDate(0, 0, 1)})[0])

	return plain(At(answer, "account_id")), err
}
