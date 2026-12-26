package connector

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"app/engine/ordered"
)

const (
	tiktokAdsAPI = "https://business-api.tiktok.com/open_api/v1.3"
	// advertisers is the field of the connection with the ad accounts that the person chose there.
	advertisers = "advertisers"
)

// tiktokAds reads the campaigns of an ad account.
type tiktokAds struct{}

func (tiktokAds) Spec() *Spec {
	return &Spec{
		Name: "tiktok_ads", Title: "TikTok Ads", Category: Ads, Version: "v1.3",
		Docs: "https://business-api.tiktok.com/portal/docs?id=1740302848100353",
		Auth: Auth{OAuth: &OAuth{
			App: "tiktok_ads", Authorize: "https://business-api.tiktok.com/portal/auth", Token: tiktokAdsAPI + "/oauth2/access_token/", ClientName: "app_id",
			// The token does not end, and only comes with the accounts that it opens.
			Trade: func(ctx context.Context, s *Session, app *App, code string, _ time.Time) (*Tokens, error) {
				answer, err := s.Ask(ctx, &Call{URL: s.Base(tiktokAdsAPI + "/oauth2/access_token/"), Judge: judgeTikTokAds, JSON: map[string]any{
					"app_id": app.ClientID, "secret": app.ClientSecret, "auth_code": code,
				}})
				if err != nil {
					return nil, err
				}
				var ids []string
				list, _ := List(answer, "data.advertiser_ids")
				for _, id := range list {
					ids = append(ids, plain(id))
				}
				token := plain(At(answer, "data.access_token"))
				if token == "" || len(ids) == 0 {
					return nil, fail(Unexpected, "access_token")
				}

				return &Tokens{Access: token, Kept: map[string]string{advertisers: strings.Join(ids, ",")}}, nil
			},
		}, Asks: []Ask{
			// What the app may do is chosen when it is registered.
			{http.MethodGet, tiktokAdsAPI, "/advertiser/info/"}, {http.MethodGet, tiktokAdsAPI, "/report/integrated/get/"}, {http.MethodGet, tiktokAdsAPI, "/campaign/get/"},
		}},
		Limits: []Limit{{Requests: 60, Per: time.Minute}}, Hours: 3,
	}
}

func tiktokAdsCall(s *Session, path string, query map[string]any) (*Call, error) {
	written := url.Values{}
	for name, value := range query {
		text, ok := value.(string)
		if !ok {
			list, err := json.Marshal(value)
			if err != nil {
				return nil, err
			}
			text = string(list)
		}
		written.Set(name, text)
	}

	return &Call{URL: s.Base(tiktokAdsAPI) + path, Query: written, Judge: judgeTikTokAds, Sign: func(r *http.Request) { r.Header.Set("Access-Token", s.Token) }}, nil
}

// judgeTikTokAds reads the code, for the status is always 200:
// https://business-api.tiktok.com/portal/docs?id=1737172488964097
func judgeTikTokAds(answer *Answer) error {
	if err := judge(answer); err != nil {
		return err
	}
	decoded, _ := ordered.Decode(answer.Body)
	code, err := strconv.Atoi(plain(At(decoded, "code")))
	if err != nil {
		return fail(Unexpected, "code")
	}
	failure := &Failure{Code: Rejected, Status: answer.Status, Reason: strconv.Itoa(code)}
	switch {
	case code == 0:
		return nil
	case slices.Contains([]int{40101, 40102, 40104, 40105, 40106, 40110}, code):
		failure.Code = Unauthorized
	case code == 40001, code == 40118:
		failure.Code = Forbidden
	case slices.Contains([]int{40016, 40100, 40132, 40133}, code):
		failure.Code, failure.After = Limited, waitOf(answer.Header)
	case code == 40300:
		failure.Code = Missing
	case code >= 50000:
		failure.Code = Unavailable
	}

	return failure
}

func (t tiktokAds) Check(ctx context.Context, s *Session) (*Identity, error) {
	accounts, err := t.Accounts(ctx, s)
	if err != nil {
		return nil, err
	}
	if len(accounts) == 0 {
		return nil, fail(Missing, "accounts")
	}

	return &Identity{Name: accounts[0].Name}, nil
}

func (tiktokAds) Accounts(ctx context.Context, s *Session) ([]Account, error) {
	var accounts []Account
	for some := range slices.Chunk(strings.FieldsFunc(s.Fields[advertisers], func(r rune) bool { return r == ',' }), 50) {
		call, err := tiktokAdsCall(s, "/advertiser/info/", map[string]any{"advertiser_ids": some, "fields": []string{"advertiser_id", "name", "currency", "timezone"}})
		if err != nil {
			return nil, err
		}
		answer, err := s.Ask(ctx, call)
		if err != nil {
			return nil, err
		}
		list, _ := List(answer, "data.list")
		for _, one := range list {
			accounts = append(accounts, Account{
				ID: plain(At(one, "advertiser_id")), Name: plain(At(one, "name")), Currency: plain(At(one, "currency")), Timezone: plain(At(one, "timezone")),
			})
		}
	}

	return accounts, nil
}

func (tiktokAds) Tables(*Account) ([]Table, error) {
	count := func(name, from string) Column { return Column{Name: name, Type: Integer, From: "metrics." + from} }
	money := func(name, from string) Column {
		return Column{Name: name, Type: Number, Money: true, From: "metrics." + from}
	}
	numbers := []Column{
		money("spend", "spend"), count("impressions", "impressions"), count("clicks", "clicks"), count("engagement", "engagements"), count("video_views", "video_play_actions"),
		count("likes", "likes"), count("comments", "comments"), count("shares", "shares"), count("new_followers", "follows"), count("conversions", "conversion"),
		count("leads", "form"), count("purchases", "complete_payment"), money("purchase_value", "total_complete_payment_rate"),
		count("reach", "reach"),
	}

	return adTables(Table{Again: 28, History: 395, Part: 30, Settles: 2}, "dimensions.stat_time_day", "dimensions.campaign_id", numbers, []Column{
		{Name: "campaign_id", Type: Text}, {Name: "campaign", Type: Text, From: "campaign_name"}, {Name: "status", Type: Text, From: "operation_status"},
		{Name: "objective", Type: Text, From: "objective_type"},
	}), nil
}

func (tiktokAds) Read(ctx context.Context, s *Session, r *Request, row func([]any) error) (*Next, error) {
	mapper := &Mapper{Columns: r.Columns, Zone: r.Account.Zone()}
	paging := Paging{Kind: ByPage, Param: "page", SizeParam: "page_size", Size: 1000, First: 1, Total: "data.page_info.total_page"}
	path, query := "/campaign/get/", map[string]any{"advertiser_id": r.Account.ID}
	if r.Table.Name != "campaigns" {
		metrics := []string{}
		for _, column := range r.Columns {
			if name, ok := strings.CutPrefix(column.From, "metrics."); ok {
				metrics = append(metrics, name)
			}
		}
		path = "/report/integrated/get/"
		query["report_type"], query["start_date"], query["end_date"] = "BASIC", Day(r.Since), Day(r.Until.AddDate(0, 0, -1))
		query["data_level"], query["dimensions"] = "AUCTION_ADVERTISER", []string{"advertiser_id", "stat_time_day"}
		if r.Table.Name == "by_campaign" {
			metrics = append(metrics, "campaign_name")
			query["data_level"], query["dimensions"] = "AUCTION_CAMPAIGN", []string{"campaign_id", "stat_time_day"}
			// Without it, what a campaign spent goes away when somebody deletes it.
			query["filtering"] = []any{map[string]string{"field_name": "campaign_status", "filter_type": "IN", "filter_value": `["STATUS_ALL"]`}}
		}
		query["metrics"] = metrics
	}
	call, err := tiktokAdsCall(s, path, query)
	if err != nil {
		return nil, err
	}
	_, err = s.Each(ctx, call, "data.list", paging, "", func(_ any, records []any) (bool, error) {
		for _, record := range records {
			cells, err := mapper.RowOf(func(c Column) any {
				switch {
				case c.From == "":
					if c.Name == "campaign" {
						return At(record, "metrics.campaign_name")
					}

					return At(record, c.Name)
				case At(record, c.From) == "-":
					return nil // it has none
				}

				return At(record, c.From)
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
