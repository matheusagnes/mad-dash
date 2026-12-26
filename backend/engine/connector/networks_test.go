package connector

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// bearer refuses whoever comes without the token of the test.
func withToken(t *testing.T, answer http.HandlerFunc) *fake {
	return serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+secret && r.Header.Get("Access-Token") != secret {
			w.WriteHeader(http.StatusUnauthorized)

			return
		}
		answer(w, r)
	})
}

func (f *fake) of(bases ...string) *Session {
	s := f.session(map[string]string{})
	s.Token, s.Bases = secret, map[string]string{}
	for _, base := range bases {
		s.Bases[base] = f.URL
	}

	return s
}

func body(t *testing.T, r *http.Request) (sent map[string]any) {
	t.Helper()
	if err := json.UnmarshalRead(r.Body, &sent); err != nil {
		t.Error(err)
	}

	return sent
}

func TestYouTube(t *testing.T) {
	gone := ""
	f := withToken(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/channels":
			switch r.FormValue("part") {
			case "snippet":
				fmt.Fprint(w, `{"items": [{"id": "UC1", "snippet": {"title": "Loja"}}]}`)
			case "statistics":
				fmt.Fprint(w, `{"items": [{"id": "UC1", "statistics": {"subscriberCount": "1200", "videoCount": "2"}}]}`)
			case "contentDetails":
				fmt.Fprint(w, `{"items": [{"id": "UC1", "contentDetails": {"relatedPlaylists": {"uploads": "UU1"}}}]}`)
			}
		case "/playlistItems":
			if r.FormValue("playlistId") != "UU1" {
				t.Error(r.Form)
			}
			if r.FormValue("pageToken") == "" {
				fmt.Fprint(w, `{"items": [{"contentDetails": {"videoId": "v1"}}, {"contentDetails": {"videoId": "v2"}}], "nextPageToken": "p2"}`)
			} else {
				fmt.Fprint(w, `{"items": []}`)
			}
		case "/videos":
			if r.FormValue("id") != "v1,v2" {
				t.Error(r.Form)
			}
			fmt.Fprint(w, `{"items": [{"id": "v1", "snippet": {"title": "Um", "publishedAt": "2026-01-05T02:00:00Z"}, "statistics": {"viewCount": "90", "likeCount": "7"}},
				{"id": "v2", "snippet": {"title": "Dois", "publishedAt": "2026-01-06T12:00:00Z"}, "statistics": {"viewCount": "3", "likeCount": "0", "commentCount": "1"}}]}`)
		case "/reports":
			metrics := strings.Split(r.FormValue("metrics"), ",")
			if gone != "" && slices.Contains(metrics, gone) {
				w.WriteHeader(http.StatusBadRequest)

				return
			}
			if r.FormValue("ids") != "channel==UC1" || r.FormValue("startDate") > r.FormValue("endDate") {
				t.Error(r.Form)
			}
			if r.FormValue("dimensions") == "day,deviceType" {
				fmt.Fprint(w, `{"columnHeaders": [{"name": "day"}]}`)

				return
			}
			headers, row := `{"name": "day"}`, `"2026-01-05"`
			for i, metric := range metrics {
				headers += fmt.Sprintf(`, {"name": %q}`, metric)
				row += ", " + strconv.Itoa(i+1)
			}
			fmt.Fprintf(w, `{"columnHeaders": [%s], "rows": [[%s]]}`, headers, row)
		}
	})
	s := f.of(youtubeAPI)
	s.Bases[youtubeReports] = f.URL + "/reports"
	accounts, err := youtube{}.Accounts(t.Context(), s)
	if err != nil || len(accounts) != 1 || accounts[0].Name != "Loja" {
		t.Fatal(accounts, err)
	}
	account := &accounts[0]
	rows, next, err := readTable(t, youtube{}, s, account, "days", "date", "views", "watch_minutes", "lost_followers")
	if equal(t, rows, err, "2026-01-05 1 2 3"); next.Missing != nil {
		t.Error(next.Missing)
	}
	gone = "estimatedMinutesWatched"
	rows, next, err = readTable(t, youtube{}, s, account, "days", "date", "views", "watch_minutes", "lost_followers")
	if equal(t, rows, err, "2026-01-05 1 <nil> 2"); !slices.Equal(next.Missing, []string{"watch_minutes"}) {
		t.Error(next.Missing)
	}
	rows, _, err = readTable(t, youtube{}, s, account, "devices", "date", "device", "views")
	equal(t, rows, err)
	rows, _, err = readTable(t, youtube{}, s, account, "followers", "date", "followers", "posts")
	equal(t, rows, err, "2026-01-05 1200 2")
	// The first one is of the night before in Los Angeles, and hides its comments.
	rows, _, err = readTable(t, youtube{}, s, account, "posts", "date", "post_id", "link", "views", "comments")
	equal(t, rows, err, "2026-01-04 v1 https://www.youtube.com/watch?v=v1 90 <nil>", "2026-01-06 v2 https://www.youtube.com/watch?v=v2 3 1")
	s.Token = "old"
	if _, _, err := readTable(t, youtube{}, s, account, "posts", "post_id"); !Is(err, Unauthorized) {
		t.Error(err)
	}
}

func TestThreads(t *testing.T) {
	f := withToken(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/me":
			fmt.Fprint(w, `{"id": "9", "username": "loja"}`)
		case "/me/threads_insights":
			if r.FormValue("metric") == "followers_count" {
				if r.Form.Has("since") {
					t.Error("the followers have no period")
				}
				fmt.Fprint(w, `{"data": [{"name": "followers_count", "period": "day", "total_value": {"value": 55}}]}`)

				return
			}
			since, _ := strconv.ParseInt(r.FormValue("since"), 10, 64)
			if since < 1712991600 {
				refuseMeta(w, 100, 0)

				return
			}
			day := time.Unix(since, 0).UTC().Day()
			fmt.Fprintf(w, `{"data": [{"name": "views", "period": "day", "values": [{"value": %d, "end_time": "2026-01-06T08:00:00+0000"}]},
				{"name": "likes", "total_value": {"value": 2}}, {"name": "clicks", "link_total_values": [{"value": 3, "link_url": "https://a.example"}, {"value": 4, "link_url": "https://b.example"}]}]}`, day)
		case "/me/threads":
			fmt.Fprint(w, `{"data": [{"id": "t1", "media_type": "TEXT_POST", "text": "Oi", "permalink": "https://threads.example/t1", "timestamp": "2026-01-07T12:00:00+0000"},
				{"id": "t2", "media_type": "REPOST_FACADE", "permalink": "https://threads.example/t2", "timestamp": "2026-01-08T12:00:00+0000"}]}`)
		case "/t1/insights":
			fmt.Fprint(w, `{"data": [{"name": "views", "values": [{"value": 40}]}, {"name": "likes", "values": [{"value": 5}]}]}`)
		case "/t2/insights":
			fmt.Fprint(w, `{"data": []}`)
		}
	})
	s := f.of(threadsAPI)
	accounts, err := threads{}.Accounts(t.Context(), s)
	if err != nil || accounts[0].Name != "@loja" {
		t.Fatal(accounts, err)
	}
	rows, _, err := readTable(t, threads{}, s, &accounts[0], "days", "date", "views", "likes", "link_clicks")
	if err != nil || len(rows) != 6 || rows[0] != "2026-01-05 5 2 7" {
		t.Error(rows, err)
	}
	rows, _, err = readTable(t, threads{}, s, &accounts[0], "followers", "date", "followers")
	equal(t, rows, err, "2026-01-05 55")
	rows, _, err = readTable(t, threads{}, s, &accounts[0], "posts", "date", "post_id", "format", "views", "likes")
	equal(t, rows, err, "2026-01-07 t1 TEXT_POST 40 5", "2026-01-08 t2 REPOST_FACADE <nil> <nil>")
}

func TestTheTokenOfThreads(t *testing.T) {
	now := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/access_token":
			fmt.Fprint(w, `{"access_token": "short", "user_id": 9}`)
		case "/access_token":
			if r.FormValue("grant_type") != "th_exchange_token" || r.FormValue("access_token") != "short" || r.FormValue("client_secret") != "2" {
				t.Error(r.Form)
			}
			fmt.Fprint(w, `{"access_token": "long", "token_type": "bearer", "expires_in": 5183944}`)
		case "/refresh_access_token":
			if r.FormValue("grant_type") != "th_refresh_token" || r.FormValue("access_token") != "long" || r.Form.Has("client_secret") {
				t.Error(r.Form)
			}
			fmt.Fprint(w, `{"access_token": "longer", "token_type": "bearer", "expires_in": 5183944}`)
		}
	})
	s, login, app := f.session(nil), threads{}.Spec().Auth.OAuth, &App{ClientID: "1", ClientSecret: "2"}
	s.Bases = map[string]string{threadsHost: f.URL, threadsToken: f.URL + "/oauth/access_token"}
	tokens, err := login.Finish(t.Context(), s, app, "https://bi.example/connectors/callback", "c", "", now)
	if err != nil || tokens.Access != "long" || tokens.Until.Before(now.AddDate(0, 0, 59)) {
		t.Fatalf("%+v %v", tokens, err)
	}
	if tokens, err = login.Renew(t.Context(), s, app, tokens, now); err != nil || tokens.Access != "longer" {
		t.Errorf("%+v %v", tokens, err)
	}
}

func TestTikTok(t *testing.T) {
	refusal := ""
	f := withToken(t, func(w http.ResponseWriter, r *http.Request) {
		if refusal != "" {
			fmt.Fprintf(w, `{"data": {}, "error": {"code": %q, "message": "x", "log_id": "1"}}`, refusal)

			return
		}
		const fine = `"error": {"code": "ok", "message": "", "log_id": "1"}`
		switch r.URL.Path {
		case "/user/info/":
			fmt.Fprint(w, `{"data": {"user": {"open_id": "o1", "display_name": "Loja", "username": "loja", "follower_count": 10, "following_count": 2, "likes_count": 99, "video_count": 2}}, `+fine+`}`)
		case "/video/list/":
			asked := body(t, r)
			if r.Method != http.MethodPost || asked["max_count"] != float64(20) {
				t.Error(r.Method, asked)
			}
			switch asked["cursor"] {
			case nil:
				fmt.Fprint(w, `{"data": {"videos": [{"id": "1", "create_time": 1767614400, "video_description": "Oi", "share_url": "https://tiktok.example/1", "view_count": 7, "like_count": 1, "comment_count": 0, "share_count": 2}], "cursor": 1767614400000, "has_more": true}, `+fine+`}`)
			case float64(1767614400000):
				fmt.Fprint(w, `{"data": {"videos": [{"id": "2", "create_time": 1767700800, "video_description": "", "share_url": "https://tiktok.example/2", "view_count": 9, "like_count": 1, "comment_count": 0, "share_count": 2}], "cursor": 5, "has_more": false}, `+fine+`}`)
			default:
				t.Error("the cursor is not a number", asked)
			}
		}
	})
	s := f.of(tiktokAPI)
	accounts, err := tiktok.Accounts(t.Context(), s)
	if err != nil || accounts[0].Name != "@loja" {
		t.Fatal(accounts, err)
	}
	rows, _, err := readTable(t, tiktok, s, &accounts[0], "followers", "date", "followers", "posts", "all_likes")
	equal(t, rows, err, "2026-01-05 10 2 99")
	rows, _, err = readTable(t, tiktok, s, &accounts[0], "posts", "date", "post_id", "views")
	equal(t, rows, err, "2026-01-05 1 7", "2026-01-06 2 9")
	for code, wanted := range map[string]string{"access_token_invalid": Unauthorized, "scope_not_authorized": Forbidden, "invalid_params": Rejected} {
		refusal = code
		if _, _, err := readTable(t, tiktok, s, &accounts[0], "followers", "followers"); !Is(err, wanted) {
			t.Error(code, err)
		}
	}
	address := tiktok.Spec().Auth.OAuth.Start(s, &App{ClientID: "key"}, "https://bi.example/connectors/callback", "s", "")
	if !strings.Contains(address, "client_key=key") || strings.Contains(address, "client_id") || !strings.Contains(address, "video.list") {
		t.Error(address)
	}
}

func TestPinterest(t *testing.T) {
	f := withToken(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/user_account":
			fmt.Fprint(w, `{"id": "5", "username": "loja", "follower_count": 30, "following_count": 1, "pin_count": 2}`)
		case "/user_account/analytics":
			fmt.Fprintf(w, `{"all": {"daily_metrics": [{"date": %q, "data_status": "READY", "metrics": {"IMPRESSION": 100, "ENGAGEMENT": 9, "PIN_CLICK": 5, "OUTBOUND_CLICK": 2, "SAVE": 1}}], "summary_metrics": {}}}`, r.FormValue("start_date"))
		case "/pins":
			if r.FormValue("bookmark") == "" {
				fmt.Fprint(w, `{"items": [{"id": "1", "created_at": "2026-01-05T10:00:00", "title": "Bolo", "pin_metrics": {"lifetime_metrics": {"pin_click": 3, "impression": 40, "clickthrough": 1, "reaction": 2, "comment": 0}}}], "bookmark": "b2"}`)
			} else {
				fmt.Fprint(w, `{"items": [{"id": "2", "created_at": "2022-01-05T10:00:00", "title": null, "pin_metrics": null}], "bookmark": null}`)
			}
		case "/ad_accounts":
			fmt.Fprint(w, `{"items": [{"id": "7", "name": "Loja", "currency": "BRL", "time_zone": "America/Sao_Paulo"}], "bookmark": null}`)
		case "/ad_accounts/7/analytics":
			fmt.Fprint(w, `[{"DATE": "2026-01-05", "AD_ACCOUNT_ID": "7", "SPEND_IN_MICRO_DOLLAR": 12340000, "TOTAL_IMPRESSION": 1000}]`)
		case "/ad_accounts/7/campaigns":
			fmt.Fprint(w, `{"items": [{"id": "c1", "name": "Natal", "status": "ACTIVE", "objective_type": "CONSIDERATION"}], "bookmark": null}`)
		case "/ad_accounts/7/campaigns/analytics":
			if !slices.Equal(r.Form["campaign_ids"], []string{"c1"}) || r.FormValue("granularity") != "DAY" || r.FormValue("reporting_timezone") != "AD_ACCOUNT_TIME_ZONE" {
				t.Error(r.Form)
			}
			fmt.Fprint(w, `[{"DATE": "2026-01-05", "CAMPAIGN_ID": "c1", "SPEND_IN_MICRO_DOLLAR": 12340000, "TOTAL_CLICKTHROUGH": 8}]`)
		}
	})
	s := f.of(pinterestAPI)
	accounts, err := pinterest.Accounts(t.Context(), s)
	if err != nil || accounts[0].ID != "5" {
		t.Fatal(accounts, err)
	}
	rows, _, err := readTable(t, pinterest, s, &accounts[0], "days", "date", "impressions", "link_clicks")
	equal(t, rows, err, "2026-01-05 100 2")
	rows, _, err = readTable(t, pinterest, s, &accounts[0], "posts", "post_id", "link", "impressions")
	equal(t, rows, err, "1 https://www.pinterest.com/pin/1/ 40", "2 https://www.pinterest.com/pin/2/ <nil>")

	accounts, err = pinterestAds{}.Accounts(t.Context(), s)
	if err != nil || accounts[0].Currency != "BRL" {
		t.Fatal(accounts, err)
	}
	rows, _, err = readTable(t, pinterestAds{}, s, &accounts[0], "totals", "date", "spend", "impressions", "purchases")
	equal(t, rows, err, "2026-01-05 12.34 1000 <nil>")
	rows, _, err = readTable(t, pinterestAds{}, s, &accounts[0], "by_campaign", "date", "campaign_id", "campaign", "spend", "clicks")
	equal(t, rows, err, "2026-01-05 c1 Natal 12.34 8")
	rows, _, err = readTable(t, pinterestAds{}, s, &accounts[0], "campaigns", "campaign_id", "campaign", "status", "objective")
	equal(t, rows, err, "c1 Natal ACTIVE CONSIDERATION")
}

func TestLinkedInAds(t *testing.T) {
	full, periods := false, []string{}
	f := withToken(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Linkedin-Version") != linkedinVersion || r.Header.Get("X-Restli-Protocol-Version") != "2.0.0" {
			t.Error(r.Header)
		}
		switch r.URL.Path {
		case "/adAccounts":
			if r.FormValue("pageToken") == "" {
				fmt.Fprint(w, `{"elements": [{"id": 3, "name": "Teste", "currency": "USD", "test": true}], "metadata": {"nextPageToken": "p2"}}`)
			} else {
				fmt.Fprint(w, `{"elements": [{"id": 4, "name": "Loja", "currency": "BRL", "test": false}], "metadata": {}}`)
			}
		case "/adAccounts/4/adCampaigns":
			fmt.Fprint(w, `{"elements": [{"id": 40, "name": "Natal", "status": "ACTIVE", "objectiveType": "LEAD_GENERATION"}], "metadata": {}}`)
		case "/adAnalytics":
			// The parentheses are part of the language of the service, and it does not take them encoded.
			if !strings.Contains(r.URL.RawQuery, "accounts=List(urn%3Ali%3AsponsoredAccount%3A4)") {
				t.Error(r.URL.RawQuery)
			}
			_, period, _ := strings.Cut(r.URL.RawQuery, "dateRange=")
			period, _, _ = strings.Cut(period, "&")
			periods = append(periods, period)
			record := `{"dateRange": {"start": {"year": 2026, "month": 1, "day": 5}, "end": {"year": 2026, "month": 1, "day": 5}}, "pivotValues": ["urn:li:sponsoredCampaign:40"], "costInLocalCurrency": "12.34", "impressions": 1000, "clicks": 8, "oneClickLeads": 2}`
			if full && len(periods) == 1 {
				record = strings.Repeat(record+",", mostElements-1) + record
			}
			fmt.Fprintf(w, `{"elements": [%s]}`, record)
		}
	})
	s := f.of(linkedinAPI)
	accounts, err := linkedinAds{}.Accounts(t.Context(), s)
	if err != nil || len(accounts) != 1 || accounts[0].ID != "4" {
		t.Fatal(accounts, err)
	}
	rows, _, err := readTable(t, linkedinAds{}, s, &accounts[0], "by_campaign", "date", "campaign_id", "campaign", "spend", "leads")
	equal(t, rows, err, "2026-01-05 40 Natal 12.34 2")
	if !slices.Equal(periods, []string{"(start:(year:2026,month:1,day:5),end:(year:2026,month:1,day:10))"}) {
		t.Error(periods)
	}
	rows, _, err = readTable(t, linkedinAds{}, s, &accounts[0], "campaigns", "campaign_id", "campaign", "objective")
	equal(t, rows, err, "40 Natal LEAD_GENERATION")

	// An answer as long as they may be was cut, so each half is asked for.
	full, periods = true, nil
	s.HTTP.Transport, s.Secrets.Transport = http.DefaultTransport, http.DefaultTransport
	if _, _, err = readTable(t, linkedinAds{}, s, &accounts[0], "totals", "date", "spend"); err != nil || len(periods) != 3 ||
		periods[1] != "(start:(year:2026,month:1,day:5),end:(year:2026,month:1,day:7))" || periods[2] != "(start:(year:2026,month:1,day:8),end:(year:2026,month:1,day:10))" {
		t.Error(periods, err)
	}
}

func TestTikTokAds(t *testing.T) {
	code := 0
	f := withToken(t, func(w http.ResponseWriter, r *http.Request) {
		if code != 0 {
			fmt.Fprintf(w, `{"code": %d, "message": "x", "request_id": "1", "data": {}}`, code)

			return
		}
		switch r.URL.Path {
		case "/advertiser/info/":
			if r.FormValue("advertiser_ids") != `["10","11"]` {
				t.Error(r.Form)
			}
			fmt.Fprint(w, `{"code": 0, "data": {"list": [{"advertiser_id": "10", "name": "Loja", "currency": "BRL", "timezone": "America/Sao_Paulo"}, {"advertiser_id": "11", "name": "Shop", "currency": "USD", "timezone": "Etc/GMT"}]}}`)
		case "/campaign/get/":
			fmt.Fprint(w, `{"code": 0, "data": {"list": [{"campaign_id": "c1", "campaign_name": "Natal", "operation_status": "ENABLE", "objective_type": "TRAFFIC"}], "page_info": {"page": 1, "total_page": 1}}}`)
		case "/report/integrated/get/":
			if r.FormValue("start_date") != "2026-01-05" || r.FormValue("end_date") != "2026-01-10" {
				t.Error(r.Form)
			}
			dimension, page := `"campaign_id": "c1", `, r.FormValue("page")
			if r.FormValue("data_level") == "AUCTION_ADVERTISER" {
				dimension = ""
			} else if !strings.Contains(r.FormValue("filtering"), "STATUS_ALL") {
				t.Error("what was deleted is out")
			}
			fmt.Fprintf(w, `{"code": 0, "data": {"list": [{"dimensions": {%s"stat_time_day": "2026-01-0%s 00:00:00"}, "metrics": {"campaign_name": "Natal", "spend": "12.34", "impressions": "1000", "complete_payment": "-"}}], "page_info": {"page": %[2]s, "total_page": 2}}}`, dimension, page)
		}
	})
	s := f.of(tiktokAdsAPI)
	s.Fields[advertisers] = "10,11"
	accounts, err := tiktokAds{}.Accounts(t.Context(), s)
	if err != nil || len(accounts) != 2 || accounts[0].Timezone != "America/Sao_Paulo" {
		t.Fatal(accounts, err)
	}
	rows, _, err := readTable(t, tiktokAds{}, s, &accounts[0], "by_campaign", "date", "campaign_id", "campaign", "spend", "purchases")
	equal(t, rows, err, "2026-01-01 c1 Natal 12.34 <nil>", "2026-01-02 c1 Natal 12.34 <nil>")
	rows, _, err = readTable(t, tiktokAds{}, s, &accounts[0], "totals", "date", "impressions")
	equal(t, rows, err, "2026-01-01 1000", "2026-01-02 1000")
	rows, _, err = readTable(t, tiktokAds{}, s, &accounts[0], "campaigns", "campaign_id", "campaign", "status")
	equal(t, rows, err, "c1 Natal ENABLE")
	for number, wanted := range map[int]string{40105: Unauthorized, 40001: Forbidden, 40002: Rejected, 40300: Missing} {
		code = number
		if _, _, err := readTable(t, tiktokAds{}, s, &accounts[0], "campaigns", "campaign_id"); !Is(err, wanted) {
			t.Error(number, err)
		}
	}
}

func TestTheLoginOfTikTokAds(t *testing.T) {
	answer := `{"code": 0, "data": {"access_token": "forever", "advertiser_ids": ["10", "11"], "scope": [4]}}`
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if asked := body(t, r); asked["auth_code"] != "c" || asked["app_id"] != "1" || asked["secret"] != "2" {
			t.Error(asked)
		}
		fmt.Fprint(w, answer)
	})
	s, login, app := f.session(nil), tiktokAds{}.Spec().Auth.OAuth, &App{ClientID: "1", ClientSecret: "2"}
	s.Bases = map[string]string{tiktokAdsAPI: f.URL, login.Token: f.URL}
	s.Lock(tiktokAds{}.Spec())
	tokens, err := login.Finish(t.Context(), s, app, "https://bi.example/connectors/callback", "c", "", time.Now())
	if err != nil || tokens.Access != "forever" || tokens.Kept[advertisers] != "10,11" || !tokens.Until.IsZero() {
		t.Fatalf("%+v %v", tokens, err)
	}
	answer = `{"code": 40110, "message": "Invalid auth_code", "data": {}}`
	if _, err := login.Finish(t.Context(), s, app, "https://bi.example/connectors/callback", "c", "", time.Now()); !Is(err, Unauthorized) {
		t.Error(err)
	}
	if address := login.Start(s, app, "https://bi.example/connectors/callback", "s", ""); !strings.Contains(address, "app_id=1") {
		t.Error(address)
	}
}

func TestXAds(t *testing.T) {
	f := withToken(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/accounts":
			fmt.Fprint(w, `{"data": [{"id": "x1", "name": "Loja", "timezone": "America/Sao_Paulo"}], "next_cursor": null}`)
		case "/accounts/x1/funding_instruments":
			fmt.Fprint(w, `{"data": [{"id": "f", "currency": "BRL"}], "next_cursor": null}`)
		case "/accounts/x1/campaigns":
			if r.FormValue("with_deleted") != "true" {
				t.Error("what was deleted is out")
			}
			fmt.Fprint(w, `{"data": [{"id": "c1", "name": "Natal", "entity_status": "ACTIVE"}, {"id": "c2", "name": "Parada", "entity_status": "PAUSED"}], "next_cursor": null}`)
		case "/stats/accounts/x1":
			if r.FormValue("start_time") != "2026-01-05T03:00:00Z" || r.FormValue("end_time") != "2026-01-11T03:00:00Z" {
				t.Error("the days are not of the account", r.Form)
			}
			quiet := `{"impressions": null, "url_clicks": null, "billed_charge_local_micro": null}`
			busy := quiet
			switch r.FormValue("placement") {
			case "ALL_ON_TWITTER":
				busy = `{"impressions": [100, 0, 0, 0, 0, 7], "url_clicks": null, "billed_charge_local_micro": [1500000, 0, 0, 0, 0, 0]}`
			case "TREND":
				busy = `{"impressions": [20, null, null, null, null, null], "url_clicks": null, "billed_charge_local_micro": [500000, 0, 0, 0, 0, 0]}`
			}
			first := strings.Split(r.FormValue("entity_ids"), ",")[0]
			fmt.Fprintf(w, `{"data": [{"id": %q, "id_data": [{"segment": null, "metrics": %s}]}, {"id": "c2", "id_data": [{"segment": null, "metrics": %s}]}]}`, first, busy, quiet)
		}
	})
	s := f.of(xAdsAPI)
	accounts, err := xAds{}.Accounts(t.Context(), s)
	if err != nil || accounts[0].Currency != "BRL" {
		t.Fatal(accounts, err)
	}
	// The places are added up, and a campaign that was not shown has no row.
	rows, next, err := readTable(t, xAds{}, s, &accounts[0], "by_campaign", "date", "campaign_id", "campaign", "spend", "impressions", "link_clicks", "likes")
	if err != nil || len(rows) != 6 || rows[0] != "2026-01-05 c1 Natal 2 120 0 <nil>" || rows[5] != "2026-01-10 c1 Natal 0 7 0 <nil>" || !slices.Equal(next.Missing, []string{"likes"}) {
		t.Errorf("%q %+v %v", rows, next, err)
	}
	rows, _, err = readTable(t, xAds{}, s, &accounts[0], "totals", "date", "spend")
	if err != nil || len(rows) != 6 || rows[0] != "2026-01-05 2" {
		t.Error(rows, err)
	}
	rows, _, err = readTable(t, xAds{}, s, &accounts[0], "campaigns", "campaign_id", "campaign", "status")
	equal(t, rows, err, "c1 Natal ACTIVE", "c2 Parada PAUSED")
}

func TestChatGPTAds(t *testing.T) {
	f := withToken(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ad_account":
			fmt.Fprint(w, `{"id": "adacct_1", "name": "Loja", "timezone": "America/Sao_Paulo", "currency_code": "BRL"}`)
		case "/campaigns":
			fmt.Fprint(w, `{"data": [{"id": "cmpn_1", "name": "Natal", "status": "active"}], "last_id": "cmpn_1", "has_more": false}`)
		case "/ad_account/insights":
			if r.FormValue("time_ranges[]") != `{"type":"date_range","since":"2026-01-05","until":"2026-01-10"}` || r.FormValue("time_granularity") != "daily" {
				t.Error(r.Form)
			}
			day, more := "2026-01-05", true
			if r.FormValue("after") == "r1" {
				day, more = "2026-01-06", false
			}
			fmt.Fprintf(w, `{"data": [{"id": "r", "readable_time": %q, "campaign_id": "cmpn_1", "campaign_name": "Natal", "impressions": 1200, "clicks": 36, "spend": 18.42, "conversions": 2}], "last_id": "r1", "has_more": %t}`, day, more)
		}
	})
	s := f.of(chatgptAdsAPI)
	s.Fields["token"] = secret
	accounts, err := chatgptAds.Accounts(t.Context(), s)
	if err != nil || accounts[0].Currency != "BRL" {
		t.Fatal(accounts, err)
	}
	rows, _, err := readTable(t, chatgptAds, s, &accounts[0], "by_campaign", "date", "campaign_id", "campaign", "spend", "conversions", "purchase_value")
	equal(t, rows, err, "2026-01-05 cmpn_1 Natal 18.42 2 <nil>", "2026-01-06 cmpn_1 Natal 18.42 2 <nil>")
	rows, _, err = readTable(t, chatgptAds, s, &accounts[0], "campaigns", "campaign_id", "campaign", "status")
	equal(t, rows, err, "cmpn_1 Natal active")
}
