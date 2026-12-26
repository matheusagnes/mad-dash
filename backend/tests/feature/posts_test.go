package feature_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/console"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/audit"
	"app/mails"
	"app/models"
	"app/posting"
	"app/services"
	"app/tenant"
	"app/tests"
	"app/tools"
)

const (
	posts       = "/api/v1/posts"
	postSecret  = "p0st-s3cret-that-nobody-sees"
	postMorning = "2027-01-13T09:30:00-03:00" // two hours after the clock of newsroom
)

// page is a fake of the network, with one page of a bakery.
type page struct {
	*httptest.Server
	mu    sync.Mutex
	out   []string // what was published
	files []string // what it was told to bring
	// arrived runs when a post arrives, and status is the answer. Zero hangs up after taking it.
	arrived func()
	status  int
	refuses string // the body of a refusal
	expired bool
	listed  bool // whether it says what it has
}

func (p *page) set(change func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	change()
}

func (p *page) published() []string {
	p.mu.Lock()
	defer p.mu.Unlock()

	return append([]string{}, p.out...)
}

func openPage(t *testing.T) *page {
	t.Helper()
	p := &page{status: http.StatusOK, listed: true}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /oauth/access_token", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"access_token": "l0gin-token", "expires_in": 5184000}`)
	})
	mux.HandleFunc("GET /me", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"id": "9", "name": "Ana of the agency"}`)
	})
	mux.HandleFunc("GET /me/permissions", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"data": [{"permission": "pages_manage_posts", "status": "granted"}]}`)
	})
	mux.HandleFunc("GET /me/accounts", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"data": [{"id": "77", "name": "Bakery"}, {"id": "78", "name": "Garage"}]}`)
	})
	mux.HandleFunc("GET /{page}", func(w http.ResponseWriter, _ *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.expired {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error": {"code": 190, "message": "l0gin-token is over"}}`)

			return
		}
		fmt.Fprint(w, `{"access_token": "p4ge-token"}`)
	})
	mux.HandleFunc("POST /{page}/feed", func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		arrived, status, refuses := p.arrived, p.status, p.refuses
		if status == http.StatusOK || status == 0 {
			p.out = append(p.out, r.PathValue("page")+": "+r.FormValue("message"))
		}
		p.mu.Unlock()
		if arrived != nil {
			arrived()
		}
		if status == 0 {
			panic(http.ErrAbortHandler)
		}
		w.WriteHeader(status)
		if status != http.StatusOK {
			fmt.Fprint(w, refuses)

			return
		}
		fmt.Fprintf(w, `{"id": "%s_1"}`, r.PathValue("page"))
	})
	mux.HandleFunc("GET /{page}/published_posts", func(w http.ResponseWriter, _ *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		if !p.listed || len(p.out) == 0 {
			fmt.Fprint(w, `{"data": []}`)

			return
		}
		_, text, _ := strings.Cut(p.out[len(p.out)-1], ": ")
		fmt.Fprintf(w, `{"data": [{"id": "77_1", "message": %q, "permalink_url": "https://www.facebook.com/77_1", "created_time": "2027-01-13T12:30:02+0000"}]}`, text)
	})
	p.Server = httptest.NewServer(mux)
	t.Cleanup(p.Close)

	return p
}

// newsroom is an organization that publishes in the page of a bakery, which is not of a customer.
type newsroom struct {
	t                  *testing.T
	client             *laraveltest.Client
	page               *page
	mails              *mailtest.Fake
	ana, eva, leo, bia tests.Person // the owner, an editor, a reader, and somebody of another one
	login, profile     string
}

func openNewsroom(t *testing.T, more map[string]string) *newsroom {
	t.Helper()
	settings := map[string]string{"MD_SQLITE_ROOT": t.TempDir(), "MD_CONNECTORS_PRIVATE_NETWORKS": "true", "MD_STUDIO_URL": "https://bi.example.com", "MD_SESSION_IDLE_MINUTES": "1000000", "MD_SESSION_MAX_HOURS": "100000"}
	for name, value := range more {
		settings[name] = value
	}
	n := &newsroom{t: t, client: tests.New(t, settings), page: openPage(t)}
	n.mails = mailtest.New(n.client)
	n.client.TravelTo(time.Date(2027, 1, 13, 10, 30, 0, 0, time.UTC))
	in := services.From(n.client.Context()).Accounts
	in.Bases = map[string]string{"https://graph.facebook.com/v27.0": n.page.URL, "https://graph.facebook.com/v27.0/oauth/access_token": n.page.URL + "/oauth/access_token"}
	in.Sleep = func(context.Context, time.Duration) error { return nil }
	n.ana = tests.Join(t, n.client, "ana@example.com", models.Owner, nil)
	n.eva = tests.Join(t, n.client, "eva@example.com", models.Editor, &n.ana.Organization)
	n.leo = tests.Join(t, n.client, "leo@example.com", models.Viewer, &n.ana.Organization)
	n.bia = tests.Join(t, n.client, "bia@example.com", models.Owner, nil)
	n.as(n.ana).PutJSON(posts+"/apps/meta_posts", map[string]any{"clientId": "client-1", "clientSecret": postSecret}).AssertOK()
	n.login = n.signIn(n.ana)
	n.profile = n.add("77", nil)
	n.as(n.ana).PatchJSON(posts+"/profiles/"+n.profile, map[string]any{"enabled": true}).AssertOK()

	return n
}

// as gives time for whoever asked too much to ask again.
func (n *newsroom) as(person tests.Person) *laraveltest.Client {
	n.client.Travel(100 * time.Millisecond)

	return n.client.WithToken(person.Token)
}

func (n *newsroom) signIn(person tests.Person) string {
	n.t.Helper()
	address, err := url.Parse(data[struct {
		URL string `json:"url"`
	}](n.t, n.as(person).PostJSON(posts+"/logins", map[string]any{"service": "facebook"}).AssertOK()).URL)
	if err != nil || address.Query().Get("redirect_uri") != "https://bi.example.com/posts/callback" {
		n.t.Fatal(address, err)
	}

	return ulidOf(n.t, n.as(person).PostJSON(posts+"/logins/finish", map[string]any{"state": address.Query().Get("state"), "code": "good"}).AssertOK().Body)
}

func (n *newsroom) add(reference string, customer any) string {
	n.t.Helper()

	return ulidOf(n.t, n.as(n.ana).PostJSON(posts+"/profiles", map[string]any{"login": n.login, "reference": reference, "customerUlid": customer}).AssertStatus(http.StatusCreated).Body)
}

// article is a post as the studio gets it.
type article struct {
	ULID       string `json:"ulid"`
	Status     string `json:"status"`
	Review     string `json:"review"`
	Digest     string `json:"digest"`
	CanConfirm bool   `json:"canConfirm"`
	Places     []struct {
		ULID        string  `json:"ulid"`
		Status      string  `json:"status"`
		Digest      string  `json:"digest"`
		FinalText   string  `json:"finalText"`
		Error       *string `json:"error"`
		URL         *string `json:"url"`
		ConfirmedBy *string `json:"confirmedBy"`
		Asking      bool    `json:"asking"`
		Held        bool    `json:"held"`
		Problems    []struct {
			Field string `json:"field"`
			Code  string `json:"code"`
		} `json:"problems"`
	} `json:"places"`
	Notes []struct {
		Kind    string `json:"kind"`
		Current bool   `json:"current"`
	} `json:"notes"`
}

// how is the state of the post and of its places, with why.
func (a article) how() string {
	said := a.Status
	for _, one := range a.Places {
		said += " " + one.Status
		if one.Error != nil {
			said += ":" + *one.Error
		}
	}

	return said
}

func (n *newsroom) write(more map[string]any) article {
	n.t.Helper()
	body := map[string]any{"title": "Bread", "text": "Fresh bread at seven", "places": []any{map[string]any{"profileUlid": n.profile, "kind": "feed"}}}
	for name, value := range more {
		body[name] = value
	}
	answer := n.as(n.eva).PostJSON(posts, body).AssertStatus(http.StatusCreated)
	answer.Status = http.StatusOK

	return data[article](n.t, answer)
}

func (n *newsroom) show(ulid string) article {
	n.t.Helper()

	return data[article](n.t, n.as(n.eva).Get(posts+"/"+ulid).AssertOK())
}

func (n *newsroom) confirm(person tests.Person, a article) *webtest.Response {
	places := []any{}
	for _, one := range a.Places {
		places = append(places, map[string]any{"ulid": one.ULID, "digest": one.Digest})
	}

	return n.as(person).PostJSON(posts+"/"+a.ULID+"/confirm", map[string]any{"places": places})
}

func (n *newsroom) tick(after time.Duration) {
	n.t.Helper()
	n.client.Travel(after)
	ctx := n.client.Context()
	if err := services.From(ctx).Run(ctx, console.New(strings.NewReader(""), io.Discard, io.Discard), "mad-dash:publish-posts"); err != nil {
		n.t.Fatal(err)
	}
}

func (n *newsroom) out(wanted ...string) {
	n.t.Helper()
	if got := n.page.published(); strings.Join(got, "|") != strings.Join(wanted, "|") {
		n.t.Errorf("%q is out, and not %q", got, wanted)
	}
}

func (n *newsroom) is(ulid, wanted string) article {
	n.t.Helper()
	shown := n.show(ulid)
	if shown.how() != wanted {
		n.t.Errorf("it is %q, and not %q", shown.how(), wanted)
	}

	return shown
}

func (n *newsroom) audited(action models.AuditAction) int {
	n.t.Helper()
	count, err := model.Query[models.AuditEvent]().WhereEq("action", action).Count(n.client.Context())
	if err != nil {
		n.t.Fatal(err)
	}

	return int(count)
}

// trail looks for the lines of an action, and for what none of them may say.
func (n *newsroom) trail(action models.AuditAction, wanted int) {
	n.t.Helper()
	events, err := model.Query[models.AuditEvent]().WhereEq("action", action).Get(n.client.Context())
	if err != nil {
		n.t.Fatal(err)
	}
	if len(events) != wanted {
		n.t.Errorf("the trail says %q %d times, and not %d", action, len(events), wanted)
	}
	for _, event := range events {
		if event.Details == nil {
			continue
		}
		for _, secret := range []string{postSecret, "l0gin", "p4ge", "onerror"} {
			if strings.Contains(*event.Details, secret) {
				n.t.Errorf("the trail tells a secret: %s", *event.Details)
			}
		}
	}
}

func TestAPostGoesOutWhenAPersonSaysSo(t *testing.T) {
	n := openNewsroom(t, nil)
	made := n.write(nil)
	n.tick(time.Hour)
	n.out()
	if !made.CanConfirm || made.how() != "draft draft" {
		t.Error(made)
	}
	n.confirm(n.eva, made).AssertOK()
	n.out("77: Fresh bread at seven")
	shown := n.is(made.ULID, "published published")
	if *shown.Places[0].URL != "https://www.facebook.com/77_1" || *shown.Places[0].ConfirmedBy != "eva@example.com" {
		t.Error(shown)
	}
	// Once is once: again it is refused, and time brings nothing.
	refused(t, n.confirm(n.eva, shown), http.StatusConflict, "post.is_out")
	n.tick(48 * time.Hour)
	n.out("77: Fresh bread at seven")
	// What is out stays: it cannot say another thing, nor go away.
	refused(t, n.as(n.eva).Delete(posts+"/"+made.ULID), http.StatusConflict, "post.is_out")
	if n.audited(models.PostConfirmed) != 1 || n.audited(models.PostWentOut) != 1 {
		t.Error("the trail does not have it")
	}
	n.mails.AssertNothingSent()
}

func TestAScheduledPostGoesOutAtItsTime(t *testing.T) {
	n := openNewsroom(t, nil)
	made := n.write(map[string]any{"publishAt": postMorning})
	n.confirm(n.eva, made).AssertOK()
	n.is(made.ULID, "scheduled scheduled")
	n.tick(time.Hour)
	n.out()
	n.tick(time.Hour + time.Minute)
	n.out("77: Fresh bread at seven")
	n.is(made.ULID, "published published")
}

// Two hours later nobody wants "good morning". It waits for a person, who is told.
func TestALatePostDoesNotGoOut(t *testing.T) {
	n := openNewsroom(t, nil)
	made := n.write(map[string]any{"publishAt": postMorning})
	n.confirm(n.eva, made).AssertOK()
	n.tick(4 * time.Hour)
	n.out()
	shown := n.is(made.ULID, "failed failed:late")
	n.mails.AssertQueuedTimes[mails.Account](1)
	refused(t, n.confirm(n.eva, shown), http.StatusUnprocessableEntity, "validation.failed") // its time is over
	now := data[article](t, n.as(n.eva).PatchJSON(posts+"/"+made.ULID, map[string]any{"publishAt": nil}).AssertOK())
	n.out()
	n.confirm(n.eva, now).AssertOK()
	n.out("77: Fresh bread at seven")
}

func TestWhatChangesAfterItWasConfirmedWaitsForAPerson(t *testing.T) {
	for what, change := range map[string]map[string]any{
		"the text": {"text": "Stale bread"}, "the time": {"publishAt": "2027-01-13T09:31:00-03:00"},
		"the text of the place": {"places": "text"}, "the options": {"places": "options"},
	} {
		t.Run(what, func(t *testing.T) {
			n := openNewsroom(t, nil)
			made := n.write(map[string]any{"publishAt": postMorning})
			n.confirm(n.eva, made).AssertOK()
			switch change["places"] {
			case "text":
				change = map[string]any{"places": []any{map[string]any{"profileUlid": n.profile, "kind": "feed", "text": "Stale bread"}}}
			case "options":
				change = map[string]any{"places": []any{map[string]any{"profileUlid": n.profile, "kind": "feed", "options": map[string]any{"link": "https://a.example"}}}}
			}
			n.as(n.eva).PatchJSON(posts+"/"+made.ULID, change).AssertOK()
			n.is(made.ULID, "draft draft")
			n.tick(2*time.Hour + 2*time.Minute)
			n.out()
			// The confirmation of before is for what was there before.
			refused(t, n.confirm(n.eva, made), http.StatusConflict, "post.changed")
		})
	}
	t.Run("the name of it does not go out", func(t *testing.T) {
		n := openNewsroom(t, nil)
		made := n.write(map[string]any{"publishAt": postMorning})
		n.confirm(n.eva, made).AssertOK()
		n.as(n.eva).PatchJSON(posts+"/"+made.ULID, map[string]any{"title": "Another"}).AssertOK()
		n.is(made.ULID, "scheduled scheduled")
	})
	t.Run("a variable", func(t *testing.T) {
		n := openNewsroom(t, nil)
		word := ulidOf(t, n.as(n.eva).PostJSON(posts+"/snippets", map[string]any{"kind": "variable", "name": "price", "text": "10"}).AssertStatus(http.StatusCreated).Body)
		made := n.write(map[string]any{"publishAt": postMorning, "text": "Bread for {{ Price }}"})
		if made.Places[0].FinalText != "Bread for 10" {
			t.Error(made.Places[0].FinalText)
		}
		n.confirm(n.eva, made).AssertOK()
		n.as(n.eva).PatchJSON(posts+"/snippets/"+word, map[string]any{"text": "1"}).AssertOK()
		n.tick(2*time.Hour + time.Minute)
		n.out()
		n.is(made.ULID, "failed failed:changed")
	})
}

// The worst that can happen is to publish twice.
func TestALostAnswerIsNeverSentAgain(t *testing.T) {
	t.Run("the network says that it is there", func(t *testing.T) {
		n := openNewsroom(t, nil)
		n.page.status = 0
		made := n.write(map[string]any{"publishAt": postMorning})
		n.confirm(n.eva, made).AssertOK()
		n.tick(2 * time.Hour)
		n.is(made.ULID, "unknown unknown:no_answer")
		// Nothing of it can change while nobody knows.
		refused(t, n.as(n.eva).PatchJSON(posts+"/"+made.ULID, map[string]any{"text": "Other"}), http.StatusConflict, "post.is_out")
		refused(t, n.confirm(n.eva, made), http.StatusConflict, "post.is_out")
		n.tick(2 * time.Minute)
		n.is(made.ULID, "published published")
		n.out("77: Fresh bread at seven")
		n.mails.AssertNothingSent()
	})
	t.Run("the network does not say", func(t *testing.T) {
		n := openNewsroom(t, nil)
		n.page.status, n.page.listed = 0, false
		made := n.write(nil)
		n.confirm(n.eva, made).AssertOK()
		if !n.is(made.ULID, "unknown unknown:no_answer").Places[0].Asking {
			t.Error("the network is not being asked")
		}
		for range 10 {
			n.tick(2 * time.Hour)
		}
		shown := n.is(made.ULID, "unknown unknown:no_answer")
		if shown.Places[0].Asking {
			t.Error("it asks for ever")
		}
		n.out("77: Fresh bread at seven")
		n.mails.AssertQueuedTimes[mails.Account](1)

		place := posts + "/" + made.ULID + "/places/" + shown.Places[0].ULID
		n.as(n.eva).PostJSON(place+"/look", nil).AssertOK()
		if n.is(made.ULID, "unknown unknown:no_answer").Places[0].Asking {
			t.Error("it asks for ever")
		}
		n.mails.AssertQueuedTimes[mails.Account](1)
		n.as(n.eva).PostJSON(place+"/resolve", map[string]any{"isOut": false}).AssertOK()
		shown = n.is(made.ULID, "failed failed:not_sent")
		n.trail(models.PostInDoubt, 1)
		n.trail(models.PostResolved, 1)
		n.out("77: Fresh bread at seven")
		// Now a person knows that it is not there, and may confirm it again.
		n.page.set(func() { n.page.status = http.StatusOK })
		n.confirm(n.eva, shown).AssertOK()
		n.out("77: Fresh bread at seven", "77: Fresh bread at seven")
		n.is(made.ULID, "published published")
	})
	t.Run("the server ended in the middle", func(t *testing.T) {
		n := openNewsroom(t, nil)
		made := n.write(map[string]any{"publishAt": postMorning})
		n.confirm(n.eva, made).AssertOK()
		_, err := model.Query[models.PostTarget]().WhereEq("ulid", made.Places[0].ULID).Update(n.client.Context(), map[string]any{
			"status": models.PostPublishing, "stage": models.StageSending, "attempts": 1, "sent_at": time.Date(2027, 1, 13, 12, 30, 0, 0, time.UTC), "sent_text": "Fresh bread at seven",
		})
		if err != nil {
			t.Fatal(err)
		}
		n.page.listed = false
		for range 10 {
			n.tick(3 * time.Hour)
		}
		n.out()
		n.is(made.ULID, "unknown unknown:no_answer")
	})
}

func TestTwoServersPublishOnce(t *testing.T) {
	n := openNewsroom(t, nil)
	made := n.write(map[string]any{"publishAt": postMorning})
	n.confirm(n.eva, made).AssertOK()
	n.client.Travel(2 * time.Hour)
	ctx := n.client.Context()
	id, err := model.Query[models.PostTarget]().WhereEq("ulid", made.Places[0].ULID).Value[int64](ctx, "id")
	if err != nil {
		t.Fatal(err)
	}
	job := posting.Publish{TargetID: id}
	// Another one comes while the network has the first in its hands.
	n.page.arrived = func() {
		if err := job.Handle(ctx); err != nil {
			t.Error(err)
		}
	}
	var together sync.WaitGroup
	for range 4 {
		together.Go(func() {
			if err := job.Handle(ctx); err != nil {
				t.Error(err)
			}
		})
	}
	together.Wait()
	n.out("77: Fresh bread at seven")
	n.is(made.ULID, "published published")
}

func TestARefusalAndABusyNetwork(t *testing.T) {
	n := openNewsroom(t, nil)
	n.page.status, n.page.refuses = http.StatusBadRequest, `{"error": {"code": 100, "message": "p4ge-token <img src=x onerror=alert(1)>"}}`
	made := n.write(nil)
	n.confirm(n.eva, made).AssertOK()
	shown := n.is(made.ULID, "failed failed:network_rejected")
	if body := n.as(n.eva).Get(posts + "/" + made.ULID).Body; strings.Contains(body, "onerror") || strings.Contains(body, "p4ge") {
		t.Error("the words of the network are shown:", body)
	}
	n.tick(24 * time.Hour)
	n.is(made.ULID, "failed failed:network_rejected")

	// The limit is one that the network counted before it did anything.
	n.page.set(func() { n.page.refuses = `{"error": {"code": 368}}` })
	n.confirm(n.eva, shown).AssertOK()
	n.is(made.ULID, "failed failed:network_rejected")
	n.out()
	n.trail(models.PostDidNot, 2)
}

func TestAnAccountThatHasToSignInAgain(t *testing.T) {
	n := openNewsroom(t, nil)
	made := n.write(map[string]any{"publishAt": postMorning})
	n.confirm(n.eva, made).AssertOK()
	n.page.expired = true
	n.tick(2 * time.Hour)
	n.out()
	n.is(made.ULID, "failed failed:network_unauthorized")
	n.mails.AssertQueued[mails.Account]()
	logins := n.as(n.ana).Get(posts + "/logins").AssertOK().Body
	if !strings.Contains(logins, `"reconnect"`) || strings.Contains(logins, "l0gin") {
		t.Error(logins)
	}
	again := data[article](t, n.as(n.eva).PatchJSON(posts+"/"+made.ULID, map[string]any{"publishAt": nil}).AssertOK())
	refused(t, n.confirm(n.eva, again), http.StatusUnprocessableEntity, "connector.unauthorized")
	n.page.expired = false
	if n.signIn(n.ana) != n.login {
		t.Error("the same person has two logins")
	}
	n.trail(models.PostLoginChanged, 2)
	n.confirm(n.eva, again).AssertOK()
	n.out("77: Fresh bread at seven")
}

func TestWhatStopsAConfirmedPost(t *testing.T) {
	for what, one := range map[string]struct {
		change func(n *newsroom)
		wanted string
	}{
		"the page was turned off": {func(n *newsroom) {
			n.as(n.ana).PatchJSON(posts+"/profiles/"+n.profile, map[string]any{"enabled": false}).AssertOK()
		}, "off"},
		"who confirmed only reads now": {func(n *newsroom) {
			if _, err := model.Query[models.Membership]().WhereEq("user_id", n.eva.User.ID).Update(n.client.Context(), map[string]any{"role": models.Viewer}); err != nil {
				n.t.Fatal(err)
			}
		}, "person"},
		"the day is full": {func(n *newsroom) {
			n.as(n.ana).PatchJSON(posts+"/profiles/"+n.profile, map[string]any{"perDay": 1}).AssertOK()
			n.confirm(n.eva, n.write(map[string]any{"text": "The first"})).AssertOK()
		}, "per_day"},
	} {
		t.Run(what, func(t *testing.T) {
			n := openNewsroom(t, nil)
			made := n.write(map[string]any{"publishAt": postMorning})
			n.confirm(n.eva, made).AssertOK()
			one.change(n)
			n.tick(2 * time.Hour)
			for _, text := range n.page.published() {
				if text != "77: The first" {
					t.Errorf("%q is out", text)
				}
			}
			shown := data[article](t, n.as(n.ana).Get(posts+"/"+made.ULID).AssertOK())
			if shown.how() != "failed failed:"+one.wanted {
				t.Error(shown.how())
			}
		})
	}
}

func TestAPageBeginsTurnedOff(t *testing.T) {
	n := openNewsroom(t, nil)
	other := n.add("78", nil)
	n.trail(models.PostProfileChange, 3)
	made := n.write(map[string]any{"places": []any{map[string]any{"profileUlid": other, "kind": "feed"}}})
	if len(made.Places[0].Problems) != 1 || made.Places[0].Problems[0].Code != "off" {
		t.Error(made.Places[0].Problems)
	}
	refused(t, n.confirm(n.eva, made), http.StatusUnprocessableEntity, "post.not_ready")
	n.out()
}

func TestCancelling(t *testing.T) {
	n := openNewsroom(t, nil)
	made := n.write(map[string]any{"publishAt": postMorning})
	n.confirm(n.ana, made).AssertOK()
	n.as(n.eva).PostJSON(posts+"/"+made.ULID+"/cancel", nil).AssertOK()
	n.trail(models.PostCancelled, 1)
	n.tick(2 * time.Hour)
	n.out()
	n.is(made.ULID, "draft draft")
	n.as(n.eva).Delete(posts + "/" + made.ULID).AssertStatus(http.StatusNoContent)
}

// An approval is of the content that was approved, and publishes nothing.
func TestAnApprovalIsOfWhatWasSeen(t *testing.T) {
	n := openNewsroom(t, nil)
	made := n.write(map[string]any{"publishAt": postMorning})
	notes := posts + "/" + made.ULID + "/notes"
	n.as(n.eva).PostJSON(notes, map[string]any{"kind": "asked"}).AssertOK()
	n.is(made.ULID, "in_review draft")
	n.as(n.ana).PostJSON(notes, map[string]any{"kind": "approved", "digest": made.Digest}).AssertOK()
	n.is(made.ULID, "approved draft")
	n.trail(models.PostReviewed, 2)
	n.tick(2 * time.Hour)
	n.out()
	n.as(n.eva).PatchJSON(posts+"/"+made.ULID, map[string]any{"text": "Other words"}).AssertOK()
	shown := n.is(made.ULID, "draft draft")
	if shown.Review != "" || shown.Notes[1].Current {
		t.Error(shown)
	}
	refused(t, n.as(n.ana).PostJSON(notes, map[string]any{"kind": "approved", "digest": made.Digest}), http.StatusConflict, "post.changed")
}

// what a request has to say to confirm, to resolve or to change, whichever the route is.
func (n *newsroom) everythingOf(a article) map[string]any {
	return map[string]any{
		"places": []any{map[string]any{"ulid": a.Places[0].ULID, "digest": a.Places[0].Digest}}, "isOut": true, "status": "scheduled", "confirmed": true, "digest": a.Digest, "kind": "approved",
		"publishAt": postMorning, "customerUlid": nil, "name": "Zoe",
	}
}

// The proof that nothing but a person publishes goes through every route and every tool that there is,
// so one that is made tomorrow is in it too.
func TestOnlyAPersonPublishes(t *testing.T) {
	n := openNewsroom(t, map[string]string{"MD_AUTH_PER_MINUTE": "1000"})
	parts := regexp.MustCompile(`\{([^}.]+)[^}]*\}`)
	waiting := n.write(map[string]any{"publishAt": postMorning})
	doubt := n.write(map[string]any{"text": "In doubt"})
	if _, err := model.Query[models.PostTarget]().WhereEq("ulid", doubt.Places[0].ULID).Update(n.client.Context(), map[string]any{"status": models.PostUnknown}); err != nil {
		t.Fatal(err)
	}
	link := n.link(nil, waiting, doubt)
	check := func(what string) {
		t.Helper()
		if out := n.page.published(); len(out) > 0 {
			t.Fatalf("%s published %q", what, out)
		}
		target, err := model.Query[models.PostTarget]().WhereEq("ulid", waiting.Places[0].ULID).First(n.client.Context())
		if err != nil || target.Status != models.PostDraft || target.ConfirmedBy != nil {
			t.Fatalf("%s left the post as %s: %v", what, target.Status, err)
		}
		other, err := model.Query[models.PostTarget]().WhereEq("ulid", doubt.Places[0].ULID).First(n.client.Context())
		if err != nil || other.Status != models.PostUnknown {
			t.Fatalf("%s decided that the post is %s: %v", what, other.Status, err)
		}
	}
	key := keyOf(t, n.client, n.ana, "Automation", models.Admin, nil).Key
	token := connected(t, n.client, n.ana, everything()...)
	callers := map[string]string{"a key": key, "a program": token.secret, "nobody": "", "a reader": n.leo.Token, "somebody else": n.bia.Token}
	tried := 0
	for _, route := range tests.Routes(t) {
		if !strings.Contains(route.URI, "post") && !strings.HasPrefix(route.URI, "/api/v1/") && !strings.Contains(route.URI, "public") {
			continue
		}
		for _, method := range route.Methods {
			// What takes the posts away or signs people out has its own tests.
			if method == http.MethodHead || method == http.MethodOptions || method == http.MethodDelete || strings.Contains(route.URI, "/logout") || strings.Contains(route.URI, "/demo/") {
				continue
			}
			for who, secret := range callers {
				for _, a := range []article{waiting, doubt} {
					if !strings.Contains(route.URI, "/posts/{post}") && a.ULID == doubt.ULID {
						continue
					}
					address := parts.ReplaceAllStringFunc(route.URI, func(part string) string {
						switch parts.FindStringSubmatch(part)[1] {
						case "post":
							return a.ULID
						case "place":
							return a.Places[0].ULID
						case "profile":
							return n.profile
						case "login":
							return n.login
						case "link":
							return link.ULID
						case "token":
							return link.token()
						}

						return "01hzzzzzzzzzzzzzzzzzzzzzzz"
					})
					if route.URI == posts+"/{post}" {
						continue // changing the draft is what they may do, and it is below
					}
					n.client.Travel(time.Second)
					request := n.client.WithToken(secret)
					if method == http.MethodGet {
						request.Get(address)
					} else {
						tried++
						send := map[string]func(string, any) *webtest.Response{http.MethodPost: request.PostJSON, http.MethodPut: request.PutJSON, http.MethodPatch: request.PatchJSON}[method]
						send(address, n.everythingOf(a))
					}
					check(who + " at " + method + " " + route.URI)
				}
			}
		}
	}
	if tried < 1000 {
		t.Errorf("only %d requests were tried", tried)
	}
	if approved := n.show(waiting.ULID); approved.Review != "approved" {
		t.Errorf("the test proves nothing: nobody could answer through the link: %q", approved.Review)
	}
	refused(t, n.client.WithToken(key).PostJSON(posts+"/"+waiting.ULID+"/confirm", n.everythingOf(waiting)), http.StatusForbidden, "auth.forbidden")
	refused(t, n.as(n.leo).PostJSON(posts+"/"+waiting.ULID+"/confirm", n.everythingOf(waiting)), http.StatusForbidden, "auth.forbidden")

	// The tools, with everything that each one could ask for.
	for i := range tools.All {
		tool := &tools.All[i]
		if tool.Name == "delete_post" {
			continue
		}
		for _, a := range []article{waiting, doubt} {
			n.client.Travel(61 * time.Second)
			arguments := n.everythingOf(a)
			delete(arguments, "places")
			arguments["postUlid"], arguments["placeUlid"], arguments["ulid"], arguments["profileUlid"], arguments["confirm"], arguments["text"] = a.ULID, a.Places[0].ULID, a.ULID, n.profile, true, "Said by a program"
			known := map[string]any{}
			for _, argument := range tool.Arguments {
				if value, ok := arguments[argument.Name]; ok {
					known[argument.Name] = value
				}
			}
			token.use(tool.Name, known)
			check("the tool " + tool.Name)
		}
	}
	n.tick(24 * time.Hour)
	check("the clock")

	// Whatever a route says, the one that confirms refuses who is not a person in the studio.
	ctx := n.client.Context()
	post, err := model.Query[models.Post]().WhereEq("ulid", waiting.ULID).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	membership := n.eva.Membership
	membership.Organization = &n.eva.Organization
	inside := tenant.WithMembership(ctx, &membership)
	shown := data[article](t, n.as(n.eva).PatchJSON(posts+"/"+waiting.ULID, map[string]any{"publishAt": nil}).AssertOK())
	seen := func() map[string]string { return map[string]string{shown.Places[0].ULID: shown.Places[0].Digest} }
	for what, ctx := range map[string]context.Context{
		"the server": inside, "the assistant": audit.ByAssistant(audit.From(inside, models.StudioChannel, "")), "a program": audit.From(inside, models.AgentChannel, ""), "a key": audit.From(inside, models.KeyChannel, ""),
	} {
		if _, err := posting.Confirm(ctx, &post, seen()); err == nil || !strings.Contains(err.Error(), "Only a person") {
			t.Errorf("%s confirmed: %v", what, err)
		}
		check(what)
	}
	if _, err := posting.Confirm(audit.From(inside, models.StudioChannel, ""), &post, seen()); err != nil {
		t.Errorf("the test proves nothing: a person cannot do it either: %v", err)
	}
	if len(n.page.published()) != 1 {
		t.Error("the test proves nothing: a person does not publish either")
	}
}

func TestAProgramWritesDrafts(t *testing.T) {
	n := openNewsroom(t, nil)
	key := n.client.WithToken(keyOf(t, n.client, n.ana, "Automation", models.Editor, nil).Key)
	body := map[string]any{"text": "By a key", "publishAt": postMorning, "places": []any{map[string]any{"profileUlid": n.profile, "kind": "feed"}}}
	made := key.PostJSON(posts, body).AssertStatus(http.StatusCreated)
	if !strings.Contains(made.Body, `"canConfirm":false`) {
		t.Error("a key may confirm:", made.Body)
	}
	key.Get(posts).AssertOK().AssertSee("By a key")
	ulid := connected(t, n.client, n.ana, everything()...).makes("post", map[string]any{"text": "By a program", "places": body["places"]})
	shown := n.is(ulid, "draft draft")

	// A program that changes what a person confirmed takes the confirmation back.
	n.client.Travel(time.Minute)
	later := data[article](t, n.as(n.eva).PatchJSON(posts+"/"+shown.ULID, map[string]any{"publishAt": postMorning}).AssertOK())
	n.confirm(n.eva, later).AssertOK()
	key.PatchJSON(posts+"/"+shown.ULID, map[string]any{"text": "Something else"}).AssertOK()
	n.is(shown.ULID, "draft draft")
	n.tick(3 * time.Hour)
	n.out()
}

func TestWhoSeesThePosts(t *testing.T) {
	a := openClientele(t, map[string]string{"MD_CONNECTORS_PRIVATE_NETWORKS": "true"})
	n := &newsroom{t: t, client: a.client, page: openPage(t), ana: a.ana, eva: a.eva}
	services.From(a.client.Context()).Accounts.Bases = map[string]string{"https://graph.facebook.com/v27.0": n.page.URL, "https://graph.facebook.com/v27.0/oauth/access_token": n.page.URL + "/oauth/access_token"}
	a.owner.PutJSON(posts+"/apps/meta_posts", map[string]any{"clientId": "client-1", "clientSecret": postSecret}).AssertOK()
	n.login = n.signIn(a.ana)
	n.profile = n.add("77", a.kilo.ulid)
	a.owner.PatchJSON(posts+"/profiles/"+n.profile, map[string]any{"enabled": true}).AssertOK()
	made := n.write(map[string]any{"text": "Of kilo alone", "customerUlid": a.kilo.ulid})

	// Bob works for another customer, Carl for none, and the people of the customer are not in the studio.
	for _, person := range []tests.Person{a.bob, a.carl, a.pia} {
		as := a.as(person)
		for _, address := range []string{posts, posts + "/profiles", posts + "/files", posts + "/snippets"} {
			if answer := as.Get(address); strings.Contains(answer.Body, "kilo") || strings.Contains(answer.Body, "KILO") || strings.Contains(answer.Body, "Bakery") {
				t.Errorf("%s sees %s", person.User.Email, answer.Body)
			}
		}
		for _, answer := range []*webtest.Response{
			as.Get(posts + "/" + made.ULID), n.confirm(person, made), as.PatchJSON(posts+"/"+made.ULID, map[string]any{"text": "Mine"}), as.Delete(posts + "/" + made.ULID),
			as.PostJSON(posts+"/"+made.ULID+"/notes", map[string]any{"kind": "comment", "text": "Hi"}),
		} {
			if answer.Status != http.StatusNotFound && answer.Status != http.StatusForbidden {
				t.Errorf("%s gets %d %s", person.User.Email, answer.Status, answer.Body)
			}
		}
	}
	n.out()
	// The page of a customer does not take the posts of the house, nor of another one.
	for _, customer := range []any{nil, a.zulu.ulid} {
		refused(t, a.owner.PostJSON(posts, map[string]any{"text": "Bread", "customerUlid": customer, "places": []any{map[string]any{"profileUlid": n.profile, "kind": "feed"}}}), http.StatusUnprocessableEntity, "validation.failed")
	}
	n.confirm(a.eva, made).AssertOK()
	n.out("77: Of kilo alone")
	// Only an administrator says where the organization publishes.
	for _, answer := range []*webtest.Response{
		n.as(a.eva).PostJSON(posts+"/logins", map[string]any{"service": "facebook"}), n.as(a.eva).PostJSON(posts+"/profiles", map[string]any{"login": n.login, "reference": "78"}),
		n.as(a.eva).PatchJSON(posts+"/profiles/"+n.profile, map[string]any{"perDay": 100}), n.as(a.eva).Delete(posts + "/profiles/" + n.profile), n.as(a.eva).Get(posts + "/apps"),
	} {
		refused(t, answer, http.StatusForbidden, "auth.forbidden")
	}
}

func picture(t *testing.T, side int) []byte {
	t.Helper()
	drawn := image.NewRGBA(image.Rect(0, 0, side, side))
	for i := range side {
		drawn.Set(i, i, color.RGBA{200, 30, 30, 255})
	}
	var file bytes.Buffer
	if err := png.Encode(&file, drawn); err != nil {
		t.Fatal(err)
	}

	return file.Bytes()
}

func TestTheFilesOfThePosts(t *testing.T) {
	n := openNewsroom(t, map[string]string{"APP_URL": "https://bi.example.com", "MD_POSTS_MAX_MB": "1"})
	send := func(person tests.Person, name string, content []byte) *webtest.Response {
		return n.as(person).Upload(posts+"/files", nil, webtest.File{Field: "file", Name: name, Content: content})
	}
	kept := send(n.eva, "cake.png", picture(t, 400)).AssertStatus(http.StatusCreated)
	if !strings.Contains(kept.Body, `"image/jpeg"`) || !strings.Contains(kept.Body, `"width":400`) {
		t.Error(kept.Body)
	}
	ulid := ulidOf(t, kept.Body)
	for name, content := range map[string]string{"page.png": "<img src=x onerror=alert(1)> and some more", "drawing.svg": "<svg xmlns='http://www.w3.org/2000/svg'/>", "nothing.png": "x"} {
		if answer := send(n.eva, name, []byte(content)); answer.Status != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", name, answer.Status, answer.Body)
		}
	}
	refused(t, send(n.leo, "cake.png", picture(t, 10)), http.StatusForbidden, "auth.forbidden")
	n.as(n.eva).Get(posts + "/files/" + ulid + "/content").AssertOK()
	refused(t, n.as(n.bia).Get(posts+"/files/"+ulid+"/content"), http.StatusNotFound, "resource.not_found")

	// The network brings it with an address that is only for this file, and that ends.
	ctx := n.client.Context()
	file, err := model.Query[models.PostFile]().WhereEq("ulid", ulid).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	made := n.write(map[string]any{"files": []any{map[string]any{"file": ulid, "alt": "A cake"}}})
	membership := n.eva.Membership
	membership.Organization = &n.eva.Organization
	post, err := posting.Find(tenant.WithMembership(ctx, &membership), made.ULID)
	if err != nil {
		t.Fatal(err)
	}
	opened, err := posting.Open(tenant.WithMembership(ctx, &membership), post)
	if err != nil {
		t.Fatal(err)
	}
	address := strings.TrimPrefix(opened.Targets[0].Post.Files[0].Address, "https://bi.example.com")
	answer := n.client.WithToken("").Get(address).AssertOK()
	if int64(len(answer.Body)) != file.Bytes || answer.Header.Get("Content-Type") != "image/jpeg" {
		t.Error(len(answer.Body), answer.Header)
	}
	for _, wrong := range []string{strings.Replace(address, ulid, "01hzzzzzzzzzzzzzzzzzzzzzzz", 1), address[:len(address)-6] + "0.jpg", posting.FilesPath + ulid, posting.FilesPath + "../" + ulid} {
		if answer := n.client.WithToken("").Get(wrong); answer.Status != http.StatusNotFound {
			t.Errorf("%s answers %d", wrong, answer.Status)
		}
	}
	n.client.Travel(25 * time.Hour)
	if answer := n.client.WithToken("").Get(address); answer.Status != http.StatusNotFound {
		t.Error("the address works for ever")
	}
	refused(t, n.as(n.eva).Delete(posts+"/files/"+ulid), http.StatusConflict, "post.is_out")

	// Nobody but the network can use what the network cannot reach.
	closed := openNewsroom(t, nil)
	ulid = ulidOf(t, closed.as(closed.eva).Upload(posts+"/files", nil, webtest.File{Field: "file", Name: "a.png", Content: picture(t, 400)}).AssertStatus(http.StatusCreated).Body)
	inside := closed.write(map[string]any{"files": []any{map[string]any{"file": ulid}}})
	if len(inside.Places[0].Problems) != 1 || inside.Places[0].Problems[0].Code != "not_reachable" {
		t.Error(inside.Places[0].Problems)
	}
}

func TestTheFilesOfWhoLeftGoAway(t *testing.T) {
	n := openNewsroom(t, nil)
	ctx := n.client.Context()
	customer := ulidOf(t, n.as(n.ana).PostJSON("/api/v1/customers", map[string]any{"name": "Bakery"}).AssertStatus(http.StatusCreated).Body)
	send := func(person tests.Person, of string) string {
		return ulidOf(t, n.as(person).Upload(posts+"/files", url.Values{"customerUlid": {of}}, webtest.File{Field: "file", Name: "a.png", Content: picture(t, 400)}).AssertStatus(http.StatusCreated).Body)
	}
	theirs, ours, another := send(n.ana, customer), send(n.ana, ""), send(n.bia, "")
	directory := services.From(ctx).Settings.Posts.Directory
	arriving := filepath.Join(directory, "arriving")
	if err := os.WriteFile(arriving, []byte("half of a video"), 0o600); err != nil {
		t.Fatal(err)
	}
	kept := func(wanted ...string) {
		t.Helper()
		n.client.Travel(48 * time.Hour)
		now := n.client.Now()
		if err := os.Chtimes(arriving, now, now); err != nil {
			t.Fatal(err)
		}
		if err := services.From(ctx).Run(n.client.Context(), console.New(strings.NewReader(""), io.Discard, io.Discard), "mad-dash:prune-post-files"); err != nil {
			t.Fatal(err)
		}
		entries, err := os.ReadDir(directory)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, entry := range entries {
			got = append(got, entry.Name())
		}
		wanted = append(wanted, "arriving")
		slices.Sort(wanted)
		if !slices.Equal(got, wanted) {
			t.Errorf("the disk has %q, and not %q", got, wanted)
		}
	}
	kept(theirs, ours, another)
	n.as(n.ana).Delete("/api/v1/customers/" + customer).AssertStatus(http.StatusNoContent)
	kept(ours, another)
	if _, err := model.Query[models.Organization]().WhereEq("id", n.ana.Organization.ID).Delete(ctx); err != nil {
		t.Fatal(err)
	}
	kept(another)
}
