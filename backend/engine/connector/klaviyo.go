package connector

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"app/engine/ordered"
)

const (
	klaviyoAPI  = "https://a.klaviyo.com/api"
	klaviyoDate = "2026-10-15" // the version, which goes in a header
	klaviyoJSON = "application/vnd.api+json"
)

var klaviyo = &lister{
	spec: Spec{
		Name: "klaviyo", Title: "Klaviyo", Category: Email, Version: klaviyoDate, Docs: "https://developers.klaviyo.com/en/reference/reporting_api_overview",
		// The reports take two in a minute and 225 in a day. The service says how long to wait.
		Auth: Auth{Fields: typed("token!")}, Limits: []Limit{{Requests: 100, Per: time.Minute}}, Hours: 1,
	},
	who: func(ctx context.Context, s *Session) (*Identity, error) {
		account, err := klaviyoAccount(ctx, s)

		return &Identity{ID: account.ID, Name: account.Name}, err
	},
	accounts: func(ctx context.Context, s *Session) ([]Account, error) {
		account, err := klaviyoAccount(ctx, s)

		return []Account{account}, err
	},
	feeds: []feed{{
		Table: Table{Name: "mailings", Mode: Window, Date: "date", Key: []string{"mailing_id", "channel"}, Again: 30, History: 720, Part: 360, Columns: append(mailed(
			Column{Name: "date", Type: Date}, []Column{
				{Name: "mailing_id", Type: Text, From: "groupings.campaign_message_id"}, {Name: "mailing", Type: Text}, {Name: "sent_at", Type: Moment},
				{Name: "channel", Type: Text, From: "groupings.send_channel"},
			}, klaviyoCounts...), klaviyoMoney...)},
		calls: klaviyoReport("campaign-values", "campaign_id", "campaign_message_id", "send_channel"), complete: klaviyoOrders,
		records: "data.attributes.results", paging: klaviyoPages,
		learn: func(ctx context.Context, s *Session, _ *Request) (values, error) {
			names, sent := map[string]any{}, map[string]any{}
			call := klaviyoCall(s, "/campaign-messages")
			call.Query = url.Values{"filter": {`equals(status,"sent")`}, "include": {"campaign"}, "page[size]": {"100"}}
			_, err := s.Each(ctx, call, "data", klaviyoPages, "", func(page any, messages []any) (bool, error) {
				campaigns := map[string]any{}
				included, _ := List(page, "included")
				for _, campaign := range included {
					campaigns[plain(At(campaign, "id"))] = At(campaign, "attributes.definition.name")
				}
				for _, message := range messages {
					id := plain(At(message, "id"))
					names[id], sent[id] = campaigns[plain(At(message, "relationships.campaign.data.id"))], klaviyoSent(message)
				}

				return true, nil
			})
			of := func(known map[string]any) func(record, item any) any {
				return func(record, _ any) any { return known[plain(At(record, "groupings.campaign_message_id"))] }
			}

			return values{"mailing": of(names), "sent_at": of(sent), "date": of(sent)}, err
		},
	}, {
		Table: Table{Name: "automation_mailings", Mode: Window, Date: "date", Key: []string{"date", "mailing_id", "channel"}, Again: 14, History: 360, Part: 60, Columns: append(mailed(
			Column{Name: "date", Type: Date}, []Column{
				{Name: "automation_id", Type: Text, From: "groupings.flow_id"}, {Name: "automation", Type: Text, From: "groupings.flow_name"},
				{Name: "mailing_id", Type: Text, From: "groupings.flow_message_id"}, {Name: "mailing", Type: Text, From: "groupings.flow_message_name"},
				{Name: "channel", Type: Text, From: "groupings.send_channel"},
			}, klaviyoCounts...), klaviyoMoney...)},
		calls: klaviyoReport("flow-series", "flow_id", "flow_name", "flow_message_id", "flow_message_name", "send_channel"), complete: klaviyoOrders,
		records: "data.attributes", paging: klaviyoPages, items: klaviyoDays,
	}},
}

var (
	klaviyoCounts = []string{
		"recipients", "statistics.recipients", "delivered", "statistics.delivered", "opens", "statistics.opens", "unique_opens", "statistics.opens_unique",
		"clicks", "statistics.clicks", "unique_clicks", "statistics.clicks_unique", "bounces", "statistics.bounced", "unsubscribes", "statistics.unsubscribes",
		"spam_reports", "statistics.spam_complaints", "orders_count", "statistics.conversions",
	}
	klaviyoMoney = []Column{{Name: "revenue", Type: Number, Money: true, From: "statistics.conversion_value"}}
	klaviyoPages = Paging{Kind: ByLink, Next: "links.next"}
)

func klaviyoCall(s *Session, path string) *Call {
	return &Call{
		URL: s.Base(klaviyoAPI) + path, Header: http.Header{"Revision": {klaviyoDate}, "Accept": {klaviyoJSON}, "Content-Type": {klaviyoJSON}},
		Sign: func(r *http.Request) {
			r.Header.Set("Authorization", "Klaviyo-API-Key "+strings.TrimSpace(s.Fields["token"]))
		},
	}
}

func klaviyoAccount(ctx context.Context, s *Session) (Account, error) {
	answer, err := s.Ask(ctx, klaviyoCall(s, "/accounts"))
	of := func(path string) string { return plain(At(answer, "data.0."+path)) }

	return Account{
		ID: of("id"), Name: of("attributes.contact_information.organization_name"), Currency: of("attributes.preferred_currency"), Timezone: of("attributes.timezone"),
	}, err
}

// klaviyoReport asks for the numbers of what was sent in some days, as the service shows them.
func klaviyoReport(kind string, by ...string) func(*Session, *Request) []*Call {
	return func(s *Session, r *Request) []*Call {
		var statistics []string
		for i := 1; i < len(klaviyoCounts); i += 2 {
			statistics = append(statistics, strings.TrimPrefix(klaviyoCounts[i], "statistics."))
		}
		attributes := map[string]any{
			"statistics": append(statistics, "conversion_value"), "group_by": by,
			// The zone is left out: the service takes the one of the account anyway.
			"timeframe": map[string]any{"start": Day(r.Since) + "T00:00:00+00:00", "end": Day(r.Until.AddDate(0, 0, -1)) + "T23:59:59+00:00"},
		}
		if kind == "flow-series" {
			attributes["interval"] = "daily"
		}
		call := klaviyoCall(s, "/"+kind+"-reports")
		call.JSON = map[string]any{"data": map[string]any{"type": kind + "-report", "attributes": attributes}}

		return []*Call{call}
	}
}

// klaviyoOrders puts in a report which event is a sale. The service refuses one without it.
func klaviyoOrders(ctx context.Context, s *Session, call *Call) error {
	order, other := "", ""
	_, err := s.Each(ctx, klaviyoCall(s, "/metrics"), "data", klaviyoPages, "", func(_ any, metrics []any) (bool, error) {
		for _, metric := range metrics {
			id := plain(At(metric, "id"))
			if other == "" {
				other = id
			}
			if plain(At(metric, "attributes.name")) == "Placed Order" {
				order = id
			}
		}

		return order == "", nil
	})
	if err != nil {
		return err
	}
	attributes := call.JSON.(map[string]any)["data"].(map[string]any)["attributes"].(map[string]any)
	if attributes["conversion_metric_id"] = order; order == "" {
		// Nobody sells through it, so what another event counts must not look like sales.
		attributes["conversion_metric_id"] = other
		attributes["statistics"] = slices.DeleteFunc(attributes["statistics"].([]string), func(name string) bool {
			return strings.HasPrefix(name, "conversion")
		})
	}

	return nil
}

// klaviyoDays makes a row of each day of each message. The numbers come as lists, with the days in another.
func klaviyoDays(_ context.Context, _ *Session, record any) ([]any, error) {
	days, _ := At(record, "date_times").([]any)
	results, _ := At(record, "results").([]any)
	var rows []any
	for _, result := range results {
		for i, day := range days {
			numbers, moved := &ordered.Map{}, false
			for name, list := range entriesOf(At(result, "statistics")) {
				number := At(list, strconv.Itoa(i))
				numbers.Set(name, number)
				moved = moved || plain(number) != "" && plain(number) != "0"
			}
			if !moved {
				continue
			}
			row := &ordered.Map{}
			row.Set("date", day)
			row.Set("groupings", At(result, "groupings"))
			row.Set("statistics", numbers)
			rows = append(rows, row)
		}
	}

	return rows, nil
}

// klaviyoSent is when a message began to be sent. One that waits for the best hour of each person
// has many moments.
func klaviyoSent(message any) any {
	options := At(message, "attributes.definition.send_options")
	if at := plain(At(options, "send_time")); at != "" {
		return at
	}
	first := ""
	for _, at := range entriesOf(At(options, "send_times")) {
		if text := plain(at); text != "" && (first == "" || text < first) {
			first = text
		}
	}

	return orNothing(first)
}
