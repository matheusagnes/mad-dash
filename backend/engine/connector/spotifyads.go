package connector

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const spotifyAdsAPI = "https://api-partner.spotify.com/ads/v3"

func spotifyCall(s *Session, path string, query url.Values) *Call {
	return &Call{URL: s.Base(spotifyAdsAPI) + path, Query: query, Sign: s.Bearer}
}

// spotifyNumbers are ours by the ones of the service. The ones that count people are left out: they
// are never added up.
var spotifyNumbers = map[string]string{
	"spend": "SPEND", "impressions": "IMPRESSIONS", "clicks": "CLICKS", "video_views": "VIDEO_VIEWS", "completes": "COMPLETES",
	"leads": "LEADS", "purchases": "PURCHASES", "purchase_value": "REVENUE",
}

// spotifyAds reads the campaigns of an ad account.
var spotifyAds = &lister{
	spec: Spec{
		Name: "spotify_ads", Title: "Spotify Ads", Category: Ads, Version: "v3",
		Docs: "https://developer.spotify.com/documentation/ads-api/reference/v3.0/getAggregateReport",
		// The service has no permissions to choose from, and what it gives also changes campaigns:
		// https://developer.spotify.com/documentation/ads-api/quick-start
		Auth: Auth{OAuth: &OAuth{
			App: "spotify", Authorize: "https://accounts.spotify.com/authorize", Token: "https://accounts.spotify.com/api/token", Basic: true,
			WritesToo: true,
		}, Asks: []Ask{
			{http.MethodGet, spotifyAdsAPI, "/businesses"}, {http.MethodGet, spotifyAdsAPI, "/businesses/*/ad_accounts"},
			{http.MethodGet, spotifyAdsAPI, "/ad_accounts/*/aggregate_reports"},
		}},
		Limits: []Limit{{Requests: 120, Per: 30 * time.Second}}, Hours: 3,
	},
	who: func(ctx context.Context, s *Session) (*Identity, error) {
		answer, err := s.Ask(ctx, spotifyCall(s, "/businesses", nil))
		if err != nil {
			return nil, err
		}
		if plain(At(answer, "businesses.0.id")) == "" {
			return nil, fail(Missing, "accounts")
		}

		return &Identity{ID: plain(At(answer, "businesses.0.id")), Name: plain(At(answer, "businesses.0.name"))}, nil
	},
	accounts: func(ctx context.Context, s *Session) ([]Account, error) {
		answer, err := s.Ask(ctx, spotifyCall(s, "/businesses", nil))
		if err != nil {
			return nil, err
		}
		var accounts []Account
		businesses, _ := List(answer, "businesses")
		for _, business := range businesses {
			answer, err := s.Ask(ctx, spotifyCall(s, "/businesses/"+url.PathEscape(plain(At(business, "id")))+"/ad_accounts", nil))
			if err != nil {
				return nil, err
			}
			found, _ := List(answer, "ad_accounts")
			for _, one := range found {
				accounts = append(accounts, Account{ID: plain(At(one, "id")), Name: plain(At(one, "name")), Currency: plain(At(one, "currency_code")), Timezone: "UTC"})
			}
		}

		return accounts, nil
	},
	feeds: spotifyFeeds(),
}

func spotifyFeeds() []feed {
	var numbers []Column
	for _, name := range []string{"spend", "impressions", "clicks", "video_views", "completes", "leads", "purchases", "purchase_value"} {
		column := Column{Name: name, Type: Integer}
		if name == "spend" || name == "purchase_value" {
			column.Type, column.Money = Number, true
		}
		numbers = append(numbers, column)
	}
	tables := adTables(Table{Again: 14, History: 395, Part: 90, Settles: 2}, "", "entity_id", numbers, nil)[:2]
	tables[1].Column("campaign").From = "entity_name"
	tables[1].Columns = append(tables[1].Columns, Column{Name: "status", Type: Text, From: "entity_status"})

	made := values{"date": func(record, _ any) any {
		day, _, _ := strings.Cut(plain(At(record, "start_time")), "T")

		return orNothing(day)
	}}
	for name, theirs := range spotifyNumbers {
		made[name] = func(record, _ any) any {
			stats, _ := At(record, "stats").([]any)
			for _, stat := range stats {
				if At(stat, "field_type") != theirs {
					continue
				}
				value := At(stat, "field_value")
				if n, _ := Cast(value, Number, time.UTC); n != nil && n.(float64) < 0 {
					return nil // from 1 to 4 conversions, which the service does not tell
				}

				return value
			}

			return nil
		}
	}
	feeds := make([]feed, len(tables))
	for i, table := range tables {
		kind := []string{"AD_ACCOUNT", "CAMPAIGN"}[i]
		feeds[i] = feed{
			Table: table, records: "rows", paging: Paging{Kind: ByCursor, Param: "continuation_token", Next: "continuation_token", SizeParam: "limit", Size: 50}, made: made,
			calls: func(s *Session, r *Request) []*Call {
				fields := []string{}
				for _, column := range r.Columns {
					if theirs := spotifyNumbers[column.Name]; theirs != "" {
						fields = append(fields, theirs)
					}
				}

				return []*Call{spotifyCall(s, "/ad_accounts/"+url.PathEscape(r.Account.ID)+"/aggregate_reports", url.Values{
					"entity_type": {kind}, "granularity": {"DAY"}, "fields": fields,
					"report_start": {Day(r.Since) + "T00:00:00Z"}, "report_end": {Day(r.Until.AddDate(0, 0, -1)) + "T00:00:00Z"},
				})}
			},
		}
	}

	return feeds
}
