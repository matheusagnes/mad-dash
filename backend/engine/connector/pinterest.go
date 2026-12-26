package connector

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"time"
)

const pinterestAPI = "https://api.pinterest.com/v5"

// atPinterest is the login of the profile and of the ads.
func atPinterest(scopes ...string) *OAuth {
	return &OAuth{
		App: "pinterest", Authorize: "https://www.pinterest.com/oauth/", Token: pinterestAPI + "/oauth/token",
		Scopes: append([]string{"user_accounts:read"}, scopes...), Separator: ",", Basic: true,
	}
}

func pinterestCall(s *Session, path string, query url.Values) *Call {
	return &Call{URL: s.Base(pinterestAPI) + path, Query: query, Sign: s.Bearer}
}

func pinterestUser(ctx context.Context, s *Session) (*Identity, error) {
	me, err := s.Ask(ctx, pinterestCall(s, "/user_account", nil))
	if err != nil {
		return nil, err
	}

	return &Identity{ID: plain(At(me, "id")), Name: plain(At(me, "username"))}, nil
}

var pinterestPages = Paging{Kind: ByCursor, Param: "bookmark", SizeParam: "page_size", Size: 250, Next: "bookmark"}

// The network keeps the days of the last 90, today among them.
const pinterestDays = 89

var pinterest = &lister{
	spec: Spec{
		Name: "pinterest", Title: "Pinterest", Category: Social, Version: "v5", Docs: "https://developers.pinterest.com/docs/api/v5/user_account-analytics",
		Auth:   Auth{OAuth: atPinterest("boards:read", "pins:read")},
		Limits: []Limit{{Requests: 60, Per: time.Minute}}, Hours: 6,
	},
	who: pinterestUser,
	accounts: func(ctx context.Context, s *Session) ([]Account, error) {
		me, err := pinterestUser(ctx, s)
		if err != nil {
			return nil, err
		}

		return []Account{{ID: me.ID, Name: me.Name}}, nil
	},
	feeds: []feed{{
		Table: Table{Name: "days", Mode: Window, Date: "date", Key: []string{"date"}, Again: 7, History: pinterestDays, Part: 30, Settles: 2, Columns: []Column{
			{Name: "date", Type: Date}, {Name: "impressions", Type: Integer, From: "metrics.IMPRESSION"}, {Name: "engagement", Type: Integer, From: "metrics.ENGAGEMENT"},
			{Name: "clicks", Type: Integer, From: "metrics.PIN_CLICK"}, {Name: "link_clicks", Type: Integer, From: "metrics.OUTBOUND_CLICK"},
			{Name: "saves", Type: Integer, From: "metrics.SAVE"},
		}},
		calls: func(s *Session, r *Request) []*Call {
			return []*Call{pinterestCall(s, "/user_account/analytics", url.Values{"start_date": {Day(r.Since)}, "end_date": {Day(r.Until.AddDate(0, 0, -1))}})}
		},
		records: "all.daily_metrics",
	}, {
		Table: Table{Name: "followers", Mode: Daily, Date: "date", Key: []string{"date"}, Columns: []Column{
			{Name: "date", Type: Date}, {Name: "followers", Type: Integer, From: "follower_count"}, {Name: "following", Type: Integer, From: "following_count"},
			{Name: "posts", Type: Integer, From: "pin_count"},
		}},
		calls: func(s *Session, _ *Request) []*Call { return []*Call{pinterestCall(s, "/user_account", nil)} },
	}, {
		// The numbers of a pin from before March 20, 2023 are not known.
		Table: Table{Name: "posts", Mode: Whole, Key: []string{"post_id"}, Columns: []Column{
			{Name: "date", Type: Date, From: "created_at"}, {Name: "published_at", Type: Moment, From: "created_at"}, {Name: "post_id", Type: Text, From: "id"},
			{Name: "post", Type: Text, From: "title"}, {Name: "link", Type: Text},
			{Name: "impressions", Type: Integer, From: "pin_metrics.lifetime_metrics.impression", Rare: true},
			{Name: "clicks", Type: Integer, From: "pin_metrics.lifetime_metrics.pin_click", Rare: true},
			{Name: "link_clicks", Type: Integer, From: "pin_metrics.lifetime_metrics.clickthrough", Rare: true},
			{Name: "reactions", Type: Integer, From: "pin_metrics.lifetime_metrics.reaction", Rare: true},
			{Name: "comments", Type: Integer, From: "pin_metrics.lifetime_metrics.comment", Rare: true},
		}},
		calls: func(s *Session, _ *Request) []*Call {
			return []*Call{pinterestCall(s, "/pins", url.Values{"pin_metrics": {"true"}})}
		},
		records: "items", paging: pinterestPages,
		made: values{"link": func(record, _ any) any {
			return "https://www.pinterest.com/pin/" + url.PathEscape(plain(At(record, "id"))) + "/"
		}},
	}},
}

// pinterestAds reads the campaigns of an ad account.
type pinterestAds struct{}

func (pinterestAds) Spec() *Spec {
	return &Spec{
		Name: "pinterest_ads", Title: "Pinterest Ads", Category: Ads, Version: "v5",
		Docs:   "https://developers.pinterest.com/docs/api/v5/campaigns-analytics",
		Auth:   Auth{OAuth: atPinterest("ads:read")},
		Limits: []Limit{{Requests: 60, Per: time.Minute}}, Hours: 3,
	}
}

func (pinterestAds) Check(ctx context.Context, s *Session) (*Identity, error) {
	return pinterestUser(ctx, s)
}

func (pinterestAds) Accounts(ctx context.Context, s *Session) ([]Account, error) {
	var accounts []Account
	_, err := s.Each(ctx, pinterestCall(s, "/ad_accounts", nil), "items", pinterestPages, "", func(_ any, records []any) (bool, error) {
		for _, one := range records {
			accounts = append(accounts, Account{
				ID: plain(At(one, "id")), Name: plain(At(one, "name")), Currency: plain(At(one, "currency")), Timezone: plain(At(one, "time_zone")),
			})
		}

		return true, nil
	})

	return accounts, err
}

func (pinterestAds) Tables(*Account) ([]Table, error) {
	// What nobody did is left out of an answer.
	count := func(name, from string) Column { return Column{Name: name, Type: Integer, From: from, Rare: true} }
	numbers := []Column{
		{Name: "spend", Type: Number, Money: true, From: "SPEND_IN_MICRO_DOLLAR", Divide: 1e6}, count("impressions", "TOTAL_IMPRESSION"), count("clicks", "TOTAL_CLICKTHROUGH"),
		count("engagement", "TOTAL_ENGAGEMENT"), count("video_views", "TOTAL_VIDEO_MRC_VIEWS"), count("leads", "TOTAL_LEAD"), count("purchases", "TOTAL_CHECKOUT"),
		{Name: "purchase_value", Type: Number, Money: true, From: "TOTAL_CHECKOUT_VALUE_IN_MICRO_DOLLAR", Divide: 1e6, Rare: true},
	}

	return adTables(Table{Again: 30, History: pinterestDays, Part: 30, Settles: 2}, "DATE", "CAMPAIGN_ID", numbers, []Column{
		{Name: "campaign_id", Type: Text, From: "id"}, {Name: "campaign", Type: Text, From: "name"}, {Name: "status", Type: Text},
		{Name: "objective", Type: Text, From: "objective_type"},
	}), nil
}

// adTables are the ones of a network that is read by campaign: the days of the account, the days of
// each campaign, and the campaigns.
func adTables(days Table, date, campaign string, numbers, campaigns []Column) []Table {
	day := Column{Name: "date", Type: Date, From: date}
	totals, by := days, days
	totals.Name, totals.Mode, totals.Date, totals.Key = "totals", Window, "date", []string{"date"}
	totals.Columns = slices.Concat([]Column{day}, numbers)
	by.Name, by.Mode, by.Date, by.Key = "by_campaign", Window, "date", []string{"date", "campaign_id"}
	by.Columns = slices.Concat([]Column{day, {Name: "campaign_id", Type: Text, From: campaign}, {Name: "campaign", Type: Text}}, numbers)

	return []Table{totals, by, {Name: "campaigns", Mode: Whole, Key: []string{"campaign_id"}, Columns: campaigns}}
}

// campaignsAtOnce is how many ids go in an address. The network takes 250.
const campaignsAtOnce = 100

func (pinterestAds) Read(ctx context.Context, s *Session, r *Request, row func([]any) error) (*Next, error) {
	mapper := &Mapper{Columns: r.Columns, Zone: r.Account.Zone()}
	account := "/ad_accounts/" + url.PathEscape(r.Account.ID)
	if r.Table.Name == "totals" {
		answer, err := s.Ask(ctx, pinterestCall(s, account+"/analytics", pinterestReport(r)))
		if err != nil {
			return nil, err
		}
		records, ok := List(answer, "")
		if !ok {
			return nil, fail(Unexpected, "records")
		}

		return &Next{Missing: mapper.Missing()}, mapper.each(records, row)
	}

	names := map[string]any{}
	var ids []string
	statuses := url.Values{"entity_statuses": {"ACTIVE", "PAUSED", "ARCHIVED"}}
	_, err := s.Each(ctx, pinterestCall(s, account+"/campaigns", statuses), "items", pinterestPages, "", func(_ any, campaigns []any) (bool, error) {
		if r.Table.Name == "campaigns" {
			return true, mapper.each(campaigns, row)
		}
		for _, campaign := range campaigns {
			id := plain(At(campaign, "id"))
			ids, names[id] = append(ids, id), At(campaign, "name")
		}

		return true, nil
	})
	if err != nil {
		return nil, err
	}
	for some := range slices.Chunk(ids, campaignsAtOnce) {
		query := pinterestReport(r)
		query["campaign_ids"] = some
		answer, err := s.Ask(ctx, pinterestCall(s, account+"/campaigns/analytics", query))
		if err != nil {
			return nil, err
		}
		records, ok := List(answer, "")
		if !ok {
			return nil, fail(Unexpected, "records")
		}
		for _, record := range records {
			cells, err := mapper.RowOf(func(c Column) any {
				if c.Name == "campaign" {
					return names[plain(At(record, "CAMPAIGN_ID"))]
				}

				return At(record, c.From)
			})
			if err == nil {
				err = row(cells)
			}
			if err != nil {
				return nil, err
			}
		}
	}

	return &Next{Missing: mapper.Missing()}, nil
}

func pinterestReport(r *Request) url.Values {
	var columns []string
	for _, column := range r.Columns {
		if column.Type == Integer || column.Type == Number {
			columns = append(columns, column.From)
		}
	}
	query := url.Values{"start_date": {Day(r.Since)}, "end_date": {Day(r.Until.AddDate(0, 0, -1))}, "granularity": {"DAY"}, "columns": {strings.Join(columns, ",")}}
	if r.Account.Timezone != "" {
		query.Set("reporting_timezone", "AD_ACCOUNT_TIME_ZONE") // refused for an account without one
	}

	return query
}
