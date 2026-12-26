package connector

import (
	"context"
	"fmt"
	"net/url"
	"time"
)

const chatgptAdsAPI = "https://api.ads.openai.com/v1"

func chatgptAdsCall(s *Session, path string, query url.Values) *Call {
	return &Call{URL: s.Base(chatgptAdsAPI) + path, Query: query, Sign: bearer(s.Fields["token"])}
}

// chatgptAds reads the ad account of a key: each key is of one.
var chatgptAds = &lister{
	spec: Spec{
		Name: "chatgpt_ads", Title: "ChatGPT Ads", Category: Ads, Version: "v1", Docs: "https://developers.openai.com/ads/api-reference/insights",
		Auth: Auth{Fields: typed("token!")}, Limits: []Limit{{Requests: 300, Per: time.Minute}}, Hours: 3,
	},
	who: func(ctx context.Context, s *Session) (*Identity, error) {
		account, err := s.Ask(ctx, chatgptAdsCall(s, "/ad_account", nil))
		if err != nil {
			return nil, err
		}

		return &Identity{ID: plain(At(account, "id")), Name: plain(At(account, "name"))}, nil
	},
	accounts: func(ctx context.Context, s *Session) ([]Account, error) {
		account, err := s.Ask(ctx, chatgptAdsCall(s, "/ad_account", nil))
		if err != nil {
			return nil, err
		}

		return []Account{{
			ID: plain(At(account, "id")), Name: plain(At(account, "name")), Currency: plain(At(account, "currency_code")), Timezone: plain(At(account, "timezone")),
		}}, nil
	},
	feeds: chatgptAdsFeeds(),
}

func chatgptAdsFeeds() []feed {
	count := func(name string) Column { return Column{Name: name, Type: Integer, From: name, Rare: true} }
	numbers := []Column{
		{Name: "spend", Type: Number, Money: true, From: "spend"}, count("impressions"), count("clicks"), count("conversions"),
		{Name: "purchase_value", Type: Number, Money: true, From: "order_created_attributed_sales", Rare: true},
	}
	// The purchases of a click count for 30 days.
	tables := adTables(Table{Again: 30, History: 365, Part: 30, Settles: 2}, "readable_time", "campaign_id", numbers, []Column{
		{Name: "campaign_id", Type: Text, From: "id"}, {Name: "campaign", Type: Text, From: "name"}, {Name: "status", Type: Text, From: "status"},
		{Name: "objective", Type: Text, From: "objective", Rare: true},
	})
	tables[1].Column("campaign").From = "campaign_name"
	report := func(level string, more ...string) func(*Session, *Request) []*Call {
		return func(s *Session, r *Request) []*Call {
			return []*Call{chatgptAdsCall(s, "/ad_account/insights", url.Values{
				"aggregation_level": {level}, "time_granularity": {"daily"},
				"time_ranges[]": {fmt.Sprintf(`{"type":"date_range","since":"%s","until":"%s"}`, Day(r.Since), Day(r.Until.AddDate(0, 0, -1)))},
				"fields[]": append([]string{
					"metadata.readable_time", level + ".impressions", level + ".clicks", level + ".spend", "conversions", "order_created_attributed_sales",
				}, more...),
			})}
		}
	}
	paging := func(size int) Paging {
		return Paging{Kind: ByCursor, Param: "after", SizeParam: "limit", Size: size, Next: "last_id", More: "has_more"}
	}

	return []feed{
		{Table: tables[0], calls: report("ad_account"), records: "data", paging: paging(2000)},
		{Table: tables[1], calls: report("campaign", "campaign.id", "campaign.name"), records: "data", paging: paging(2000)},
		{
			Table: tables[2], records: "data", paging: paging(500),
			calls: func(s *Session, _ *Request) []*Call { return []*Call{chatgptAdsCall(s, "/campaigns", nil)} },
		},
	}
}
