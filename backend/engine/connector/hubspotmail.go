package connector

import (
	"net/url"
	"time"
)

// hubspotMarketing reads through the same kind of token as the CRM, with one more permission.
var hubspotMarketing = &lister{
	spec: Spec{
		Name: "hubspot_marketing", Title: "HubSpot Marketing", Category: Email, Version: hubspotDate,
		Docs: "https://developers.hubspot.com/docs/api-reference/latest/marketing/marketing-emails/get-emails",
		Auth: Auth{Fields: typed("token!")}, Limits: []Limit{{Requests: 9, Per: time.Second}}, Hours: 1,
	},
	who: hubspotWho, accounts: hubspotAccounts,
	feeds: []feed{{
		// Whole, because the e-mails of an automation go on being sent long after they were published.
		Table: Table{Name: "mailings", Mode: Whole, Key: []string{"mailing_id"}, Columns: mailed(
			Column{Name: "date", Type: Date, From: "publishDate"}, []Column{
				{Name: "mailing_id", Type: Text, From: "id"}, {Name: "mailing", Type: Text, From: "name"}, {Name: "subject", Type: Text}, {Name: "sent_at", Type: Moment, From: "publishDate"},
				{Name: "mailing_type", Type: Text, From: "type"}, {Name: "campaign", Type: Text, From: "campaignName", Rare: true},
			},
			"recipients", "stats.counters.sent", "delivered", "stats.counters.delivered", "unique_opens", "stats.counters.open", "unique_clicks", "stats.counters.click",
			"bounces", "stats.counters.bounce", "unsubscribes", "stats.counters.unsubscribed", "spam_reports", "stats.counters.spamreport", "replies", "stats.counters.reply",
		)},
		calls: func(s *Session, _ *Request) []*Call {
			call := hubspotCall(s, "/marketing/emails/"+hubspotDate)
			call.Query = url.Values{"includeStats": {"true"}, "isPublished": {"true"}, "sort": {"createdAt"}}

			return []*Call{call}
		},
		records: "results", paging: Paging{Kind: ByCursor, Param: "after", SizeParam: "limit", Size: 100, Next: "paging.next.after"},
	}},
}
