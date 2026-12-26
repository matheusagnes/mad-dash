package connector

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// facebook answers like the documentation of the Graph API says.
type facebook struct {
	*fake
	t *testing.T
	// gone are the fields and the metrics that the network took away.
	gone []string
	// most is how many days of ads fit in an answer.
	most int
}

func openFacebook(t *testing.T) *facebook {
	t.Helper()
	f := &facebook{t: t, most: 100}
	f.fake = serve(t, f.answer)

	return f
}

func (f *facebook) session() *Session {
	s := f.fake.session(nil)
	s.Token, s.Bases = "user-token", map[string]string{graph: f.URL, metaToken: f.URL + "/oauth/access_token"}
	s.Prove = (&App{ClientSecret: "app-secret"}).Prove

	return s
}

func refuseMeta(w http.ResponseWriter, code, subcode int) {
	w.WriteHeader(http.StatusBadRequest)
	fmt.Fprintf(w, `{"error": {"message": "Something about %s", "type": "OAuthException", "code": %d, "error_subcode": %d, "fbtrace_id": "x"}}`, secret, code, subcode)
}

func (f *facebook) answer(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if r.URL.Path != "/oauth/access_token" && (r.FormValue("appsecret_proof") != (&App{ClientSecret: "app-secret"}).Prove(token) || r.FormValue("access_token") != "") {
		f.t.Errorf("%s was asked without the proof, or with the token in the address", r.URL.Path)
	}
	for _, name := range f.gone {
		if slices.Contains(strings.Split(r.FormValue("fields")+","+r.FormValue("metric"), ","), name) {
			refuseMeta(w, 100, 0)

			return
		}
	}
	next := fmt.Sprintf(`"paging": {"cursors": {"after": "p2"}, "next": "%s/stolen?access_token=user-token"}`, f.URL)
	last := `"paging": {"cursors": {"after": "p3"}}`
	switch path := r.URL.Path; path {
	case "/me":
		fmt.Fprint(w, `{"id": "77", "name": "Ana"}`)
	case "/me/permissions":
		fmt.Fprint(w, `{"data": [{"permission": "ads_read", "status": "granted"}, {"permission": "read_insights", "status": "declined"}]}`)
	case "/me/adaccounts":
		if r.FormValue("after") == "" {
			fmt.Fprintf(w, `{"data": [{"account_id": "10", "id": "act_10", "name": "Loja", "currency": "BRL", "timezone_name": "America/Sao_Paulo"}], %s}`, next)
		} else {
			fmt.Fprintf(w, `{"data": [{"account_id": "11", "id": "act_11", "name": "Shop", "currency": "USD", "timezone_name": "America/New_York"}], %s}`, last)
		}
	case "/act_10/insights":
		f.insights(w, r)
	case "/act_10/campaigns":
		fmt.Fprintf(w, `{"data": [{"id": "c1", "name": "Natal", "effective_status": "ACTIVE", "objective": "OUTCOME_SALES"}], %s}`, last)
	case "/me/accounts":
		fmt.Fprintf(w, `{"data": [{"id": "p1", "name": "Padaria", "instagram_business_account": {"id": "ig1", "username": "padaria"}}, {"id": "p2", "name": "Sem perfil"}], %s}`, last)
	case "/p1":
		fmt.Fprint(w, `{"access_token": "page-token", "followers_count": 510, "fan_count": 490, "id": "p1"}`)
	case "/p1/insights":
		if token != "page-token" {
			refuseMeta(w, 190, 0)

			return
		}
		f.days(w, r)
	case "/p1/published_posts":
		fmt.Fprint(w, `{"data": [
			{"id": "p1_1", "created_time": "2026-01-08T02:00:00+0000", "message": "Bom dia <b>", "permalink_url": "https://facebook.example/1", "status_type": "added_photos", "shares": {"count": 4}},
			{"id": "p1_2", "created_time": "2026-01-09T12:00:00+0000", "permalink_url": "https://facebook.example/2", "status_type": "added_video"}]}`)
	case "/p1_1/insights":
		fmt.Fprint(w, `{"data": [{"name": "post_media_view", "period": "lifetime", "values": [{"value": 90}]}, {"name": "post_reactions_by_type_total", "period": "lifetime", "values": [{"value": {"like": 5, "love": 2}}]}]}`)
	case "/p1_2/insights":
		fmt.Fprint(w, `{"data": []}`)
	case "/ig1":
		fmt.Fprint(w, `{"followers_count": 1200, "follows_count": 80, "media_count": 45, "id": "ig1"}`)
	case "/ig1/insights":
		if r.FormValue("metric") == "follower_count" {
			f.days(w, r)

			return
		}
		if r.FormValue("metric_type") != "total_value" {
			f.t.Error(r.URL)
		}
		data := []string{}
		for name := range strings.SplitSeq(r.FormValue("metric"), ",") {
			data = append(data, fmt.Sprintf(`{"name": "%s", "period": "day", "total_value": {"value": %d}}`, name, len(name)))
		}
		fmt.Fprintf(w, `{"data": [%s]}`, strings.Join(data, ","))
	case "/ig1/stories":
		fmt.Fprint(w, `{"data": [{"id": "s1", "media_product_type": "STORY", "permalink": "https://instagram.example/s1", "timestamp": "2026-01-10T01:00:00+0000"},
			{"id": "s2", "media_product_type": "STORY", "permalink": "https://instagram.example/s2", "timestamp": "2026-01-10T02:00:00+0000"}]}`)
	case "/s1/insights":
		fmt.Fprint(w, `{"data": [{"name": "views", "period": "lifetime", "values": [{"value": 31}]}, {"name": "navigation", "period": "lifetime", "values": [{"value": 12}]}]}`)
	case "/s2/insights":
		refuseMeta(w, 10, 0)
	case "/oauth/access_token":
		if r.Method != http.MethodPost || r.FormValue("fb_exchange_token") != "short" || r.FormValue("client_secret") != "app-secret" {
			f.t.Error(r.Form)
		}
		fmt.Fprint(w, `{"access_token": "long", "token_type": "bearer", "expires_in": 5183944}`)
	default:
		f.t.Errorf("%s was asked", r.URL)
		w.WriteHeader(http.StatusNotFound)
	}
}

// insights has two ads each day, each in a page.
func (f *facebook) insights(w http.ResponseWriter, r *http.Request) {
	var period struct{ Since, Until string }
	if err := json.Unmarshal([]byte(r.FormValue("time_range")), &period, json.MatchCaseInsensitiveNames(true)); err != nil {
		f.t.Error(err)
	}
	since, _ := time.Parse(time.DateOnly, period.Since)
	until, _ := time.Parse(time.DateOnly, period.Until)
	if int(until.Sub(since).Hours()/24)+1 > f.most && r.FormValue("after") != "" {
		refuseMeta(w, 100, 1487534)

		return
	}
	ad, more := "a1", fmt.Sprintf(`, "next": "%s/stolen"`, f.URL)
	if r.FormValue("after") != "" {
		ad, more = "a2", ""
	}
	var rows []string
	for day := since; !day.After(until); day = day.AddDate(0, 0, 1) {
		row := fmt.Sprintf(`{"date_start": "%s", "date_stop": "%[1]s", "ad_id": "%s", "ad_name": "Anúncio", "spend": "12.34", "impressions": "1000", "inline_link_clicks": "7"`, day.Format(time.DateOnly), ad)
		if ad == "a1" {
			row += `, "actions": [{"action_type": "lead", "value": "3", "7d_click": "2"}, {"action_type": "omni_purchase", "value": "1"}],
				"action_values": [{"action_type": "omni_purchase", "value": "99.90"}]`
		}
		rows = append(rows, row+"}")
	}
	fmt.Fprintf(w, `{"data": [%s], "paging": {"cursors": {"after": "p2"}%s}}`, strings.Join(rows, ","), more)
}

// days has a value for each metric of each day asked for, with the moment when the day ended.
func (f *facebook) days(w http.ResponseWriter, r *http.Request) {
	var since, until int64
	fmt.Sscan(r.FormValue("since"), &since)
	fmt.Sscan(r.FormValue("until"), &until)
	zone := (&Account{Timezone: metaZone}).Zone()
	var data []string
	for name := range strings.SplitSeq(r.FormValue("metric"), ",") {
		var values []string
		for at := time.Unix(since, 0).In(zone); at.Unix() < until; at = at.AddDate(0, 0, 1) {
			value := fmt.Sprint(at.Day())
			if name == "page_actions_post_reactions_total" {
				value = `{"like": 2, "wow": 1}`
			}
			values = append(values, fmt.Sprintf(`{"value": %s, "end_time": "%s"}`, value, at.AddDate(0, 0, 1).UTC().Format("2006-01-02T15:04:05-0700")))
		}
		data = append(data, fmt.Sprintf(`{"name": "%s", "period": "day", "values": [%s]}`, name, strings.Join(values, ",")))
	}
	fmt.Fprintf(w, `{"data": [%s]}`, strings.Join(data, ","))
}

// readTable reads some columns of a table, of the days from the 5th to the 10th of January.
func readTable(t *testing.T, c Connector, s *Session, account *Account, table string, columns ...string) ([]string, *Next, error) {
	t.Helper()
	tables, err := c.Tables(account)
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(tables, func(one Table) bool { return one.Name == table })

	s.Lock(c.Spec())

	return read(t, c, s, account.Options, func(r *Request) {
		r.Account, r.Table, r.Columns = account, &tables[at], nil
		for _, name := range columns {
			r.Columns = append(r.Columns, *r.Table.Column(name))
		}
		r.Since, r.Until = time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC), time.Date(2026, 1, 11, 0, 0, 0, 0, time.UTC)
	})
}

func TestMetaAds(t *testing.T) {
	f := openFacebook(t)
	s := f.session()
	accounts, err := metaAds{}.Accounts(t.Context(), s)
	if err != nil || len(accounts) != 2 || accounts[0].ID != "10" || accounts[1].Currency != "USD" || accounts[0].Timezone != "America/Sao_Paulo" {
		t.Fatal(accounts, err)
	}
	account := func(attribution string) *Account {
		return &Account{ID: "10", Timezone: "America/Sao_Paulo", Options: map[string]any{"attribution": attribution}}
	}
	columns := []string{"date", "ad_id", "spend", "impressions", "link_clicks", "leads", "purchases", "purchase_value"}
	rows, next, err := readTable(t, metaAds{}, s, account(asAccount), "performance", columns...)
	if err != nil || len(rows) != 12 || rows[0] != "2026-01-05 a1 12.34 1000 7 3 1 99.9" || rows[6] != "2026-01-05 a2 12.34 1000 7 0 0 0" || next.Missing != nil {
		t.Errorf("%q %+v %v", rows, next, err)
	}
	if last := f.asked[len(f.asked)-1]; last.FormValue("use_unified_attribution_setting") != "true" || last.FormValue("level") != "ad" || last.FormValue("time_increment") != "1" {
		t.Error(last.Form)
	}
	// Two of the three leads came in the seven days after a click, and the purchase did not.
	rows, _, err = readTable(t, metaAds{}, s, account(sevenClick), "performance", columns...)
	if err != nil || rows[0] != "2026-01-05 a1 12.34 1000 7 2 0 0" || f.asked[len(f.asked)-1].FormValue("action_attribution_windows") != `["7d_click"]` {
		t.Errorf("%q %v", rows, err)
	}
	if rows, _, err := readTable(t, metaAds{}, s, account(""), "campaigns", "campaign_id", "status"); err != nil || !slices.Equal(rows, []string{"c1 ACTIVE"}) {
		t.Errorf("%q %v", rows, err)
	}

	// Too much for one answer, which it says when some of it already came.
	f.most = 2
	rows, _, err = readTable(t, metaAds{}, s, account(""), "performance", columns...)
	slices.Sort(rows)
	if err != nil || len(rows) != 12 || len(slices.Compact(rows)) != 12 {
		t.Errorf("%q %v", rows, err)
	}

	// A number that is gone is empty, and the others are still there.
	f.gone = []string{"action_values"}
	rows, next, err = readTable(t, metaAds{}, s, account(""), "performance", columns...)
	if err != nil || len(rows) != 12 || rows[0] != "2026-01-05 a1 12.34 1000 7 3 1 <nil>" || !slices.Equal(next.Missing, []string{"purchase_value"}) {
		t.Errorf("%q %+v %v", rows, next, err)
	}
}

func TestAFacebookPage(t *testing.T) {
	f := openFacebook(t)
	s := f.session()
	accounts, err := facebookPages{}.Accounts(t.Context(), s)
	if err != nil || len(accounts) != 2 || accounts[0].Name != "Padaria" {
		t.Fatal(accounts, err)
	}
	page := &accounts[0]
	f.gone = []string{"page_video_views"}
	rows, next, err := readTable(t, facebookPages{}, s, page, "days", "date", "views", "reactions", "video_views")
	if err != nil || len(rows) != 6 || rows[0] != "2026-01-05 5 3 <nil>" || rows[5] != "2026-01-10 10 3 <nil>" || !slices.Equal(next.Missing, []string{"video_views"}) {
		t.Errorf("%q %+v %v", rows, next, err)
	}
	if rows, _, err := readTable(t, facebookPages{}, s, page, "followers", "date", "followers", "page_likes"); err != nil || !slices.Equal(rows, []string{"2026-01-05 510 490"}) {
		t.Errorf("%q %v", rows, err)
	}
	rows, _, err = readTable(t, facebookPages{}, s, page, "posts", "date", "post_id", "post", "views", "reactions", "shares")
	if err != nil || !slices.Equal(rows, []string{"2026-01-07 p1_1 Bom dia <b> 90 7 4", "2026-01-09 p1_2 <nil> <nil> <nil> <nil>"}) {
		t.Errorf("%q %v", rows, err)
	}
}

func TestAnInstagramProfile(t *testing.T) {
	f := openFacebook(t)
	s := f.session()
	accounts, err := instagram{}.Accounts(t.Context(), s)
	if err != nil || len(accounts) != 1 || accounts[0].Name != "@padaria" {
		t.Fatal(accounts, err)
	}
	profile := &accounts[0]
	rows, _, err := readTable(t, instagram{}, s, profile, "days", "date", "reach", "views", "new_followers")
	if err != nil || len(rows) != 6 || rows[0] != "2026-01-05 5 5 5" || rows[5] != "2026-01-10 5 5 10" {
		t.Errorf("%q %v", rows, err)
	}
	if rows, _, err := readTable(t, instagram{}, s, profile, "followers", "date", "followers", "following", "posts"); err != nil || !slices.Equal(rows, []string{"2026-01-05 1200 80 45"}) {
		t.Errorf("%q %v", rows, err)
	}
	// Less than five people saw the second: its numbers are empty, and it is still there.
	rows, _, err = readTable(t, instagram{}, s, profile, "stories", "post_id", "date", "views", "taps", "reach")
	if err != nil || !slices.Equal(rows, []string{"s1 2026-01-09 31 12 <nil>", "s2 2026-01-09 <nil> <nil> <nil>"}) {
		t.Errorf("%q %v", rows, err)
	}
}

func TestWhatMetaRefuses(t *testing.T) {
	for _, one := range []struct {
		code, subcode int
		header        string
		want          string
		after         time.Duration
	}{
		{190, 463, "", Unauthorized, 0}, {102, 0, "", Unauthorized, 0}, {10, 0, "", Forbidden, 0}, {200, 0, "", Forbidden, 0}, {100, 0, "", Rejected, 0}, {3018, 0, "", Rejected, 0},
		{100, 1487534, "", TooLarge, 0}, {1, 0, "", Unavailable, 0}, {17, 0, "", Limited, time.Minute},
		{80000, 0, `{"10": [{"type": "ads_insights", "call_count": 100, "total_cputime": 25, "total_time": 25, "estimated_time_to_regain_access": 19}]}`, Limited, 19 * time.Minute},
	} {
		f := serve(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Business-Use-Case-Usage", one.header)
			refuseMeta(w, one.code, one.subcode)
		})
		s := f.session(nil)
		s.Bases = map[string]string{graph: f.URL}
		_, err := s.Ask(t.Context(), metaCall(s, "/me", "", nil))
		failure, ok := err.(*Failure)
		if !ok || failure.Code != one.want || failure.Reason != fmt.Sprint(one.code) || failure.After != one.after || strings.Contains(err.Error(), secret) {
			t.Errorf("%d: %+v", one.code, err)
		}
	}
}

func TestSigningInAtMeta(t *testing.T) {
	f := openFacebook(t)
	s, app := f.session(), &App{ClientID: "1", ClientSecret: "app-secret"}
	login := metaAds{}.Spec().Auth.OAuth
	address, err := url.Parse(login.Start(s, app, "https://bi.example/connectors/callback", "st", "ver"))
	if err != nil || address.Host != "www.facebook.com" || address.Query().Get("scope") != "ads_read" {
		t.Fatal(address, err)
	}
	now := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	tokens, err := login.Renew(t.Context(), s, app, &Tokens{Access: "short"}, now)
	if err != nil || tokens.Access != "long" || tokens.Refresh != "" || !tokens.Until.Equal(now.Add(5183944*time.Second)) {
		t.Error(tokens, err)
	}
	if who, err := (metaAds{}).Check(t.Context(), s); err != nil || who.ID != "77" {
		t.Error(who, err)
	}
	// The person took a permission off the list.
	if _, err := (facebookPages{}).Check(t.Context(), s); !Is(err, Forbidden) {
		t.Error(err)
	}
}
