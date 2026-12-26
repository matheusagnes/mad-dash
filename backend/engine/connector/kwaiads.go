package connector

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"app/engine/ordered"
)

const (
	kwaiAPI   = "https://developers.kwai.com/rest/n/mapi/report"
	kwaiLogin = "https://business.kwai.com/oauth/token"
)

// kwaiAds reads the campaigns of the accounts of a company, or of an agency. Kwai gives the credential by
// e-mail, after somebody asks for it.
var kwaiAds = &lister{
	spec: Spec{
		Name: "kwai_ads", Title: "Kwai Ads", Category: Ads, Version: "mapi", Docs: "https://developers.kwai.com/documentation",
		Auth: Auth{
			Fields: append(typed("clientId", "clientSecret!", "refreshToken!"), Field{Name: "corpId"}, Field{Name: "agentId"}),
			Enter:  kwaiEnter,
			// The same credential may also change campaigns, when somebody asked for it.
			Asks: []Ask{
				{http.MethodPost, kwaiLogin, ""}, {http.MethodPost, kwaiAPI, "/crmAccountQueryByAgentOrCorp"},
				{http.MethodPost, kwaiAPI, "/dspAccountEffectQuery"}, {http.MethodPost, kwaiAPI, "/dspCampaignEffectQuery"},
			},
		},
		// Each account has 1,000 a day in each table.
		Limits: []Limit{{Requests: 60, Per: time.Minute}}, Hours: 3,
	},
	who: func(ctx context.Context, s *Session) (*Identity, error) {
		accounts, err := kwaiAccounts(ctx, s)
		if err != nil {
			return nil, err
		}
		if len(accounts) == 0 {
			return nil, fail(Missing, "accounts")
		}

		return &Identity{Name: accounts[0].Name}, nil
	},
	accounts: kwaiAccounts,
	feeds:    kwaiFeeds(),
}

// kwaiEnter keeps the way to renew that came last, because each answer has one.
func kwaiEnter(ctx context.Context, s *Session, now time.Time) (*Tokens, error) {
	tokens, err := enter(kwaiLogin, func(s *Session) *Call {
		return &Call{Method: http.MethodPost, Query: url.Values{
			"grant_type": {"refresh_token"}, "refresh_token": {s.Fields["refreshToken"]}, "client_id": {s.Fields["clientId"]}, "client_secret": {s.Fields["clientSecret"]},
		}}
	})(ctx, s, now)
	if err == nil && tokens.Refresh != "" {
		tokens.Kept = map[string]string{"refreshToken": tokens.Refresh}
	}

	return tokens, err
}

func kwaiCall(s *Session, path string, question map[string]any) *Call {
	return &Call{URL: s.Base(kwaiAPI) + path, JSON: question, Judge: judgeKwai, Sign: func(r *http.Request) { r.Header.Set("Access-Token", s.Token) }}
}

// judgeKwai reads the status that is inside of the answer, for the one of HTTP is almost always 200.
func judgeKwai(answer *Answer) error {
	if err := judge(answer); err != nil {
		return err
	}
	decoded, _ := ordered.Decode(answer.Body)
	status, err := strconv.Atoi(plain(At(decoded, "status")))
	if err != nil {
		return fail(Unexpected, "status")
	}
	failure := &Failure{Code: Rejected, Status: answer.Status, Reason: strconv.Itoa(status)}
	switch {
	case status == http.StatusOK:
		return nil
	case status == http.StatusUnauthorized:
		failure.Code = Unauthorized
	case status == http.StatusPreconditionFailed:
		failure.Code = Forbidden
	case status == http.StatusTooManyRequests:
		failure.Code, failure.After = Limited, waitOf(answer.Header)
	case status >= http.StatusInternalServerError:
		failure.Code = Unavailable
	}

	return failure
}

func kwaiPages(size int) Paging {
	return Paging{Kind: ByPage, Param: "pageNo", Number: true, First: 1, SizeParam: "pageSize", Size: size}
}

func kwaiAccounts(ctx context.Context, s *Session) ([]Account, error) {
	question := map[string]any{}
	for _, name := range []string{"corpId", "agentId"} { // the service takes only one of the two
		if text := s.Fields[name]; text != "" {
			id, err := strconv.ParseInt(text, 10, 64)
			if err != nil {
				return nil, fail(Rejected, name)
			}
			question[name] = id

			break
		}
	}
	if len(question) == 0 {
		return nil, fail(Rejected, "corpId")
	}
	var accounts []Account
	_, err := s.Each(ctx, kwaiCall(s, "/crmAccountQueryByAgentOrCorp", question), "data.data", kwaiPages(200), "", func(_ any, found []any) (bool, error) {
		for _, one := range found {
			account := Account{ID: plain(At(one, "accountId")), Name: plain(At(one, "accountName")), Currency: plain(At(one, "currency"))}
			if account.Name == "" {
				account.Name = plain(At(one, "legalEntityName"))
			}
			if account.Currency == "BRL" {
				account.Timezone = zones["BR"]
			}
			accounts = append(accounts, account)
		}

		return true, nil
	})

	return accounts, err
}

func kwaiFeeds() []feed {
	numbers := []Column{{Name: "spend", Type: Number, Money: true, From: "cost", Divide: 1e6}}
	for _, one := range [][2]string{
		{"impressions", "exposure"}, {"clicks", "click"}, {"conversions", "action"}, {"video_views", "play3s"}, {"video_completes", "playFinished"},
		{"registrations", "registration"}, {"add_to_cart", "addToCart"}, {"installs", "activation"}, {"landing_page_views", "pageView"},
	} {
		numbers = append(numbers, Column{Name: one[0], Type: Integer, From: one[1]})
	}
	tables := adTables(Table{Again: 14, History: 365, Part: 30, Settles: 2}, "time", "campaignId", numbers, nil)[:2]
	tables[1].Column("campaign").From = "campaignName"
	feeds := make([]feed, len(tables))
	for i, table := range tables {
		path := []string{"/dspAccountEffectQuery", "/dspCampaignEffectQuery"}[i]
		feeds[i] = feed{Table: table, records: "data.data", paging: kwaiPages(500), calls: func(s *Session, r *Request) []*Call {
			first, last := edges(r)
			_, offset := first.Zone()
			account, _ := strconv.ParseInt(r.Account.ID, 10, 64)

			return []*Call{kwaiCall(s, path, map[string]any{
				"accountId": account, "granularity": 3, "timeZoneIana": fmt.Sprintf("UTC%+d", offset/3600),
				"dataBeginTime": first.UnixMilli(), "dataEndTime": last.UnixMilli(),
			})}
		}}
	}

	return feeds
}
