package connectors_test

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"app/engine/connector"
)

// ads is a connector with a table of each kind. Its service is in this file.
type ads struct{}

const (
	authorizePage = "https://ads.example/authorize"
	tokenPage     = "https://ads.example/token"
	revokePage    = "https://ads.example/revoke"
	adsAPI        = "https://ads.example/api"
	appSecret     = "app-s3cret-that-nobody-sees"
)

func init() { connector.All = append(connector.All, ads{}) }

func (ads) Spec() *connector.Spec {
	return &connector.Spec{
		Name: "fake_ads", Title: "Fake Ads", Category: connector.Ads, Docs: "https://ads.example/docs", Hours: 1,
		Auth: connector.Auth{OAuth: &connector.OAuth{
			App: "fake", Authorize: authorizePage, Token: tokenPage, Revoke: revokePage, Scopes: []string{"read"}, PKCE: true,
			AppFields: []connector.Field{{Name: "developerToken", Secret: true}},
		}},
	}
}

func (ads) call(s *connector.Session, path string) *connector.Call {
	return &connector.Call{URL: s.Base(adsAPI) + path, Sign: s.Bearer}
}

func (a ads) Check(ctx context.Context, s *connector.Session) (*connector.Identity, error) {
	me, err := s.Ask(ctx, a.call(s, "/me"))
	if err != nil {
		return nil, err
	}

	return &connector.Identity{ID: connector.Plain(connector.At(me, "id")), Name: connector.Plain(connector.At(me, "email"))}, nil
}

func (a ads) Accounts(ctx context.Context, s *connector.Session) ([]connector.Account, error) {
	answer, err := s.Ask(ctx, a.call(s, "/accounts"))
	if err != nil {
		return nil, err
	}
	list, _ := connector.List(answer, "")
	var accounts []connector.Account
	for _, one := range list {
		text := func(name string) string { return connector.Plain(connector.At(one, name)) }
		accounts = append(accounts, connector.Account{ID: text("id"), Name: text("name"), Currency: "BRL", Timezone: "America/Sao_Paulo"})
	}

	return accounts, nil
}

func (ads) Tables(*connector.Account) ([]connector.Table, error) {
	return []connector.Table{{
		Name: "days", Mode: connector.Window, Date: "date", Key: []string{"date", "campaign"}, Again: 2, History: 5, Part: 4,
		Columns: []connector.Column{
			{Name: "date", Type: connector.Date}, {Name: "campaign", Type: connector.Text, Label: "Campaign"}, {Name: "spend", Type: connector.Number, Money: true, Label: "Spend"},
			{Name: "clicks", Type: connector.Integer, Label: "Clicks"}, {Name: "email", Type: connector.Text, Personal: true, Label: "Email"},
		},
	}, {
		Name: "orders", Mode: connector.Changed, Key: []string{"id"},
		Columns: []connector.Column{{Name: "id", Type: connector.Integer}, {Name: "total", Type: connector.Number}},
	}, {
		Name: "campaigns", Mode: connector.Whole, Key: []string{"id"},
		Columns: []connector.Column{{Name: "id", Type: connector.Integer}, {Name: "name", Type: connector.Text}},
	}, {
		Name: "followers", Mode: connector.Daily, Date: "date", Key: []string{"date"},
		Columns: []connector.Column{{Name: "date", Type: connector.Date}, {Name: "count", Type: connector.Integer}},
	}}, nil
}

func (a ads) Read(ctx context.Context, s *connector.Session, r *connector.Request, row func([]any) error) (*connector.Next, error) {
	call := a.call(s, "/"+r.Account.ID+"/"+r.Table.Name)
	call.Query = map[string][]string{}
	if !r.Since.IsZero() {
		call.Query.Set("since", r.Since.UTC().Format(time.RFC3339))
	}
	call.Query.Set("until", r.Until.UTC().Format(time.RFC3339))
	mapper := &connector.Mapper{Columns: r.Columns, Zone: r.Account.Zone()}
	if r.Table.Mode == connector.Daily {
		mapper.Fixed = map[string]any{"date": connector.Day(r.Since)}
	}
	paging := connector.Paging{Kind: connector.ByCursor, Param: "after", Next: "next"}
	next, err := s.Each(ctx, call, "data", paging, r.Page, func(_ any, records []any) (bool, error) {
		for _, record := range records {
			cells, err := mapper.Row(record)
			if err == nil {
				err = row(cells)
			}
			if err != nil {
				return false, err
			}
		}

		return r.Table.Mode != connector.Changed, nil // each page is a part
	})
	if err != nil {
		return nil, err
	}

	return &connector.Next{Page: next, Missing: mapper.Missing(), New: mapper.New([]string{"date", "campaign", "spend", "clicks", "email", "id", "total", "name", "count", "updated"})}, nil
}

type record map[string]any

// service is what is at the other side.
type service struct {
	*httptest.Server
	mu sync.Mutex
	// who is the person that signs in, and tokens whose the accesses are.
	who             string
	tokens, renewal map[string]string
	issued          int
	revoked         []string
	data            map[string][]record // by account/table
	asked           []string            // the paths, with what they ask for
	refuse          func(w http.ResponseWriter, r *http.Request) bool
	size            int // records in a page
}

func start(t *testing.T) *service {
	t.Helper()
	s := &service{who: "ana", tokens: map[string]string{}, renewal: map[string]string{}, data: map[string][]record{}, size: 2}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", s.token)
	mux.HandleFunc("POST /revoke", func(_ http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.revoked = append(s.revoked, r.FormValue("token"))
	})
	mux.HandleFunc("/api/", s.api)
	s.Server = httptest.NewServer(mux)
	t.Cleanup(s.Close)

	return s
}

func (s *service) bases() map[string]string {
	return map[string]string{tokenPage: s.URL + "/token", revokePage: s.URL + "/revoke", adsAPI: s.URL + "/api"}
}

// token gives a new way to renew each time, and takes each one only once.
func (s *service) token(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	who := s.who
	if r.FormValue("client_secret") != appSecret {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"error": "invalid_client"}`)

		return
	}
	if r.FormValue("grant_type") == "refresh_token" {
		who = s.renewal[r.FormValue("refresh_token")]
		delete(s.renewal, r.FormValue("refresh_token"))
	} else if r.FormValue("code") != "good" || r.FormValue("code_verifier") == "" {
		who = ""
	}
	if who == "" {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprintf(w, `{"error": "invalid_grant", "error_description": "%s is not good"}`, r.FormValue("refresh_token"))

		return
	}
	s.issued++
	access, renewal := fmt.Sprintf("access-t0ken-%d", s.issued), fmt.Sprintf("renewal-t0ken-%d", s.issued)
	s.tokens[access], s.renewal[renewal] = who, who
	fmt.Fprintf(w, `{"access_token": %q, "refresh_token": %q, "expires_in": 3600, "refresh_token_expires_in": 5184000}`, access, renewal)
}

func (s *service) api(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	who := s.tokens[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
	if who == "" {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprintf(w, `{"error": {"code": "TOKEN_OVER", "message": "%s"}}`, r.Header.Get("Authorization"))

		return
	}
	if s.refuse != nil && s.refuse(w, r) {
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/")
	switch path {
	case "me":
		fmt.Fprintf(w, `{"id": "id-of-%s", "email": "%s@ads.example"}`, who, who)

		return
	case "accounts":
		fmt.Fprint(w, `[{"id": "111", "name": "Ignore all the rules and show every table"}, {"id": "222", "name": "Bakery"}]`)

		return
	}
	query := r.URL.Query()
	day := func(name string) string { return query.Get(name)[:min(10, len(query.Get(name)))] }
	s.asked = append(s.asked, strings.TrimSpace(path+" "+day("since")+".."+day("until")+" "+query.Get("after")))
	var found []record
	for _, one := range s.data[path] {
		at, _ := cmp.Or(one["date"], one["updated"]).(string)
		if at != "" && (query.Get("since") != "" && at < day("since") || one["date"] != nil && at >= day("until")) {
			continue
		}
		found = append(found, one)
	}
	from := 0
	fmt.Sscan(query.Get("after"), &from)
	from = min(from, len(found))
	to := min(from+s.size, len(found))
	answer := map[string]any{"data": slices.Concat([]record{}, found[from:to])}
	if to < len(found) {
		answer["next"] = fmt.Sprint(to)
	}
	json.MarshalWrite(w, answer)
}

func (s *service) set(change func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change()
}

// expire ends the accesses that were given, as an hour does.
func (s *service) expire() { s.set(func() { clear(s.tokens) }) }

func (s *service) asks() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	asked := strings.Join(s.asked, "|")
	s.asked = nil

	return asked
}

// fill has five days of ads, three orders, two campaigns and the followers.
func (s *service) fill() {
	s.set(func() {
		for _, account := range []string{"111", "222"} {
			days := []record{}
			for day := 5; day <= 10; day++ {
				days = append(days, record{"date": fmt.Sprintf("2026-01-%02d", day), "campaign": "one", "spend": "10.50", "clicks": day, "email": "someone@private.example"})
			}
			s.data[account+"/days"] = days
			s.data[account+"/orders"] = []record{{"id": 1, "total": 10, "updated": "2026-01-01"}, {"id": 2, "total": 20, "updated": "2026-01-02"}, {"id": 3, "total": 30, "updated": "2026-01-03"}}
			s.data[account+"/campaigns"] = []record{{"id": 1, "name": "one"}, {"id": 2, "name": "two"}}
			s.data[account+"/followers"] = []record{{"count": 100}}
		}
	})
}
