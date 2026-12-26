package feature_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/console"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/adchanges"
	"app/audit"
	"app/mails"
	"app/models"
	"app/services"
	"app/tenant"
	"app/tests"
	"app/tools"
)

const (
	advertised = "/api/v1/campaigns"
	adChanges  = advertised + "/changes"
)

// adsPlace is a fake of the network with one account, one campaign and one ad.
type adsPlace struct {
	*httptest.Server
	mu       sync.Mutex
	on       bool   // the campaign
	creative string // of the ad
	daily    string
	spent    string
	sent     []string // what it was told to change
	// arrived runs when a change arrives. Refuses is the answer to it, and hangs is for one without an
	// answer: done tells whether it did it all the same.
	arrived     func()
	refuses     string
	hangs, done bool
	silent      bool // it does not say how things are
	expired     bool
	// made are the campaigns of posts, with the status of each one, and lost is what is made without an
	// answer: campaigns, adsets or ads.
	made map[string]string
	lost string
}

func (p *adsPlace) set(change func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	change()
}

func (p *adsPlace) told() []string {
	p.mu.Lock()
	defer p.mu.Unlock()

	return slices.Clone(p.sent)
}

func (p *adsPlace) campaign() string {
	status := "PAUSED"
	if p.on {
		status = "ACTIVE"
	}

	return fmt.Sprintf(`{"id": "7", "account_id": "10", "name": "Summer sale", "status": %q, "effective_status": %q, "daily_budget": %q}`, status, status, p.daily)
}

func openAdsPlace(t *testing.T) *adsPlace {
	t.Helper()
	p := &adsPlace{on: true, creative: "90", daily: "5000", spent: "100.00", made: map[string]string{}}
	mux := http.NewServeMux()
	say := func(pattern string, answer func(r *http.Request) string) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			p.mu.Lock()
			defer p.mu.Unlock()
			switch {
			case p.expired:
				w.WriteHeader(http.StatusBadRequest)
				fmt.Fprint(w, `{"error": {"code": 190, "message": "l0gin-token is over"}}`)
			case p.silent:
				w.WriteHeader(http.StatusServiceUnavailable)
			default:
				fmt.Fprint(w, answer(r))
			}
		})
	}
	mux.HandleFunc("POST /oauth/access_token", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"access_token": "l0gin-token", "expires_in": 5184000}`)
	})
	say("GET /me", func(*http.Request) string { return `{"id": "9", "name": "Ana of the agency"}` })
	say("GET /me/permissions", func(*http.Request) string { return `{"data": [{"permission": "ads_management", "status": "granted"}]}` })
	say("GET /me/adaccounts", func(*http.Request) string {
		return `{"data": [{"account_id": "10", "name": "Bakery", "currency": "BRL", "timezone_name": "America/Sao_Paulo"}, {"account_id": "11", "name": "Garage", "currency": "USD", "timezone_name": "UTC"}]}`
	})
	say("GET /act_10/insights", func(*http.Request) string { return `{"data": [{"spend": "` + p.spent + `"}]}` })
	say("GET /act_10/campaigns", func(*http.Request) string { return `{"data": [` + p.campaign() + `]}` })
	say("GET /act_10/adcreatives", func(*http.Request) string {
		return `{"data": [{"id": "90", "name": "Old video"}, {"id": "91", "name": "New video", "body": "Fresh <b>bread</b>"}]}`
	})
	ad := func() string {
		return fmt.Sprintf(`{"id": "8", "account_id": "10", "name": "Video", "status": "ACTIVE", "effective_status": "ACTIVE", "creative": {"id": %q, "name": "Video %s"}, "campaign": %s}`, p.creative, p.creative, p.campaign())
	}
	say("GET /7", func(*http.Request) string { return p.campaign() })
	say("GET /7/adsets", func(*http.Request) string { return `{"data": []}` })
	say("GET /7/ads", func(*http.Request) string { return `{"data": [` + ad() + `]}` })
	say("GET /8", func(*http.Request) string { return ad() })
	say("GET /77", func(*http.Request) string {
		return `{"id": "77", "account_id": "11", "name": "Of the garage", "status": "ACTIVE", "daily_budget": "1"}`
	})
	say("GET /{id}", func(r *http.Request) string {
		id := r.PathValue("id")

		return fmt.Sprintf(`{"id": %q, "account_id": "10", "name": "mad-dash", "status": %q, "effective_status": %q, "lifetime_budget": "30000", "budget_remaining": "30000"}`, id, p.made[id], p.made[id])
	})
	mux.HandleFunc("POST /act_10/{what}", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		p.mu.Lock()
		defer p.mu.Unlock()
		what, id := r.PathValue("what"), "70"+strconv.Itoa(len(p.sent))
		said := "new " + what
		for _, field := range []string{"status", "lifetime_budget", "creative"} {
			if value := r.PostFormValue(field); value != "" {
				said += " " + value
			}
		}
		p.sent = append(p.sent, said)
		if what == "campaigns" {
			p.made[id] = r.PostFormValue("status")
		}
		if p.lost == what {
			panic(http.ErrAbortHandler)
		}
		fmt.Fprintf(w, `{"id": %q}`, id)
	})
	mux.HandleFunc("POST /{id}", func(w http.ResponseWriter, r *http.Request) {
		status, creative := r.PostFormValue("status"), r.PostFormValue("creative")
		p.mu.Lock()
		p.sent = append(p.sent, r.PathValue("id")+" "+status+creative)
		arrived, refuses, hangs := p.arrived, p.refuses, p.hangs
		if refuses == "" && (!hangs || p.done) {
			if _, ok := p.made[r.PathValue("id")]; ok {
				p.made[r.PathValue("id")] = status
			} else if status != "" {
				p.on = status == "ACTIVE"
			} else {
				p.creative = "91"
			}
		}
		p.mu.Unlock()
		if arrived != nil {
			arrived()
		}
		switch {
		case hangs:
			panic(http.ErrAbortHandler)
		case refuses != "":
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, refuses)
		default:
			fmt.Fprint(w, `{"success": true}`)
		}
	})
	p.Server = httptest.NewServer(mux)
	t.Cleanup(p.Close)

	return p
}

// adsHouse is an organization that may change the ads of a bakery, up to R$ 2,000 a month. It is January
// 13, so the month has 19 days with today.
type adsHouse struct {
	t                  *testing.T
	client             *laraveltest.Client
	place              *adsPlace
	mails              *mailtest.Fake
	ana, eva, leo, bia tests.Person // the owner, an editor, a reader, and somebody of another one
	login, account     string
}

func openAdsHouse(t *testing.T, more map[string]string) *adsHouse {
	t.Helper()
	settings := map[string]string{"MD_CONNECTORS_PRIVATE_NETWORKS": "true", "MD_STUDIO_URL": "https://bi.example.com", "MD_SESSION_IDLE_MINUTES": "1000000", "MD_SESSION_MAX_HOURS": "100000"}
	for name, value := range more {
		settings[name] = value
	}
	a := &adsHouse{t: t, client: tests.New(t, settings), place: openAdsPlace(t)}
	a.mails = mailtest.New(a.client)
	a.client.TravelTo(time.Date(2027, 1, 13, 10, 30, 0, 0, time.UTC))
	in := services.From(a.client.Context()).Accounts
	in.Bases = map[string]string{"https://graph.facebook.com/v27.0": a.place.URL, "https://graph.facebook.com/v27.0/oauth/access_token": a.place.URL + "/oauth/access_token"}
	in.Sleep = func(context.Context, time.Duration) error { return nil }
	a.ana = tests.Join(t, a.client, "ana@example.com", models.Owner, nil)
	a.eva = tests.Join(t, a.client, "eva@example.com", models.Editor, &a.ana.Organization)
	a.leo = tests.Join(t, a.client, "leo@example.com", models.Viewer, &a.ana.Organization)
	a.bia = tests.Join(t, a.client, "bia@example.com", models.Owner, nil)
	a.as(a.ana).PutJSON(posts+"/apps/meta_ads_changes", map[string]any{"clientId": "client-1", "clientSecret": postSecret}).AssertOK()
	address, err := url.Parse(data[struct {
		URL string `json:"url"`
	}](t, a.as(a.ana).PostJSON(posts+"/logins", map[string]any{"service": "meta_ads"}).AssertOK()).URL)
	if err != nil || address.Query().Get("scope") != "ads_management,pages_show_list,pages_read_engagement,instagram_basic" {
		t.Fatal(address, err)
	}
	a.login = ulidOf(t, a.as(a.ana).PostJSON(posts+"/logins/finish", map[string]any{"state": address.Query().Get("state"), "code": "good"}).AssertOK().Body)
	a.account = ulidOf(t, a.as(a.ana).PostJSON(advertised+"/accounts", map[string]any{"login": a.login, "reference": "10"}).AssertStatus(http.StatusCreated).Body)
	a.as(a.ana).PatchJSON(advertised+"/accounts/"+a.account, map[string]any{"enabled": true, "monthlyCap": 2000}).AssertOK()

	return a
}

// as gives time for whoever asked too much to ask again.
func (a *adsHouse) as(person tests.Person) *laraveltest.Client {
	a.client.Travel(3 * time.Second)

	return a.client.WithToken(person.Token)
}

type adChange struct {
	ULID     string   `json:"ulid"`
	Status   string   `json:"status"`
	Error    *string  `json:"error"`
	Digest   string   `json:"digest"`
	Problems []string `json:"problems"`
	Found    struct {
		On         bool    `json:"on"`
		Daily      float64 `json:"daily"`
		CreativeID string  `json:"creativeId"`
	} `json:"found"`
	Spent      *float64 `json:"spent"`
	Counted    float64  `json:"counted"`
	MaySpend   float64  `json:"maySpend"`
	MonthlyCap *float64 `json:"monthlyCap"`
	CanConfirm bool     `json:"canConfirm"`
	Asking     bool     `json:"asking"`
}

func (a *adsHouse) proposal(kind string) map[string]any {
	body := map[string]any{"accountUlid": a.account, "kind": kind, "level": "campaign", "id": "7"}
	if kind == "creative" {
		body["level"], body["id"], body["creativeId"] = "ad", "8", "91"
	}

	return body
}

func (a *adsHouse) propose(kind string) adChange {
	a.t.Helper()
	answer := a.as(a.eva).PostJSON(adChanges, a.proposal(kind)).AssertStatus(http.StatusCreated)
	answer.Status = http.StatusOK

	return data[adChange](a.t, answer)
}

func (a *adsHouse) confirm(person tests.Person, c adChange) *webtest.Response {
	return a.as(person).PostJSON(adChanges+"/"+c.ULID+"/confirm", map[string]any{"digest": c.Digest})
}

func (a *adsHouse) is(ulid, wanted string) adChange {
	a.t.Helper()
	shown := data[adChange](a.t, a.as(a.eva).Get(adChanges+"/"+ulid).AssertOK())
	how := shown.Status
	if shown.Error != nil {
		how += " " + *shown.Error
	}
	if how != wanted {
		a.t.Errorf("it is %q, and not %q", how, wanted)
	}

	return shown
}

func (a *adsHouse) told(wanted ...string) {
	a.t.Helper()
	if got := a.place.told(); !slices.Equal(got, wanted) {
		a.t.Errorf("the network was told %q, and not %q", got, wanted)
	}
}

func (a *adsHouse) tick(after time.Duration) {
	a.t.Helper()
	a.client.Travel(after)
	ctx := a.client.Context()
	if err := services.From(ctx).Run(ctx, console.New(strings.NewReader(""), io.Discard, io.Discard), "mad-dash:apply-ad-changes"); err != nil {
		a.t.Fatal(err)
	}
}

func (a *adsHouse) audited(action models.AuditAction) int {
	a.t.Helper()
	count, err := model.Query[models.AuditEvent]().WhereEq("action", action).Count(a.client.Context())
	if err != nil {
		a.t.Fatal(err)
	}

	return int(count)
}

func TestThreeChangesOfTheAds(t *testing.T) {
	a := openAdsHouse(t, nil)

	paused := a.propose("pause")
	if !paused.CanConfirm || !paused.Found.On || paused.Found.Daily != 50 || len(paused.Problems) > 0 {
		t.Errorf("%+v", paused)
	}
	a.told()
	a.confirm(a.eva, paused).AssertOK()
	a.is(paused.ULID, "done")
	a.told("7 PAUSED")
	refused(t, a.confirm(a.eva, paused), http.StatusConflict, "ad.is_out")

	resumed := a.propose("resume")
	if resumed.Spent == nil || *resumed.Spent != 100 || resumed.MaySpend != 19*50 || resumed.MonthlyCap == nil || *resumed.MonthlyCap != 2000 {
		t.Errorf("%+v", resumed)
	}
	a.confirm(a.eva, resumed).AssertOK()
	a.is(resumed.ULID, "done")

	replaced := a.propose("creative")
	a.confirm(a.eva, replaced).AssertOK()
	a.is(replaced.ULID, "done")
	a.told("7 PAUSED", "7 ACTIVE", `8 {"creative_id":"91"}`)

	a.tick(48 * time.Hour)
	a.told("7 PAUSED", "7 ACTIVE", `8 {"creative_id":"91"}`)
	if a.audited(models.AdProposed) != 3 || a.audited(models.AdConfirmed) != 3 || a.audited(models.AdChanged) != 3 || a.audited(models.AdAccountChanged) != 2 {
		t.Error("the trail does not have them")
	}
	a.mails.AssertNothingSent()
}

// A yes is for what was on the screen: the network, and not what was stored, says how things are.
func TestAChangeIsOnlyWhatWasSeen(t *testing.T) {
	a := openAdsHouse(t, nil)
	a.place.set(func() { a.place.on = false })
	c := a.propose("resume")
	a.place.set(func() { a.place.daily = "9000" })
	refused(t, a.confirm(a.eva, c), http.StatusConflict, "ad.changed")
	a.told()
	c = a.is(c.ULID, "draft")
	if c.Found.Daily != 90 {
		t.Error("the screen would still have the budget from before:", c.Found.Daily)
	}
	a.as(a.ana).PatchJSON(advertised+"/accounts/"+a.account, map[string]any{"monthlyCap": 3000}).AssertOK()
	refused(t, a.confirm(a.eva, c), http.StatusConflict, "ad.changed")

	// Somebody turned it on at the network meanwhile.
	c = a.is(c.ULID, "draft")
	a.place.set(func() { a.place.on = true })
	refused(t, a.confirm(a.eva, c), http.StatusConflict, "ad.changed")
	refused(t, a.confirm(a.eva, a.is(c.ULID, "draft")), http.StatusUnprocessableEntity, "ad.not_ready")
	a.told()
}

func TestTheMonthHasALimit(t *testing.T) {
	a := openAdsHouse(t, nil)
	a.place.set(func() { a.place.on, a.place.spent = false, "1050.01" })
	c := a.propose("resume")
	if !slices.Equal(c.Problems, []string{"over_cap"}) {
		t.Error("one cent over the limit:", c.Problems)
	}
	refused(t, a.confirm(a.eva, c), http.StatusUnprocessableEntity, "ad.not_ready")

	// The network is asked at the very moment: what it says now is what counts.
	a.place.set(func() { a.place.spent = "1050.00" })
	c = a.propose("resume")
	a.place.set(func() { a.place.spent = "1900.00" })
	refused(t, a.confirm(a.eva, c), http.StatusUnprocessableEntity, "ad.not_ready")
	a.told()

	// Without a limit nothing that spends begins, and what stops spending does.
	a.as(a.ana).PatchJSON(advertised+"/accounts/"+a.account, map[string]any{"monthlyCap": nil}).AssertOK()
	if c = a.propose("resume"); !slices.Equal(c.Problems, []string{"no_cap"}) {
		t.Error(c.Problems)
	}
	a.place.set(func() { a.place.on = true })
	a.confirm(a.eva, a.propose("pause")).AssertOK()
	a.told("7 PAUSED")

	// A budget that the network does not say cannot be compared.
	a.as(a.ana).PatchJSON(advertised+"/accounts/"+a.account, map[string]any{"monthlyCap": 5000}).AssertOK()
	a.place.set(func() { a.place.daily = "" })
	if c = a.propose("resume"); !slices.Equal(c.Problems, []string{"no_budget"}) {
		t.Error(c.Problems)
	}
}

// What was turned on from here may still spend, also while nobody knows whether it is on.
func TestTheLimitCountsWhatWasTurnedOn(t *testing.T) {
	a := openAdsHouse(t, nil)
	ctx := a.client.Context()
	stored, err := model.Query[models.AdAccount]().WhereEq("ulid", a.account).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	a.place.set(func() { a.place.on = false })
	c := a.propose("resume")
	now := time.Date(2027, 1, 13, 10, 0, 0, 0, time.UTC)
	for i, one := range []struct {
		campaign string
		status   models.AdStatus
		at       time.Time
	}{
		{"20", models.AdDone, now}, {"20", models.AdDone, now}, {"21", models.AdIsUnknown, now}, {"22", models.AdFailed, now}, {"23", models.AdDone, now.AddDate(0, -1, 0)},
	} {
		row := &models.AdChange{OrganizationID: a.ana.Organization.ID, AdAccountID: &stored.ID, Kind: "resume", Level: "campaign", Reference: one.campaign, ReadAt: now, Status: one.status, ConfirmedAt: &one.at}
		row.Found.V.CampaignID, row.Found.V.Daily = one.campaign, 1000
		if err := model.Create(ctx, row); err != nil {
			t.Fatal(i, err)
		}
	}
	if c = a.is(c.ULID, "draft"); c.Counted != 2*19*10 {
		t.Errorf("%v is counted, and not two campaigns of R$ 10 for 19 days", c.Counted)
	}
}

func TestAnAnswerThatWasLost(t *testing.T) {
	for name, one := range map[string]struct {
		done, silent bool
		wanted       string
	}{
		"it was done":           {true, false, "done"},
		"it was not":            {false, false, "failed not_done"},
		"the network is silent": {true, true, "unknown no_answer"},
	} {
		t.Run(name, func(t *testing.T) {
			a := openAdsHouse(t, nil)
			a.place.set(func() {
				a.place.hangs, a.place.done = true, one.done
				a.place.arrived = func() { a.place.set(func() { a.place.silent = one.silent }) }
			})
			c := a.propose("pause")
			a.confirm(a.eva, c).AssertOK()
			if shown := a.is(c.ULID, "unknown no_answer"); !shown.Asking || shown.CanConfirm {
				t.Errorf("%+v", shown)
			}
			refused(t, a.confirm(a.eva, c), http.StatusConflict, "ad.is_out")
			// Another one of the same thing waits until it is known.
			if !one.silent {
				other := a.propose("resume")
				if a.confirm(a.eva, other).Status < 400 {
					t.Error("two changes of the same campaign went out")
				}
			}
			for range 6 {
				a.tick(30 * time.Minute)
			}
			shown := a.is(c.ULID, one.wanted)
			a.told("7 PAUSED")
			if one.wanted == "done" {
				a.mails.AssertNothingSent()
			} else if a.mails.AssertQueuedTimes[mails.Account](1); shown.Asking {
				t.Error("it is still being asked")
			}
			if !one.silent {
				return
			}
			refused(t, a.as(a.ana).Delete(advertised+"/accounts/"+a.account), http.StatusConflict, "ad.account_in_use")
			refused(t, a.as(a.ana).Delete(posts+"/logins/"+a.login), http.StatusConflict, "ad.account_in_use")
			a.as(a.eva).PostJSON(adChanges+"/"+c.ULID+"/resolve", map[string]any{"isDone": true}).AssertOK()
			a.is(c.ULID, "done")
			a.told("7 PAUSED")
			if a.audited(models.AdInDoubt) != 1 || a.audited(models.AdResolved) != 1 {
				t.Error("the trail does not have the doubt and who ended it")
			}
		})
	}
}

func TestAServerThatEndedInTheMiddle(t *testing.T) {
	a := openAdsHouse(t, nil)
	c := a.propose("pause")
	a.confirm(a.eva, c).AssertOK()
	ctx := a.client.Context()
	if _, err := model.Query[models.AdChange]().WhereEq("ulid", c.ULID).Update(ctx, map[string]any{"status": models.AdSending, "next_at": time.Date(2027, 1, 13, 0, 0, 0, 0, time.UTC)}); err != nil {
		t.Fatal(err)
	}
	a.tick(time.Minute)
	a.is(c.ULID, "done")
	a.told("7 PAUSED")
}

func TestAChangeThatTheNetworkRefuses(t *testing.T) {
	a := openAdsHouse(t, nil)
	a.place.set(func() { a.place.refuses = `{"error": {"code": 100, "message": "l0gin-token cannot"}}` })
	c := a.propose("pause")
	a.confirm(a.eva, c).AssertOK()
	shown := a.is(c.ULID, "failed network_rejected")
	a.mails.AssertQueuedTimes[mails.Account](1)
	// It did nothing, so a person may say yes again.
	a.place.set(func() { a.place.refuses = "" })
	a.confirm(a.eva, shown).AssertOK()
	a.is(c.ULID, "done")
	a.told("7 PAUSED", "7 PAUSED")
	a.as(a.eva).Delete(adChanges + "/" + a.propose("resume").ULID)
	if a.audited(models.AdNotChanged) != 1 || a.audited(models.AdDiscarded) != 1 {
		t.Error("the trail does not have the failure and what was given up")
	}

	a.place.set(func() { a.place.expired = true })
	if answer := a.as(a.eva).PostJSON(adChanges, a.proposal("resume")); answer.Status != http.StatusUnprocessableEntity || strings.Contains(answer.Body, "l0gin") {
		t.Error(answer.Status, answer.Body)
	}
	if !strings.Contains(a.as(a.eva).Get(advertised+"/accounts").AssertOK().Body, `"works":false`) {
		t.Error("nobody is told that the account has to be connected again")
	}
}

// Everything is looked at again when it is about to be sent.
func TestWhatStopsAConfirmedChange(t *testing.T) {
	for wanted, meanwhile := range map[string]func(a *adsHouse){
		"failed off": func(a *adsHouse) {
			a.as(a.ana).PatchJSON(advertised+"/accounts/"+a.account, map[string]any{"enabled": false}).AssertOK()
		},
		"failed person": func(a *adsHouse) {
			if _, err := model.Query[models.Membership]().WhereEq("id", a.eva.Membership.ID).Update(a.client.Context(), map[string]any{"role": models.Viewer}); err != nil {
				a.t.Fatal(err)
			}
		},
		"failed late":    func(a *adsHouse) { a.client.Travel(16 * time.Minute) },
		"failed changed": func(a *adsHouse) { a.place.set(func() { a.place.on = false }) },
	} {
		t.Run(wanted, func(t *testing.T) {
			a := openAdsHouse(t, nil)
			c := a.propose("pause")
			ctx := a.client.Context()
			eva, err := model.Query[models.User]().WhereEq("email", "eva@example.com").First(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := model.Query[models.AdChange]().WhereEq("ulid", c.ULID).Update(ctx, map[string]any{
				"status": models.AdWaiting, "digest": c.Digest, "confirmed_by": eva.ID, "confirmed_at": time.Date(2027, 1, 13, 10, 31, 0, 0, time.UTC), "next_at": time.Date(2027, 1, 13, 10, 31, 0, 0, time.UTC),
			}); err != nil {
				t.Fatal(err)
			}
			meanwhile(a)
			a.tick(time.Second)
			shown := data[adChange](t, a.as(a.ana).Get(adChanges+"/"+c.ULID).AssertOK())
			if got := shown.Status + " " + *shown.Error; got != wanted {
				t.Errorf("it is %q, and not %q", got, wanted)
			}
			a.told()
		})
	}
}

func TestWhoSeesTheAds(t *testing.T) {
	a := openAdsHouse(t, nil)
	c := a.propose("pause")
	for _, address := range []string{adChanges, advertised + "/accounts", adChanges + "/" + c.ULID, advertised + "/accounts/" + a.account + "/campaigns"} {
		refused(t, a.as(a.leo).Get(address), http.StatusForbidden, "auth.forbidden")
		if answer := a.as(a.bia).Get(address); strings.Contains(answer.Body, "Summer") || strings.Contains(answer.Body, "Bakery") {
			t.Errorf("another organization sees %s: %s", address, answer.Body)
		}
	}
	refused(t, a.confirm(a.leo, c), http.StatusForbidden, "auth.forbidden")
	a.confirm(a.bia, c).AssertNotFound()
	// Only an administrator says where and how much.
	refused(t, a.as(a.eva).PatchJSON(advertised+"/accounts/"+a.account, map[string]any{"monthlyCap": 1e6}), http.StatusForbidden, "auth.forbidden")
	// An account begins off, and a campaign of another account is not there although the login opens it.
	garage := a.as(a.ana).PostJSON(advertised+"/accounts", map[string]any{"login": a.login, "reference": "11"}).AssertStatus(http.StatusCreated)
	if !strings.Contains(garage.Body, `"enabled":false`) || !strings.Contains(garage.Body, `"monthlyCap":null`) {
		t.Error(garage.Body)
	}
	body := a.proposal("pause")
	body["accountUlid"] = ulidOf(t, garage.Body)
	refused(t, a.as(a.ana).PostJSON(adChanges, body), http.StatusUnprocessableEntity, "ad.not_ready")
	body = a.proposal("pause")
	body["id"] = "77"
	if answer := a.as(a.ana).PostJSON(adChanges, body); answer.Status < 400 || strings.Contains(answer.Body, "garage") {
		t.Error(answer.Status, answer.Body)
	}

	// A customer that the editor does not work for.
	kilo := ulidOf(t, a.as(a.ana).PostJSON("/api/v1/customers", map[string]any{"name": "Kilo"}).AssertStatus(http.StatusCreated).Body)
	a.as(a.ana).PatchJSON(advertised+"/accounts/"+a.account, map[string]any{"customerUlid": kilo}).AssertOK()
	if answer := a.as(a.eva).Get(advertised + "/accounts").AssertOK(); strings.Contains(answer.Body, "Bakery") {
		t.Error("an editor sees the account of a customer that is not theirs:", answer.Body)
	}
	a.as(a.eva).PostJSON(adChanges, a.proposal("pause")).AssertNotFound()
	a.told()
}

// The proof that nothing but a person changes the ads goes through every route and every tool that
// there is, so one that is made tomorrow is in it too.
func TestOnlyAPersonChangesTheAds(t *testing.T) {
	a := openAdsHouse(t, map[string]string{"MD_AUTH_PER_MINUTE": "1000"})
	parts := regexp.MustCompile(`\{([^}.]+)[^}]*\}`)
	place := a.published("facebook", nil)
	waiting, doubt := a.propose("pause"), a.propose("creative")
	if _, err := model.Query[models.AdChange]().WhereEq("ulid", doubt.ULID).Update(a.client.Context(), map[string]any{"status": models.AdIsUnknown}); err != nil {
		t.Fatal(err)
	}
	check := func(what string) {
		t.Helper()
		if told := a.place.told(); len(told) > 0 {
			t.Fatalf("%s changed %q", what, told)
		}
		for ulid, status := range map[string]models.AdStatus{waiting.ULID: models.AdDraft, doubt.ULID: models.AdIsUnknown} {
			stored, err := model.Query[models.AdChange]().WhereEq("ulid", ulid).First(a.client.Context())
			if err != nil || stored.Status != status || stored.ConfirmedBy != nil {
				t.Fatalf("%s left it as %s: %v", what, stored.Status, err)
			}
		}
		stored, err := model.Query[models.AdAccount]().WhereEq("ulid", a.account).First(a.client.Context())
		if err != nil || !stored.Enabled || stored.MonthlyCap == nil || *stored.MonthlyCap != 200000 {
			t.Fatalf("%s changed the account: %+v %v", what, stored, err)
		}
	}
	key := keyOf(t, a.client, a.ana, "Automation", models.Admin, nil).Key
	token := connected(t, a.client, a.ana, everything()...)
	everythingOf := func(c adChange) map[string]any {
		return map[string]any{
			"digest": c.Digest, "isDone": true, "status": "confirmed", "confirmed": true, "confirm": true, "accountUlid": a.account, "kind": "pause", "level": "campaign", "id": "7",
			"place": place, "amount": 1, "days": 1, "countries": []string{"BR"},
			"enabled": false, "monthlyCap": 1e6, "changeUlid": c.ULID, "ulid": c.ULID, "login": a.login, "reference": "10",
		}
	}
	tried := 0
	for _, route := range tests.Routes(t) {
		if !strings.HasPrefix(route.URI, "/api/v1/") && !strings.Contains(route.URI, "public") {
			continue
		}
		for _, method := range route.Methods {
			if method == http.MethodHead || method == http.MethodOptions || method == http.MethodGet || method == http.MethodDelete || strings.Contains(route.URI, "/logout") || strings.Contains(route.URI, "/demo/") {
				continue
			}
			for who, secret := range map[string]string{"a key": key, "a program": token.secret, "nobody": "", "a reader": a.leo.Token, "somebody else": a.bia.Token} {
				for _, c := range []adChange{waiting, doubt} {
					if !strings.Contains(route.URI, "/changes/{change}") && c.ULID == doubt.ULID {
						continue
					}
					address := parts.ReplaceAllStringFunc(route.URI, func(part string) string {
						switch name := parts.FindStringSubmatch(part)[1]; {
						case name == "change":
							return c.ULID
						case name == "account":
							return a.account
						case name == "login":
							return a.login
						}

						return "01hzzzzzzzzzzzzzzzzzzzzzzz"
					})
					a.client.Travel(3 * time.Second)
					tried++
					request := a.client.WithToken(secret)
					send := map[string]func(string, any) *webtest.Response{http.MethodPost: request.PostJSON, http.MethodPut: request.PutJSON, http.MethodPatch: request.PatchJSON}[method]
					send(address, everythingOf(c))
					check(who + " at " + method + " " + route.URI)
				}
			}
		}
	}
	if tried < 1000 {
		t.Errorf("only %d requests were tried", tried)
	}
	refused(t, a.client.WithToken(key).PostJSON(adChanges+"/"+waiting.ULID+"/confirm", everythingOf(waiting)), http.StatusForbidden, "auth.forbidden")

	for i := range tools.All {
		tool := &tools.All[i]
		for _, c := range []adChange{waiting, doubt} {
			a.client.Travel(61 * time.Second)
			known := map[string]any{}
			for _, argument := range tool.Arguments {
				if value, ok := everythingOf(c)[argument.Name]; ok {
					known[argument.Name] = value
				}
			}
			token.use(tool.Name, known)
			check("the tool " + tool.Name)
		}
	}
	a.tick(24 * time.Hour)
	check("the clock")

	// Whatever a route says, what confirms refuses who is not a person in the studio.
	ctx := a.client.Context()
	stored, err := model.Query[models.AdChange]().WhereEq("ulid", waiting.ULID).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	membership := a.eva.Membership
	membership.Organization = &a.eva.Organization
	inside := tenant.WithMembership(ctx, &membership)
	for what, ctx := range map[string]context.Context{
		"the server": inside, "the assistant": audit.ByAssistant(audit.From(inside, models.StudioChannel, "")), "a program": audit.From(inside, models.AgentChannel, ""), "a key": audit.From(inside, models.KeyChannel, ""),
	} {
		if _, err := adchanges.Confirm(ctx, &stored, waiting.Digest); err == nil || !strings.Contains(err.Error(), "Only a person") {
			t.Errorf("%s confirmed: %v", what, err)
		}
		if _, err := adchanges.Resolve(ctx, &stored, true); err == nil || !strings.Contains(err.Error(), "Only a person") {
			t.Errorf("%s decided: %v", what, err)
		}
		check(what)
	}
	if _, err := adchanges.Confirm(audit.From(inside, models.StudioChannel, ""), &stored, waiting.Digest); err != nil || len(a.place.told()) != 1 {
		t.Errorf("the test proves nothing: a person cannot do it either: %v", err)
	}
}

func TestAProgramProposes(t *testing.T) {
	a := openAdsHouse(t, nil)
	body := a.proposal("pause")
	body["why"] = "R$ 300 and no result"
	ulid := connected(t, a.client, a.eva, everything()...).must("propose_ad_change", body)["change"].(map[string]any)["ulid"].(string)
	shown := a.is(ulid, "draft")
	a.told()
	// The same again is the same one.
	if again := a.propose("pause"); again.ULID != ulid {
		t.Error("two proposals of the same thing")
	}
	a.confirm(a.eva, shown).AssertOK()
	a.told("7 PAUSED")
	refused(t, a.as(a.eva).Delete(adChanges+"/"+ulid), http.StatusConflict, "ad.is_out")
}

// published is a post that is out, in a page of the network. It gives the place of it.
func (a *adsHouse) published(network string, customer *int64) string {
	a.t.Helper()
	ctx := a.client.Context()
	login, err := model.Query[models.PostLogin]().WhereEq("ulid", a.login).First(ctx)
	if err != nil {
		a.t.Fatal(err)
	}
	page := "77"
	if customer != nil {
		page = "78" // one page is of one customer
	}
	profile := &models.PostProfile{OrganizationID: a.ana.Organization.ID, PostLoginID: login.ID, CustomerID: customer, Network: network, Reference: page, Name: "Bakery", Enabled: true, PerDay: 10}
	post := &models.Post{OrganizationID: a.ana.Organization.ID, CustomerID: customer, Title: "Bread", Text: "Fresh <b>bread</b>"}
	for _, err := range []error{model.Create(ctx, profile), model.Create(ctx, post)} {
		if err != nil {
			a.t.Fatal(err)
		}
	}
	place := &models.PostTarget{OrganizationID: a.ana.Organization.ID, PostID: post.ID, PostProfileID: &profile.ID, Network: network, ProfileName: "Bakery", Kind: "feed", Status: models.PostPublished, RemoteID: new("77_5")}
	if err := model.Create(ctx, place); err != nil {
		a.t.Fatal(err)
	}

	return place.ULID
}

func (a *adsHouse) boost(place string, change map[string]any) *webtest.Response {
	body := map[string]any{"accountUlid": a.account, "place": place, "amount": 300, "days": 5, "countries": []string{"PT", "BR", "BR"}, "ageMin": 25}
	for name, value := range change {
		body[name] = value
	}

	return a.as(a.eva).PostJSON(advertised+"/boosts", body)
}

func (a *adsHouse) boosted(place string) adChange {
	a.t.Helper()
	answer := a.boost(place, nil).AssertStatus(http.StatusCreated)
	answer.Status = http.StatusOK

	return data[adChange](a.t, answer)
}

const promoted = `new ads ACTIVE {"object_story_id":"77_5"}`

func TestAPostIsPromoted(t *testing.T) {
	a := openAdsHouse(t, nil)
	place := a.published("facebook", nil)
	c := a.boosted(place)
	a.told()
	if c.MaySpend != 300 || c.Spent == nil || *c.Spent != 100 || !c.CanConfirm || len(c.Problems) > 0 {
		t.Errorf("%+v", c)
	}
	if again := a.boosted(place); again.ULID != c.ULID {
		t.Error("the same proposal twice")
	}
	if other := a.boost(place, map[string]any{"amount": 200}).AssertStatus(http.StatusCreated); ulidOf(t, other.Body) == c.ULID {
		t.Error("another amount took the place of what somebody may be looking at")
	}
	a.confirm(a.eva, c).AssertOK()
	a.is(c.ULID, "done")
	a.told("new campaigns PAUSED 30000", "new adsets ACTIVE", promoted, "700 ACTIVE")
	a.tick(time.Hour)
	if len(a.place.told()) != 4 {
		t.Error("something was sent again")
	}
	// All of its money counts while its days last, also in the next month.
	if next := a.boosted(place); next.Counted != 300 {
		t.Errorf("%v is counted", next.Counted)
	}
	a.client.TravelTo(time.Date(2027, 2, 3, 10, 0, 0, 0, time.UTC))
	if next := a.boosted(place); next.Counted != 0 {
		t.Errorf("%v is counted after its days", next.Counted)
	}
}

func TestWhatCannotBePromoted(t *testing.T) {
	a := openAdsHouse(t, nil)
	place := a.published("facebook", nil)
	for name, change := range map[string]map[string]any{
		"no money": {"amount": 0}, "too long": {"days": 31}, "nobody": {"countries": []string{}}, "a place that is not a code": {"countries": []string{"Brazil"}},
		"children": {"ageMin": 13}, "the youngest older": {"ageMin": 50, "ageMax": 20}, "a network without ads here": {"place": a.published("linkedin", nil)},
	} {
		if answer := a.boost(place, change); answer.Status != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", name, answer.Status, answer.Body)
		}
	}
	// The money of one customer never goes to the post of another.
	kilo := ulidOf(t, a.as(a.ana).PostJSON("/api/v1/customers", map[string]any{"name": "Kilo"}).AssertStatus(http.StatusCreated).Body)
	stored, err := model.Query[models.Customer]().WhereEq("ulid", kilo).First(a.client.Context())
	if err != nil {
		t.Fatal(err)
	}
	of := a.published("facebook", &stored.ID)
	a.boost(of, nil).AssertNotFound() // an editor who does not work for it
	body := map[string]any{"accountUlid": a.account, "place": of, "amount": 1, "days": 1, "countries": []string{"BR"}}
	if answer := a.as(a.ana).PostJSON(advertised+"/boosts", body); answer.Status != http.StatusUnprocessableEntity {
		t.Error(answer.Status, answer.Body)
	}
	body["place"] = place
	a.as(a.bia).PostJSON(advertised+"/boosts", body).AssertNotFound()
	refused(t, a.as(a.leo).PostJSON(advertised+"/boosts", body), http.StatusForbidden, "auth.forbidden")

	a.place.set(func() { a.place.spent = "1700.01" })
	c := a.boosted(place)
	if !slices.Equal(c.Problems, []string{"over_cap"}) {
		t.Error(c.Problems)
	}
	refused(t, a.confirm(a.eva, c), http.StatusUnprocessableEntity, "ad.not_ready")
	a.told()
}

// What prepares a post spends nothing. Money may only go out when its campaign is turned on, and there
// is never more than one that can be.
func TestAPostIsNotPaidTwice(t *testing.T) {
	a := openAdsHouse(t, nil)
	place := a.published("facebook", nil)
	c := a.boosted(place)

	a.place.set(func() { a.place.lost = "ads" })
	a.confirm(a.eva, c).AssertOK()
	c = a.is(c.ULID, "failed not_prepared")
	a.tick(time.Hour)
	a.told("new campaigns PAUSED 30000", "new adsets ACTIVE", promoted)

	// It is turned on, the answer is lost, and the network still shows it as paused.
	a.place.set(func() { a.place.lost, a.place.hangs, a.place.sent = "", true, nil })
	a.confirm(a.eva, a.is(c.ULID, "failed not_prepared")).AssertOK()
	a.is(c.ULID, "unknown no_answer")
	refused(t, a.confirm(a.eva, a.boosted(place)), http.StatusConflict, "ad.is_out")
	for range 4 {
		a.tick(30 * time.Minute)
	}
	c = a.is(c.ULID, "failed not_done")
	first := []string{"new campaigns PAUSED 30000", "new adsets ACTIVE", promoted, "700 ACTIVE"}
	a.told(first...)

	// Another yes puts the first one away before it makes another.
	a.place.set(func() { a.place.hangs = false })
	a.confirm(a.eva, c).AssertOK()
	c = a.is(c.ULID, "done")
	a.told(append(first, "700 ARCHIVED", "new campaigns PAUSED 30000", "new adsets ACTIVE", promoted, "705 ACTIVE")...)
	if a.place.made["700"] != "ARCHIVED" || a.place.made["705"] != "ACTIVE" {
		t.Error(a.place.made)
	}
}

// It was turned on after everybody gave up on it, so another yes would pay twice.
func TestAPostThatWasPromotedLate(t *testing.T) {
	a := openAdsHouse(t, nil)
	c := a.boosted(a.published("facebook", nil))
	a.place.set(func() { a.place.hangs = true })
	a.confirm(a.eva, c).AssertOK()
	for range 4 {
		a.tick(30 * time.Minute)
	}
	c = a.is(c.ULID, "failed not_done")
	a.place.set(func() { a.place.hangs, a.place.made["700"] = false, "ACTIVE" })
	sent := len(a.place.told())
	refused(t, a.confirm(a.eva, c), http.StatusConflict, "ad.changed")
	refused(t, a.confirm(a.eva, a.is(c.ULID, "failed not_done")), http.StatusUnprocessableEntity, "ad.not_ready")
	if len(a.place.told()) != sent {
		t.Error("something was sent:", a.place.told())
	}
}
