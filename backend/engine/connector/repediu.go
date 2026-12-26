package connector

import (
	"context"
	"net/url"
	"time"
)

const repediuAPI = "https://public-api.repediu.com.br"

func repediuCall(s *Session, path string, query url.Values) *Call {
	return &Call{URL: s.Base(repediuAPI) + path, Query: query, Sign: s.Bearer}
}

// repediu reads what the campaigns of a restaurant sold. The credential is of who integrates, and
// opens the restaurants that turned the integration on.
var repediu = &lister{
	spec: Spec{
		Name: "repediu", Title: "Repediu", Category: Sales, Version: "v1", Docs: "https://docs.repediu.com.br/llms.txt",
		Auth: Auth{Fields: typed("clientId", "clientSecret!"), Enter: enter(repediuAPI+"/od/v2/oauth/token", func(s *Session) *Call {
			return &Call{JSON: map[string]any{"grant_type": "client_credentials", "client_id": s.Fields["clientId"], "client_secret": s.Fields["clientSecret"]}}
		})},
		Limits: []Limit{{Requests: 60, Per: time.Minute}}, Hours: 6,
	},
	who: func(ctx context.Context, s *Session) (*Identity, error) {
		stores, err := repediuStores(ctx, s)
		if err != nil {
			return nil, err
		}
		if len(stores) == 0 {
			return nil, fail(Missing, "accounts")
		}

		return &Identity{Name: stores[0].Name}, nil
	},
	accounts: repediuStores,
	feeds: []feed{{
		Table: Table{Name: "days", Mode: Window, Date: "date", Key: []string{"date"}, Again: 7, History: 730, Part: 180, Columns: []Column{
			{Name: "date", Type: Date}, {Name: "orders", Type: Integer, From: "ordersCount"}, {Name: "revenue", Type: Number, Money: true, From: "grossRevenue"},
		}},
		calls: repediuPeriod("sales-daily"), records: "items", paging: Paging{Kind: OnePage},
	}, {
		Table: Table{Name: "by_campaign", Mode: Window, Date: "date", Key: []string{"date", "campaign_id"}, Again: 7, History: 395, Part: 90, Columns: []Column{
			{Name: "date", Type: Date}, {Name: "campaign_id", Type: Text, From: "campaignId"}, {Name: "campaign", Type: Text},
			{Name: "messages", Type: Integer, From: "sent"}, {Name: "delivered", Type: Integer}, {Name: "messages_read", Type: Integer, From: "read"},
			{Name: "clicks", Type: Integer, From: "clicked"}, {Name: "unsubscribes", Type: Integer, From: "unsubscribed"}, {Name: "spend", Type: Number, Money: true, From: "totalCost"},
		}},
		calls: repediuPeriod("campaign-stats"), records: "items", paging: Paging{Kind: OnePage}, learn: repediuCampaigns,
	}, {
		// A sale is counted for a campaign when it is made, and only then.
		Table: Table{Name: "conversions_list", Mode: Window, Date: "date", Key: []string{"conversion_id"}, Again: 7, History: 395, Part: 30, Columns: []Column{
			{Name: "date", Type: Date, From: "convertedAt"}, {Name: "conversion_id", Type: Text, From: "conversionId"}, {Name: "order_id", Type: Text, From: "saleId"},
			{Name: "campaign_id", Type: Text, From: "campaignId"}, {Name: "campaign", Type: Text}, {Name: "channel", Type: Text},
			{Name: "amount", Type: Number, Money: true}, {Name: "is_recovered", Type: Boolean, From: "isReactivation"}, {Name: "customer_id", Type: Text, From: "customerId"},
		}},
		calls: repediuPeriod("conversions"), records: "items", paging: repediuPages, learn: repediuCampaigns,
	}},
}

var repediuPages = Paging{Kind: ByCursor, Param: "cursor", Next: "nextCursor", SizeParam: "limit", Size: 500}

func repediuStores(ctx context.Context, s *Session) ([]Account, error) {
	var stores []Account
	pages := Paging{Kind: ByPage, Param: "page", SizeParam: "pageSize", Size: 200, First: 1}
	_, err := s.Each(ctx, repediuCall(s, "/od/v2/merchants", nil), "merchants", pages, "", func(_ any, found []any) (bool, error) {
		for _, one := range found {
			stores = append(stores, Account{ID: plain(At(one, "id")), Name: plain(At(one, "name")), Currency: "BRL", Timezone: zones["BR"]})
		}

		return true, nil
	})

	return stores, err
}

func repediuPeriod(of string) func(*Session, *Request) []*Call {
	return func(s *Session, r *Request) []*Call {
		return []*Call{repediuCall(s, "/v1/stores/"+url.PathEscape(r.Account.ID)+"/"+of, url.Values{"from": {Day(r.Since)}, "to": {Day(r.Until.AddDate(0, 0, -1))}})}
	}
}

func repediuCampaigns(ctx context.Context, s *Session, r *Request) (values, error) {
	return learned(r, map[string]func() (string, map[string]string, error){"campaign": func() (string, map[string]string, error) {
		names := map[string]string{}
		_, err := s.Each(ctx, repediuCall(s, "/v1/stores/"+url.PathEscape(r.Account.ID)+"/campaigns", nil), "items", repediuPages, "", func(_ any, found []any) (bool, error) {
			for _, one := range found {
				names[plain(At(one, "campaignId"))] = plain(At(one, "name"))
			}

			return true, nil
		})

		return "campaignId", names, err
	}})
}
