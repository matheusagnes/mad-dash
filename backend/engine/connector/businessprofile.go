package connector

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	profileAccounts  = "https://mybusinessaccountmanagement.googleapis.com/v1"
	profileLocations = "https://mybusinessbusinessinformation.googleapis.com/v1"
	profileNumbers   = "https://businessprofileperformance.googleapis.com/v1"
)

// businessProfile reads how people found a place on Google, and what they did.
type businessProfile struct{}

func (businessProfile) Spec() *Spec {
	// There is no permission only to read: https://developers.google.com/my-business/content/implement-oauth
	login := google("https://www.googleapis.com/auth/business.manage")
	login.WritesToo = true
	asks := []Ask{
		{http.MethodGet, googleUserinfo, ""}, {http.MethodGet, profileAccounts, "/accounts"}, {http.MethodGet, profileLocations, "/accounts/*/locations"},
		{http.MethodGet, profileNumbers, "/locations/*:fetchMultiDailyMetricsTimeSeries"},
	}

	return &Spec{
		Name: "business_profile", Title: "Google Business Profile", Category: Analytics, Version: "v1",
		Docs: "https://developers.google.com/my-business/reference/performance/rest/v1/locations/fetchMultiDailyMetricsTimeSeries",
		Auth: Auth{OAuth: login, Asks: asks}, Limits: []Limit{{Requests: 100, Per: time.Minute}}, Hours: 6,
	}
}

func (businessProfile) Check(ctx context.Context, s *Session) (*Identity, error) {
	return googleIdentity(ctx, s)
}

var profilePages = Paging{Kind: ByCursor, Param: "pageToken", Next: "nextPageToken", SizeParam: "pageSize", Size: 100}

func (businessProfile) Accounts(ctx context.Context, s *Session) ([]Account, error) {
	var owners []string
	pages := profilePages
	pages.Size = 20
	_, err := s.Each(ctx, &Call{URL: s.Base(profileAccounts) + "/accounts", Sign: s.Bearer}, "accounts", pages, "", func(_ any, found []any) (bool, error) {
		for _, one := range found {
			owners = append(owners, plain(At(one, "name")))
		}

		return true, nil
	})
	if err != nil {
		return nil, err
	}
	var places []Account
	seen := map[string]bool{}
	for _, owner := range owners {
		_, id, _ := strings.Cut(owner, "/")
		call := &Call{URL: s.Base(profileLocations) + "/accounts/" + url.PathEscape(id) + "/locations", Query: url.Values{"readMask": {"name,title,storefrontAddress"}}, Sign: s.Bearer}
		_, err := s.Each(ctx, call, "locations", profilePages, "", func(answer any, found []any) (bool, error) {
			for _, one := range found {
				id := strings.TrimPrefix(plain(At(one, "name")), "locations/")
				if seen[id] {
					continue // it comes by the person and by the group
				}
				seen[id] = true
				name := plain(At(one, "title"))
				if city := plain(At(one, "storefrontAddress.locality")); city != "" {
					name += " (" + city + ")"
				}
				places = append(places, Account{ID: id, Name: name})
			}

			return true, nil
		})
		if err != nil {
			return nil, err
		}
	}

	return places, nil
}

func (businessProfile) Tables(*Account) ([]Table, error) {
	count := func(name, from string) Column { return Column{Name: name, Type: Integer, From: from} }

	return []Table{{
		Name: "days", Mode: Window, Date: "date", Key: []string{"date"}, Again: 10, History: 395, Part: 90, Settles: 5, Columns: []Column{
			{Name: "date", Type: Date},
			count("map_mobile_views", "BUSINESS_IMPRESSIONS_MOBILE_MAPS"), count("map_desktop_views", "BUSINESS_IMPRESSIONS_DESKTOP_MAPS"),
			count("search_mobile_views", "BUSINESS_IMPRESSIONS_MOBILE_SEARCH"), count("search_desktop_views", "BUSINESS_IMPRESSIONS_DESKTOP_SEARCH"),
			count("website_clicks", "WEBSITE_CLICKS"), count("call_clicks", "CALL_CLICKS"), count("direction_requests", "BUSINESS_DIRECTION_REQUESTS"),
			count("message_clicks", "MESSAGING_CLICKS"), count("bookings", "BUSINESS_BOOKINGS"), count("menu_clicks", "BUSINESS_FOOD_MENU_CLICKS"),
		},
	}}, nil
}

func (businessProfile) Read(ctx context.Context, s *Session, r *Request, row func([]any) error) (*Next, error) {
	last := r.Until.AddDate(0, 0, -1)
	query := url.Values{}
	for name, day := range map[string]time.Time{"start_date": r.Since, "end_date": last} {
		query.Set("dailyRange."+name+".year", fmt.Sprint(day.Year()))
		query.Set("dailyRange."+name+".month", fmt.Sprint(int(day.Month())))
		query.Set("dailyRange."+name+".day", fmt.Sprint(day.Day()))
	}
	for _, column := range r.Columns {
		if column.From != "" {
			query.Add("dailyMetrics", column.From)
		}
	}
	answer, err := s.Ask(ctx, &Call{
		URL: s.Base(profileNumbers) + "/locations/" + url.PathEscape(r.Account.ID) + ":fetchMultiDailyMetricsTimeSeries", Query: query, Sign: s.Bearer,
	})
	if err != nil {
		return nil, err
	}
	days := map[string]map[string]any{}
	groups, ok := List(answer, "multiDailyMetricTimeSeries")
	if !ok {
		return nil, fail(Unexpected, "records")
	}
	for _, group := range groups {
		list, _ := List(group, "dailyMetricTimeSeries")
		for _, series := range list {
			points, _ := List(series, "timeSeries.datedValues")
			for _, point := range points {
				// A day with nothing comes without the value.
				value := At(point, "value")
				day, ok := dayOf(At(point, "date")).(string)
				if !ok {
					return nil, fail(Unexpected, "date")
				}
				if value == nil {
					value = int64(0)
				}
				if days[day] == nil {
					days[day] = map[string]any{}
				}
				days[day][plain(At(series, "dailyMetric"))] = value
			}
		}
	}
	mapper := &Mapper{Columns: r.Columns, Zone: r.Account.Zone()}
	for at := r.Since; at.Before(r.Until); at = at.AddDate(0, 0, 1) {
		day := Day(at)
		found := days[day]
		if found == nil {
			continue
		}
		cells, err := mapper.RowOf(func(c Column) any {
			if c.Name == "date" {
				return day
			}

			return found[c.From]
		})
		if err == nil {
			err = row(cells)
		}
		if err != nil {
			return nil, err
		}
	}

	return &Next{}, nil
}
