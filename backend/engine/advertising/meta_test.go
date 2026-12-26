package advertising

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"app/engine/connector"
)

// graph answers as the documentation of the Marketing API says.
func graph(t *testing.T, answer func(w http.ResponseWriter, r *http.Request)) *connector.Session {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(answer))
	t.Cleanup(server.Close)

	return &connector.Session{
		HTTP: server.Client(), Secrets: server.Client(), Token: "user-token", Bases: map[string]string{"https://graph.facebook.com/v27.0": server.URL},
		Sleep: func(context.Context, time.Duration) error { return nil },
	}
}

var bakery = &Account{ID: "10", Name: "Bakery", Currency: "BRL", Timezone: "America/Sao_Paulo"}

func TestTheBudgetOfWhatIsRead(t *testing.T) {
	campaign := `{"id": "7", "account_id": "10", "name": "Sale", "status": "PAUSED", "effective_status": "PAUSED"%s}`
	for name, one := range map[string]struct {
		id, currency, answer, sets string
		level                      Level
		daily, left                Money
	}{
		"by the day": {id: "7", level: Campaign, answer: fmt.Sprintf(campaign, `, "daily_budget": "5000"`), daily: 5000},
		"for all of its time, less what it spent": {id: "7", level: Campaign, answer: fmt.Sprintf(campaign, `, "lifetime_budget": "90000", "budget_remaining": "12345"`), left: 12345},
		"in a currency without parts":             {id: "7", level: Campaign, currency: "JPY", answer: fmt.Sprintf(campaign, `, "daily_budget": "5000"`), daily: 500000},
		"in the ad sets that are on": {
			id: "7", level: Campaign, answer: fmt.Sprintf(campaign, ""), daily: 3000, left: 700,
			sets: `{"data": [{"status": "ACTIVE", "daily_budget": "1000"}, {"status": "ACTIVE", "daily_budget": "2000"}, {"status": "PAUSED", "daily_budget": "9000"}, {"status": "ACTIVE", "lifetime_budget": "800", "budget_remaining": "700"}]}`,
		},
		"nowhere": {id: "7", level: Campaign, answer: fmt.Sprintf(campaign, ""), sets: `{"data": []}`},
		"of the campaign of an ad": {
			id: "8", level: Ad, answer: `{"id": "8", "account_id": "10", "name": "Video", "status": "PAUSED", "creative": {"id": "90", "name": "Old"}, "campaign": ` + fmt.Sprintf(campaign, `, "daily_budget": "5000"`) + `, "adset": {"daily_budget": "1"}}`,
			daily: 5000,
		},
		"of the ad set of an ad": {
			id: "8", level: Ad, answer: `{"id": "8", "account_id": "10", "name": "Video", "status": "PAUSED", "creative": {"id": "90"}, "campaign": ` + fmt.Sprintf(campaign, "") + `, "adset": {"daily_budget": "400"}}`,
			daily: 400,
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := graph(t, func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/adsets") {
					fmt.Fprint(w, one.sets)
				} else {
					fmt.Fprint(w, one.answer)
				}
			})
			account := *bakery
			if one.currency != "" {
				account.Currency = one.currency
			}
			found, err := meta.Read(t.Context(), s, &account, one.level, one.id)
			if err != nil {
				t.Fatal(err)
			}
			if found.Daily != one.daily || found.Left != one.left || found.On || found.CampaignID != "7" || found.CampaignName != "Sale" {
				t.Errorf("%+v", found)
			}
			if most := found.MostIn(3); most != 3*one.daily+one.left {
				t.Error("in three days:", most)
			}
		})
	}
}

// One login opens the accounts of many customers.
func TestWhatIsOfAnotherAccountIsNotThere(t *testing.T) {
	s := graph(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"id": "7", "account_id": "11", "name": "Of somebody else", "status": "ACTIVE", "daily_budget": "1"}`)
	})
	if _, err := meta.Read(t.Context(), s, bakery, Campaign, "7"); !connector.Is(err, connector.Missing) {
		t.Error(err)
	}
	for _, id := range []string{"", "me", "7/ads", "../7", "act_10"} {
		if _, err := meta.Read(t.Context(), s, bakery, Campaign, id); !connector.Is(err, connector.Missing) {
			t.Errorf("%q was asked for: %v", id, err)
		}
	}
}

func TestWhatTheMonthSpent(t *testing.T) {
	for answer, wanted := range map[string]Money{`{"data": [{"spend": "1234.56"}]}`: 123456, `{"data": []}`: 0, `{"data": [{"spend": "0"}]}`: 0} {
		s := graph(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/act_10/insights" || r.FormValue("date_preset") != "this_month" {
				t.Error(r.URL)
			}
			fmt.Fprint(w, answer)
		})
		if spent, err := meta.Spent(t.Context(), s, "10"); err != nil || spent != wanted {
			t.Errorf("%s is %d: %v", answer, spent, err)
		}
	}
	// What is not understood is never a zero.
	for _, answer := range []string{`{}`, `{"data": [{}]}`, `{"data": [{"spend": "a lot"}]}`, `{"data": [{"spend": "-3"}]}`, `{"data": [{"spend": "1"}, {"spend": "2"}]}`} {
		s := graph(t, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, answer) })
		if spent, err := meta.Spent(t.Context(), s, "10"); !connector.Is(err, connector.Unexpected) {
			t.Errorf("%s is %d: %v", answer, spent, err)
		}
	}
}

func TestAChangeIsSentOnce(t *testing.T) {
	for _, one := range []struct {
		change Change
		wanted string
	}{
		{Change{Pause, Campaign, "7", ""}, "/7 status=PAUSED"},
		{Change{Resume, Ad, "8", ""}, "/8 status=ACTIVE"},
		{Change{Replace, Ad, "8", "91"}, "/8 creative=%7B%22creative_id%22%3A%2291%22%7D"},
	} {
		var sent []string
		answer := func(w http.ResponseWriter, r *http.Request) {
			if err := r.ParseForm(); err != nil || r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer user-token" {
				t.Error(r.Method, r.Header, err)
			}
			sent = append(sent, r.URL.Path+" "+r.PostForm.Encode())
			fmt.Fprint(w, `{"success": true}`)
		}
		if err := meta.Send(t.Context(), graph(t, answer), &one.change); err != nil || !slices.Equal(sent, []string{one.wanted}) {
			t.Errorf("%q was sent, and not %q: %v", sent, one.wanted, err)
		}
	}
	tries := 0
	s := graph(t, func(w http.ResponseWriter, _ *http.Request) {
		tries++
		w.WriteHeader(http.StatusBadGateway)
	})
	if err := meta.Send(t.Context(), s, &Change{Pause, Campaign, "7", ""}); err == nil || tries != 1 {
		t.Errorf("it was sent %d times: %v", tries, err)
	}
	for _, wrong := range []Change{{Replace, Campaign, "7", "91"}, {Replace, Ad, "8", ""}, {"delete", Ad, "8", ""}, {Pause, Ad, "8/x", ""}} {
		if err := meta.Send(t.Context(), s, &wrong); !connector.Is(err, connector.Refused) || tries != 1 {
			t.Errorf("%v: %v", wrong, err)
		}
	}
}

func TestAPostOfInstagramIsPromotedByItsPage(t *testing.T) {
	var sent []string
	boost := &Boost{Place: "instagram", Profile: "40", Post: "500", Amount: 30000, Days: 5, Countries: []string{"BR", "PT"}, AgeMin: 18, AgeMax: 65}
	until := time.Date(2027, 1, 18, 7, 30, 0, 0, time.FixedZone("", -3*3600))
	answer := func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			fmt.Fprint(w, `{"data": [{"id": "1"}, {"id": "2", "instagram_business_account": {"id": "40"}}]}`)

			return
		}
		_ = r.ParseForm()
		r.PostForm.Del("name")
		sent = append(sent, r.URL.Path+" "+strings.NewReplacer("&", " ").Replace(must(url.QueryUnescape(r.PostForm.Encode()))))
		fmt.Fprintf(w, `{"id": "%d"}`, 700+len(sent))
	}
	campaign, err := meta.Boost(t.Context(), graph(t, answer), bakery, boost, "Post", until)
	if err != nil || campaign != "701" {
		t.Fatal(campaign, err)
	}
	wanted := []string{
		"/act_10/campaigns bid_strategy=LOWEST_COST_WITHOUT_CAP lifetime_budget=30000 objective=OUTCOME_ENGAGEMENT special_ad_categories=[] status=PAUSED",
		`/act_10/adsets billing_event=IMPRESSIONS campaign_id=701 destination_type=ON_POST end_time=2027-01-18T10:30:00+0000 optimization_goal=POST_ENGAGEMENT status=ACTIVE ` +
			`targeting={"age_max":65,"age_min":18,"geo_locations":{"countries":["BR","PT"]},"targeting_automation":{"advantage_audience":0}}`,
		`/act_10/ads adset_id=702 creative={"instagram_user_id":"40","object_id":"2","source_instagram_media_id":"500"} status=ACTIVE`,
	}
	if !slices.Equal(sent, wanted) {
		t.Errorf("%q was sent, and not %q", sent, wanted)
	}

	// Nothing leaves for a page that is not of the login, another network, or money that cannot be written.
	sent = nil
	for _, change := range []func(*Boost, *Account){
		func(b *Boost, _ *Account) { b.Profile = "41" }, func(b *Boost, _ *Account) { b.Place = "linkedin" }, func(b *Boost, _ *Account) { b.Amount = 0 },
		func(b *Boost, _ *Account) { b.Post = "500/x" }, func(b *Boost, a *Account) { b.Amount, a.Currency = 150, "JPY" },
	} {
		other, account := *boost, *bakery
		change(&other, &account)
		if _, err := meta.Boost(t.Context(), graph(t, answer), &account, &other, "Post", until); err == nil || len(sent) > 0 {
			t.Errorf("%+v sent %q: %v", other, sent, err)
		}
	}
}

func must(text string, err error) string {
	if err != nil {
		panic(err)
	}

	return text
}
