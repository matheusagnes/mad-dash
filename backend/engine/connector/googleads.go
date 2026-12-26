package connector

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"

	"app/engine/ordered"
)

const (
	adsVersion   = "v26"
	googleAdsAPI = "https://googleads.googleapis.com/" + adsVersion + "/customers"
)

// googleAds reads the campaigns of an account, also through the manager account of an agency.
// The access is the one of the project of the app. Developer tokens ended on September 9, 2026, and the
// header is ignored: https://developers.google.com/google-ads/api/docs/get-started/dev-token
type googleAds struct{}

func (googleAds) Spec() *Spec {
	// There is no permission only to read: https://developers.google.com/google-ads/api/docs/oauth/internals
	login := google("https://www.googleapis.com/auth/adwords")
	login.WritesToo = true
	asks := []Ask{
		{http.MethodGet, googleUserinfo, ""}, {http.MethodGet, googleAdsAPI, ":listAccessibleCustomers"}, {http.MethodPost, googleAdsAPI, "/*/googleAds:search"},
	}

	return &Spec{
		Name: "google_ads", Title: "Google Ads", Category: Ads, Version: adsVersion,
		Docs: "https://developers.google.com/google-ads/api/rest/common/search", Ends: "2027-11-30",
		Auth:   Auth{OAuth: login, Asks: asks},
		Limits: []Limit{{Requests: 60, Per: time.Minute}}, Hours: 1,
	}
}

func (googleAds) Check(ctx context.Context, s *Session) (*Identity, error) {
	return googleIdentity(ctx, s)
}

// judgeAds finds the code of the error inside of the details.
func judgeAds(answer *Answer) error {
	err := judge(answer)
	failure, ok := errors.AsType[*Failure](err)
	if !ok {
		return err
	}
	decoded, _ := ordered.Decode(answer.Body)
	details, _ := List(decoded, "error.details")
	for _, detail := range details {
		for _, code := range ordered.Entries(At(detail, "errors.0.errorCode")) {
			if found := reason(code); found != "" {
				failure.Reason = found
			}
		}
	}

	return failure
}

// search asks a question about a customer. Login is the manager that the person reaches it by.
func (googleAds) search(ctx context.Context, s *Session, customer, login, query string, each func([]any) error) error {
	call := &Call{
		URL: s.Base(googleAdsAPI) + "/" + customer + "/googleAds:search", JSON: map[string]any{"query": query}, Sign: s.Bearer, Judge: judgeAds, Header: http.Header{},
	}
	if login != "" {
		call.Header.Set("login-customer-id", login)
	}
	_, err := s.Each(ctx, call, "results", Paging{Kind: ByCursor, Param: "pageToken", Next: "nextPageToken"}, "", func(_ any, records []any) (bool, error) {
		return true, each(records)
	})

	return err
}

func (g googleAds) Accounts(ctx context.Context, s *Session) ([]Account, error) {
	answer, err := s.Ask(ctx, &Call{URL: s.Base(googleAdsAPI) + ":listAccessibleCustomers", Sign: s.Bearer, Judge: judgeAds})
	if err != nil {
		return nil, err
	}
	roots, _ := List(answer, "resourceNames")
	var accounts []Account
	var refused error
	for _, root := range roots {
		login := strings.TrimPrefix(plain(root), "customers/")
		err := g.search(ctx, s, login, login, `SELECT customer_client.id, customer_client.descriptive_name, customer_client.currency_code, customer_client.time_zone, `+
			`customer_client.manager FROM customer_client WHERE customer_client.status = 'ENABLED'`, func(records []any) error {
			for _, record := range records {
				one := At(record, "customerClient")
				id := plain(At(one, "id"))
				// A manager has no ads of its own. The same account may come by two of them.
				if At(one, "manager") == true || slices.ContainsFunc(accounts, func(a Account) bool { return a.ID == id }) {
					continue
				}
				accounts = append(accounts, Account{
					ID: id, Name: plain(At(one, "descriptiveName")), Currency: plain(At(one, "currencyCode")), Timezone: plain(At(one, "timeZone")), Details: map[string]string{"login": login},
				})
			}

			return nil
		})
		// One that was closed does not hide the others.
		if Is(err, Forbidden, Rejected) {
			refused = err
		} else if err != nil {
			return nil, err
		}
	}
	if len(accounts) == 0 {
		return nil, refused
	}

	return accounts, nil
}

// The table of the service that each of ours is from.
var fromAds = map[string]string{"totals": "customer", "by_campaign": "campaign", "by_ad_group": "ad_group", "by_keyword": "keyword_view"}

func (googleAds) Tables(*Account) ([]Table, error) {
	text := func(name, from string) Column { return Column{Name: name, Type: Text, From: from} }
	campaign := []Column{text("campaign_id", "campaign.id"), text("campaign", "campaign.name")}
	group := []Column{text("ad_group_id", "adGroup.id"), text("ad_group", "adGroup.name")}
	numbers := []Column{
		{Name: "spend", Type: Number, Money: true, From: "metrics.costMicros", Divide: 1e6}, {Name: "impressions", Type: Integer, From: "metrics.impressions"},
		{Name: "clicks", Type: Integer, From: "metrics.clicks"}, {Name: "conversions", Type: Number, From: "metrics.conversions"},
		{Name: "conversion_value", Type: Number, Money: true, From: "metrics.conversionsValue"},
	}
	daily := func(name string, key []string, columns ...[]Column) Table {
		return Table{
			Name: name, Mode: Window, Date: "date", Key: append([]string{"date"}, key...), Again: 30, History: 395, Part: 30, Settles: 1,
			Columns: slices.Concat(append(append([][]Column{{{Name: "date", Type: Date, From: "segments.date"}}}, columns...), numbers)...),
		}
	}

	return []Table{
		daily("totals", nil),
		daily("by_campaign", []string{"campaign_id"}, campaign, []Column{text("status", "campaign.status"), text("channel", "campaign.advertisingChannelType")}),
		daily("by_ad_group", []string{"ad_group_id"}, campaign, group),
		daily("by_keyword", []string{"ad_group_id", "keyword_id"}, campaign, group, []Column{
			text("keyword_id", "adGroupCriterion.criterionId"), text("keyword", "adGroupCriterion.keyword.text"), text("match_type", "adGroupCriterion.keyword.matchType"),
		}),
	}, nil
}

func (g googleAds) Read(ctx context.Context, s *Session, r *Request, row func([]any) error) (*Next, error) {
	return g.rows(ctx, s, r, fromAds[r.Table.Name], "segments.date BETWEEN '"+Day(r.Since)+"' AND '"+Day(r.Until.AddDate(0, 0, -1))+"'", row)
}

// rows gives what one of the tables of the service has.
func (g googleAds) rows(ctx context.Context, s *Session, r *Request, from, where string, row func([]any) error) (*Next, error) {
	names := make([]string, len(r.Columns))
	for i, column := range r.Columns {
		names[i] = underscored(column.From)
		if whole, _, inside := strings.Cut(names[i], ".contact_details."); inside {
			names[i] = whole + ".contact_details" // which is only given whole
		}
	}
	query := "SELECT " + strings.Join(slices.Compact(names), ", ") + " FROM " + from + " WHERE " + where
	mapper := &Mapper{Columns: r.Columns, Zone: r.Account.Zone()}
	err := g.search(ctx, s, r.Account.ID, r.Account.Details["login"], query, func(records []any) error { return mapper.each(records, row) })

	return &Next{Missing: mapper.Missing()}, err
}

// underscored writes a name as the questions have it, and not as the answers do.
func underscored(name string) string {
	var written strings.Builder
	for _, letter := range name {
		if unicode.IsUpper(letter) {
			written.WriteByte('_')
		}
		written.WriteRune(unicode.ToLower(letter))
	}

	return written.String()
}
