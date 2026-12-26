package connector

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"time"
)

const (
	analyticsAdmin = "https://analyticsadmin.googleapis.com/v1beta"
	analyticsData  = "https://analyticsdata.googleapis.com/v1beta"
	searchAPI      = "https://www.googleapis.com/webmasters/v3"
)

// analytics reads a property of Google Analytics 4.
type analytics struct{}

func (analytics) Spec() *Spec {
	return &Spec{
		Name: "google_analytics", Title: "Google Analytics", Category: Analytics, Version: "v1beta",
		Docs:   "https://developers.google.com/analytics/devguides/reporting/data/v1/rest/v1beta/properties/runReport",
		Auth:   Auth{OAuth: google("https://www.googleapis.com/auth/analytics.readonly")},
		Limits: []Limit{{Requests: 60, Per: time.Minute}}, Hours: 6,
	}
}

func (analytics) Check(ctx context.Context, s *Session) (*Identity, error) {
	return googleIdentity(ctx, s)
}

func (analytics) Accounts(ctx context.Context, s *Session) ([]Account, error) {
	var accounts []Account
	call := &Call{URL: s.Base(analyticsAdmin) + "/accountSummaries", Sign: s.Bearer}
	paging := Paging{Kind: ByCursor, Param: "pageToken", SizeParam: "pageSize", Size: 200, Next: "nextPageToken"}
	_, err := s.Each(ctx, call, "accountSummaries", paging, "", func(_ any, records []any) (bool, error) {
		for _, record := range records {
			properties, _ := List(record, "propertySummaries")
			for _, one := range properties {
				accounts = append(accounts, Account{ID: strings.TrimPrefix(plain(At(one, "property")), "properties/"), Name: plain(At(one, "displayName"))})
			}
		}

		return true, nil
	})

	return accounts, err
}

func (a analytics) report(s *Session, property string, since, until time.Time, dimensions, metrics []string) *Call {
	named := func(names []string) []any {
		list := make([]any, len(names))
		for i, name := range names {
			list[i] = map[string]any{"name": name}
		}

		return list
	}

	return &Call{URL: s.Base(analyticsData) + "/properties/" + url.PathEscape(property) + ":runReport", Sign: s.Bearer, JSON: map[string]any{
		"dateRanges": []any{map[string]any{"startDate": Day(since), "endDate": Day(until.AddDate(0, 0, -1))}},
		"dimensions": named(dimensions), "metrics": named(metrics),
	}}
}

// Detail asks for the smallest report: only a report says the currency and the time zone.
func (a analytics) Detail(ctx context.Context, s *Session, account *Account) error {
	today := time.Now().UTC()
	answer, err := s.Ask(ctx, a.report(s, account.ID, today, today.AddDate(0, 0, 1), nil, []string{"activeUsers"}))
	if err != nil {
		return err
	}
	account.Currency, account.Timezone = plain(At(answer, "metadata.currencyCode")), plain(At(answer, "metadata.timeZone"))

	return nil
}

func (analytics) Tables(*Account) ([]Table, error) {
	text := func(name, from string) Column { return Column{Name: name, Type: Text, From: from} }
	count := func(name, from string) Column { return Column{Name: name, Type: Integer, From: from} }
	sessions, users := count("sessions", "sessions"), count("users", "totalUsers")
	fresh, engaged := count("new_users", "newUsers"), count("engaged_sessions", "engagedSessions")
	views, conversions := count("page_views", "screenPageViews"), Column{Name: "conversions", Type: Number, From: "keyEvents"}
	purchases, revenue := count("purchases", "ecommercePurchases"), Column{Name: "revenue", Type: Number, Money: true, From: "totalRevenue"}
	daily := func(name string, by []Column, numbers ...Column) Table {
		table := Table{
			Name: name, Mode: Window, Date: "date", Key: []string{"date"}, Again: 12, History: 395, Part: 7, Settles: 2,
			Columns: slices.Concat([]Column{{Name: "date", Type: Date, From: "date"}}, by, numbers),
		}
		for _, column := range by {
			table.Key = append(table.Key, column.Name)
		}

		return table
	}

	return []Table{
		daily("totals", nil, sessions, users, fresh, count("active_users", "activeUsers"), engaged, views, conversions, purchases, revenue,
			Column{Name: "session_seconds", Type: Number, From: "averageSessionDuration"}),
		daily("channels", []Column{
			text("channel", "sessionDefaultChannelGroup"), text("source", "sessionSource"), text("medium", "sessionMedium"), text("campaign", "sessionCampaignName"),
		}, sessions, users, fresh, engaged, conversions, purchases, revenue),
		daily("pages", []Column{text("page", "pagePath")}, views, users, conversions, Column{Name: "engaged_seconds", Type: Number, From: "userEngagementDuration"}),
		daily("devices", []Column{text("device", "deviceCategory")}, sessions, users, engaged, views, conversions, revenue),
		daily("places", []Column{text("country", "country"), text("region", "region"), text("city", "city")}, sessions, users, conversions, revenue),
		daily("events", []Column{text("event", "eventName")}, count("event_count", "eventCount"), users),
	}, nil
}

const reportRows = 100_000

func (a analytics) Read(ctx context.Context, s *Session, r *Request, row func([]any) error) (*Next, error) {
	var dimensions, metrics []string
	for _, column := range r.Columns {
		if slices.Contains(r.Table.Key, column.Name) {
			dimensions = append(dimensions, column.From)
		} else {
			metrics = append(metrics, column.From)
		}
	}
	var notes []string
	read := func(metrics []string) (*Mapper, error) {
		mapper := &Mapper{Columns: r.Columns, Zone: r.Account.Zone()}
		paging := Paging{Kind: ByOffset, Param: "offset", SizeParam: "limit", Size: reportRows}
		_, err := s.Each(ctx, a.report(s, r.Account.ID, r.Since, r.Until, dimensions, metrics), "rows", paging, "", func(page any, records []any) (bool, error) {
			notes = warnings(notes, At(page, "metadata"))
			for _, record := range records {
				dimension, _ := List(record, "dimensionValues")
				metric, _ := List(record, "metricValues")
				if len(dimension) != len(dimensions) || len(metric) != len(metrics) {
					return false, fail(Unexpected, "values")
				}
				cells, err := mapper.RowOf(func(c Column) any {
					if i := slices.Index(dimensions, c.From); i >= 0 {
						return At(dimension[i], "value")
					}
					if i := slices.Index(metrics, c.From); i >= 0 {
						return At(metric[i], "value")
					}

					return nil
				})
				if err == nil {
					err = row(cells)
				}
				if err != nil {
					return false, err
				}
			}

			return true, nil
		})

		return mapper, err
	}
	mapper, err := read(metrics)
	if isRejected(err) {
		// One of the numbers may be gone. The question is refused before any row comes.
		metrics, err = accepted(metrics, func(name string) error {
			_, err := s.Ask(ctx, a.report(s, r.Account.ID, r.Until.AddDate(0, 0, -1), r.Until, []string{"date"}, []string{name}))

			return err
		}, isRejected)
		if err == nil {
			mapper, err = read(metrics)
		}
	}
	if err != nil {
		return nil, err
	}

	return &Next{Missing: mapper.Missing(), Notes: notes}, nil
}

// warnings adds what a report says of itself: https://developers.google.com/analytics/devguides/reporting/data/v1/rest/v1beta/ResponseMetaData
func warnings(notes []string, metadata any) []string {
	samples, _ := List(metadata, "samplingMetadatas")
	for _, one := range []struct {
		name string
		is   bool
	}{{Grouped, At(metadata, "dataLossFromOtherRow") == true}, {Hidden, At(metadata, "subjectToThresholding") == true}, {Sampled, len(samples) > 0}} {
		if one.is && !slices.Contains(notes, one.name) {
			notes = append(notes, one.name)
		}
	}

	return notes
}

func isRejected(err error) bool { return Is(err, Rejected) }

// searchConsole reads what people searched for before they came to a site.
type searchConsole struct{}

func (searchConsole) Spec() *Spec {
	return &Spec{
		Name: "google_search_console", Title: "Google Search Console", Category: Analytics, Version: "v3",
		Docs:   "https://developers.google.com/webmaster-tools/v1/searchanalytics/query",
		Auth:   Auth{OAuth: google("https://www.googleapis.com/auth/webmasters.readonly")},
		Limits: []Limit{{Requests: 120, Per: time.Minute}}, Hours: 6,
	}
}

func (searchConsole) Check(ctx context.Context, s *Session) (*Identity, error) {
	return googleIdentity(ctx, s)
}

func (searchConsole) Accounts(ctx context.Context, s *Session) ([]Account, error) {
	answer, err := s.Ask(ctx, &Call{URL: s.Base(searchAPI) + "/sites", Sign: s.Bearer})
	if err != nil {
		return nil, err
	}
	var accounts []Account
	sites, _ := List(answer, "siteEntry")
	for _, site := range sites {
		if address := plain(At(site, "siteUrl")); plain(At(site, "permissionLevel")) != "siteUnverifiedUser" {
			accounts = append(accounts, Account{ID: address, Name: strings.TrimPrefix(address, "sc-domain:"), Timezone: "America/Los_Angeles"})
		}
	}

	return accounts, nil
}

func (searchConsole) Tables(*Account) ([]Table, error) {
	daily := func(name string, by ...Column) Table {
		table := Table{
			Name: name, Mode: Window, Date: "date", Key: []string{"date"}, Again: 5, History: 395, Part: 7, Settles: 3,
			Columns: slices.Concat([]Column{{Name: "date", Type: Date, From: "date"}}, by, []Column{
				{Name: "clicks", Type: Integer}, {Name: "impressions", Type: Integer}, {Name: "click_rate", Type: Number, From: "ctr", Percent: true},
				{Name: "position", Type: Number},
			}),
		}
		for _, column := range by {
			table.Key = append(table.Key, column.Name)
		}

		return table
	}
	text := func(name, from string) Column { return Column{Name: name, Type: Text, From: from} }

	return []Table{
		daily("totals"), daily("queries", text("query", "query")), daily("pages", text("page", "page")), daily("devices", text("device", "device")),
		daily("places", text("country", "country")),
	}, nil
}

func (searchConsole) Read(ctx context.Context, s *Session, r *Request, row func([]any) error) (*Next, error) {
	dimensions := []any{}
	for _, name := range r.Table.Key {
		dimensions = append(dimensions, r.Table.Column(name).From)
	}
	call := &Call{URL: s.Base(searchAPI) + "/sites/" + url.QueryEscape(r.Account.ID) + "/searchAnalytics/query", Sign: s.Bearer, JSON: map[string]any{
		"startDate": Day(r.Since), "endDate": Day(r.Until.AddDate(0, 0, -1)), "dimensions": dimensions, "dataState": "all",
	}}
	mapper := &Mapper{Columns: r.Columns, Zone: r.Account.Zone()}
	paging := Paging{Kind: ByOffset, Param: "startRow", SizeParam: "rowLimit", Size: 25_000}
	_, err := s.Each(ctx, call, "rows", paging, "", func(_ any, records []any) (bool, error) {
		for _, record := range records {
			keys, _ := List(record, "keys")
			if len(keys) != len(dimensions) {
				return false, fail(Unexpected, "keys")
			}
			cells, err := mapper.RowOf(func(c Column) any {
				if i := slices.Index(dimensions, any(c.From)); i >= 0 {
					return keys[i]
				}
				if c.From != "" {
					return At(record, c.From)
				}

				return At(record, c.Name)
			})
			if err == nil {
				err = row(cells)
			}
			if err != nil {
				return false, err
			}
		}

		return true, nil
	})

	return &Next{Missing: mapper.Missing()}, err
}
