package connector

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"time"

	"app/engine/ordered"
)

const (
	xAdsAPI = "https://ads-api.x.com/12"
	// xAdsAtOnce is how many campaigns fit in a question.
	xAdsAtOnce = 20
)

// xAds reads the campaigns of an ad account.
type xAds struct{}

func (xAds) Spec() *Spec {
	return &Spec{
		Name: "x_ads", Title: "X Ads", Category: Ads, Version: "12", Docs: "https://docs.x.com/x-ads-api/analytics",
		Auth: Auth{OAuth: &OAuth{
			App: "x", Authorize: "https://x.com/i/oauth2/authorize", Token: "https://api.x.com/2/oauth2/token", PKCE: true, Basic: true,
			Scopes: []string{"ads.read", "offline.access"},
		}},
		Limits: []Limit{{Requests: 250, Per: 15 * time.Minute}}, Hours: 3,
	}
}

func xAdsCall(s *Session, path string, query url.Values) *Call {
	return &Call{URL: s.Base(xAdsAPI) + path, Query: query, Sign: s.Bearer}
}

var xAdsPages = Paging{Kind: ByCursor, Param: "cursor", SizeParam: "count", Size: 1000, Next: "next_cursor"}

func (x xAds) Check(ctx context.Context, s *Session) (*Identity, error) {
	// The permission to read the ads does not say who the person is.
	answer, err := s.Ask(ctx, xAdsCall(s, "/accounts", nil))
	if err != nil {
		return nil, err
	}
	name := plain(At(answer, "data.0.name"))
	if name == "" {
		return nil, fail(Missing, "accounts")
	}

	return &Identity{Name: name}, nil
}

func (xAds) Accounts(ctx context.Context, s *Session) ([]Account, error) {
	var accounts []Account
	_, err := s.Each(ctx, xAdsCall(s, "/accounts", nil), "data", xAdsPages, "", func(_ any, records []any) (bool, error) {
		for _, one := range records {
			account := Account{ID: plain(At(one, "id")), Name: plain(At(one, "name")), Timezone: plain(At(one, "timezone"))}
			// The currency is of who pays, and not of the account.
			payers, err := s.Ask(ctx, xAdsCall(s, "/accounts/"+url.PathEscape(account.ID)+"/funding_instruments", url.Values{"count": {"1"}}))
			if err != nil && !Is(err, Forbidden, Missing) {
				return false, err
			}
			account.Currency = plain(At(payers, "data.0.currency"))
			accounts = append(accounts, account)
		}

		return true, nil
	})

	return accounts, err
}

func (xAds) Tables(*Account) ([]Table, error) {
	count := func(name, from string) Column { return Column{Name: name, Type: Integer, From: from} }

	return adTables(Table{Again: 7, History: 91, Part: 7, Settles: 3}, "", "", []Column{
		{Name: "spend", Type: Number, Money: true, From: "billed_charge_local_micro", Divide: 1e6}, count("impressions", "impressions"), count("clicks", "clicks"),
		count("link_clicks", "url_clicks"), count("engagement", "engagements"), count("video_views", "video_total_views"),
		count("likes", "likes"), count("replies", "replies"), count("reposts", "retweets"), count("new_followers", "follows"),
	}, []Column{
		{Name: "campaign_id", Type: Text, From: "id"}, {Name: "campaign", Type: Text, From: "name"}, {Name: "status", Type: Text, From: "entity_status"},
	}), nil
}

func (x xAds) Read(ctx context.Context, s *Session, r *Request, row func([]any) error) (*Next, error) {
	mapper := &Mapper{Columns: r.Columns, Zone: r.Account.Zone()}
	if r.Table.Name == "totals" {
		err := x.stats(ctx, s, r, "ACCOUNT", []string{r.Account.ID}, nil, mapper, row)

		return &Next{Missing: mapper.Missing()}, err
	}
	names := map[string]any{}
	var ids []string
	call := xAdsCall(s, "/accounts/"+url.PathEscape(r.Account.ID)+"/campaigns", url.Values{"with_deleted": {"true"}})
	_, err := s.Each(ctx, call, "data", xAdsPages, "", func(_ any, campaigns []any) (bool, error) {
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
	for some := range slices.Chunk(ids, xAdsAtOnce) {
		if err := x.stats(ctx, s, r, "CAMPAIGN", some, names, mapper, row); err != nil {
			return nil, err
		}
	}

	return &Next{Missing: mapper.Missing()}, nil
}

// stats adds up the places where an ad is shown, which the service only answers one by one.
func (xAds) stats(ctx context.Context, s *Session, r *Request, entity string, ids []string, names map[string]any, mapper *Mapper, row func([]any) error) error {
	moment := func(day time.Time) string {
		return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, r.Account.Zone()).UTC().Format(time.RFC3339)
	}
	type key struct {
		id, metric string
		day        int
	}
	days, sums, known, ran := int(r.Until.Sub(r.Since)/(24*time.Hour)), map[key]float64{}, map[string]bool{}, map[key]bool{}
	for _, placement := range []string{"ALL_ON_TWITTER", "SPOTLIGHT", "TREND"} {
		answer, err := s.Ask(ctx, xAdsCall(s, "/stats/accounts/"+url.PathEscape(r.Account.ID), url.Values{
			"entity": {entity}, "entity_ids": {strings.Join(ids, ",")}, "start_time": {moment(r.Since)}, "end_time": {moment(r.Until)},
			"granularity": {"DAY"}, "placement": {placement}, "metric_groups": {"ENGAGEMENT,BILLING,VIDEO"},
		}))
		if err != nil {
			return err
		}
		found, ok := List(answer, "data")
		if !ok {
			return fail(Unexpected, "records")
		}
		for _, one := range found {
			metrics := At(one, "id_data.0.metrics")
			for _, column := range r.Columns {
				if column.From == "" {
					continue
				}
				id := plain(At(one, "id"))
				values, _ := At(metrics, column.From).([]any)
				if object, is := metrics.(*ordered.Map); is && !known[column.From] {
					_, known[column.From] = object.Get(column.From) // it is null where nothing happened
				}
				for day, value := range values[:min(len(values), days)] {
					if n, fine := Cast(value, Number, time.UTC); fine && n != nil {
						sums[key{id, column.From, day}] += n.(float64)
						ran[key{id: id, day: day}] = true
					}
				}
			}
		}
	}
	for _, id := range ids {
		for day := range days {
			if !ran[key{id: id, day: day}] {
				continue // nothing was shown
			}
			cells, err := mapper.RowOf(func(c Column) any {
				switch c.Name {
				case "date":
					return Day(r.Since.AddDate(0, 0, day))
				case "campaign_id":
					return id
				case "campaign":
					return names[id]
				}
				if !known[c.From] {
					return nil
				}

				return sums[key{id, c.From, day}]
			})
			if err == nil {
				err = row(cells)
			}
			if err != nil {
				return err
			}
		}
	}

	return nil
}
