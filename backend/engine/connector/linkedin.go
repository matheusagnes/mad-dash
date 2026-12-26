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
	linkedinAPI     = "https://api.linkedin.com/rest"
	linkedinVersion = "202611"
)

// atLinkedin is the login of the ads and of the pages. Only some apps get a way to renew: without
// one, the person signs in again every 60 days.
func atLinkedin(scopes ...string) *OAuth {
	return &OAuth{
		App: "linkedin", Authorize: "https://www.linkedin.com/oauth/v2/authorization", Token: "https://www.linkedin.com/oauth/v2/accessToken", Scopes: scopes,
	}
}

// linkedinCall takes the question already written: the parentheses of this API are part of it, and
// it refuses them as %28.
func linkedinCall(s *Session, path, question string) *Call {
	return &Call{URL: s.Base(linkedinAPI) + path + "?" + question, Sign: s.Bearer, Header: http.Header{
		"Linkedin-Version": {linkedinVersion}, "X-Restli-Protocol-Version": {"2.0.0"},
	}}
}

// linkedinAds reads the campaigns of an ad account.
type linkedinAds struct{}

func (linkedinAds) Spec() *Spec {
	return &Spec{
		Name: "linkedin_ads", Title: "LinkedIn Ads", Category: Ads, Version: linkedinVersion,
		Docs: "https://learn.microsoft.com/en-us/linkedin/marketing/integrations/ads-reporting/ads-reporting", Ends: "2027-11-15",
		Auth:   Auth{OAuth: atLinkedin("r_ads", "r_ads_reporting")},
		Limits: []Limit{{Requests: 60, Per: time.Minute}}, Hours: 3,
	}
}

var linkedinCursor = Paging{Kind: ByCursor, Param: "pageToken", SizeParam: "pageSize", Size: 1000, Next: "metadata.nextPageToken"}

func (l linkedinAds) Check(ctx context.Context, s *Session) (*Identity, error) {
	// The permission to read the ads does not say who the person is.
	accounts, err := l.Accounts(ctx, s)
	if err != nil {
		return nil, err
	}
	if len(accounts) == 0 {
		return nil, fail(Missing, "accounts")
	}

	return &Identity{Name: accounts[0].Name}, nil
}

func (linkedinAds) Accounts(ctx context.Context, s *Session) ([]Account, error) {
	var accounts []Account
	_, err := s.Each(ctx, linkedinCall(s, "/adAccounts", "q=search"), "elements", linkedinCursor, "", func(_ any, records []any) (bool, error) {
		for _, one := range records {
			if At(one, "test") != true {
				accounts = append(accounts, Account{ID: plain(At(one, "id")), Name: plain(At(one, "name")), Currency: plain(At(one, "currency"))})
			}
		}

		return true, nil
	})

	return accounts, err
}

func (linkedinAds) Tables(*Account) ([]Table, error) {
	count := func(name, from string) Column { return Column{Name: name, Type: Integer, From: from} }
	money := func(name, from string) Column { return Column{Name: name, Type: Number, Money: true, From: from} }

	return adTables(Table{Again: 30, History: 395, Part: 30, Settles: 2}, "dateRange.start", "pivotValues.0", []Column{
		money("spend", "costInLocalCurrency"), count("impressions", "impressions"), count("clicks", "clicks"), count("link_clicks", "landingPageClicks"),
		count("engagement", "totalEngagements"), count("video_views", "videoViews"), count("leads", "oneClickLeads"), count("new_followers", "follows"),
		count("conversions", "externalWebsiteConversions"), money("conversion_value", "conversionValueInLocalCurrency"),
	}, []Column{
		{Name: "campaign_id", Type: Text, From: "id"}, {Name: "campaign", Type: Text, From: "name"}, {Name: "status", Type: Text},
		{Name: "objective", Type: Text, From: "objectiveType"},
	}), nil
}

const (
	campaignURN = "urn:li:sponsoredCampaign:"
	// mostElements is where the network cuts an answer, without a word.
	mostElements = 15_000
)

func (l linkedinAds) Read(ctx context.Context, s *Session, r *Request, row func([]any) error) (*Next, error) {
	mapper := &Mapper{Columns: r.Columns, Zone: r.Account.Zone()}
	names := map[string]any{}
	if r.Table.Name != "totals" {
		call := linkedinCall(s, "/adAccounts/"+url.PathEscape(r.Account.ID)+"/adCampaigns", "q=search")
		_, err := s.Each(ctx, call, "elements", linkedinCursor, "", func(_ any, campaigns []any) (bool, error) {
			if r.Table.Name == "campaigns" {
				return true, mapper.each(campaigns, row)
			}
			for _, campaign := range campaigns {
				names[plain(At(campaign, "id"))] = At(campaign, "name")
			}

			return true, nil
		})
		if err != nil || r.Table.Name == "campaigns" {
			return &Next{Missing: mapper.Missing()}, err
		}
	}
	records, err := l.analytics(ctx, s, r, r.Since, r.Until)
	if err != nil {
		return nil, err
	}
	for _, record := range records {
		campaign := strings.TrimPrefix(plain(At(record, "pivotValues.0")), campaignURN)
		cells, err := mapper.RowOf(func(c Column) any {
			switch c.Name {
			case "date":
				return dayOf(At(record, c.From))
			case "campaign_id":
				return campaign
			case "campaign":
				return names[campaign]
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

	return &Next{Missing: mapper.Missing()}, nil
}

func (l linkedinAds) analytics(ctx context.Context, s *Session, r *Request, since, until time.Time) ([]any, error) {
	written := func(day time.Time) string {
		return fmt.Sprintf("(year:%d,month:%d,day:%d)", day.Year(), day.Month(), day.Day())
	}
	pivot, fields := "ACCOUNT", []string{"dateRange", "pivotValues"}
	if r.Table.Name == "by_campaign" {
		pivot = "CAMPAIGN"
	}
	for _, column := range r.Columns {
		if column.Type == Integer || column.Type == Number {
			fields = append(fields, column.From)
		}
	}
	answer, err := s.Ask(ctx, linkedinCall(s, "/adAnalytics", fmt.Sprintf(
		"q=analytics&pivot=%s&timeGranularity=DAILY&dateRange=(start:%s,end:%s)&accounts=List(%s)&fields=%s",
		pivot, written(since), written(until.AddDate(0, 0, -1)), url.QueryEscape("urn:li:sponsoredAccount:"+r.Account.ID), strings.Join(fields, ","),
	)))
	if err != nil {
		return nil, err
	}
	found, ok := List(answer, "elements")
	if !ok {
		return nil, fail(Unexpected, "records")
	}
	days := int(until.Sub(since) / (24 * time.Hour))
	if len(found) < mostElements {
		return found, nil
	}
	if days < 2 {
		return nil, fail(TooLarge, "elements")
	}
	middle := since.AddDate(0, 0, days/2)
	first, err := l.analytics(ctx, s, r, since, middle)
	if err != nil {
		return nil, err
	}
	second, err := l.analytics(ctx, s, r, middle, until)

	return append(first, second...), err
}

// dayOf reads a date that comes in three numbers.
func dayOf(date any) any {
	var parts [3]int64
	for i, name := range []string{"year", "month", "day"} {
		part, ok := At(date, name).(int64)
		if !ok {
			return nil
		}
		parts[i] = part
	}

	return fmt.Sprintf("%04d-%02d-%02d", parts[0], parts[1], parts[2])
}
