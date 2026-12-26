package connector

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// onlyRead are the permissions that cannot change anything at the service.
var onlyRead = []string{
	"openid", "email", "ads_read", "read_insights", "pages_show_list", "pages_read_engagement", "instagram_basic", "instagram_manage_insights",
	"threads_basic", "threads_manage_insights", "user.info.basic", "user.info.profile", "user.info.stats", "video.list",
	"user_accounts:read", "boards:read", "pins:read", "ads:read", "r_ads", "r_ads_reporting", "ads.read", "offline.access",
}

// chosenThere are the services whose permissions are not in the login, but in the app that was
// registered. The steps on the screen say to mark only the ones to read.
var chosenThere = []string{"nuvemshop", "tiktok_ads"}

func TestAPermissionThatWritesIsDeclared(t *testing.T) {
	for _, service := range All {
		spec := service.Spec()
		login := spec.Auth.OAuth
		if login == nil {
			continue
		}
		writes := len(login.Scopes) == 0 && !slices.Contains(chosenThere, spec.Name)
		for _, scope := range login.Scopes {
			writes = writes || !slices.Contains(onlyRead, scope) && !strings.HasSuffix(scope, ".readonly")
		}
		if writes != login.WritesToo {
			t.Errorf("%s asks for %q, and WritesToo is %t", spec.Name, login.Scopes, login.WritesToo)
		}
		if login.WritesToo != (len(login.Asks) > 0) {
			t.Errorf("%s has no list of what may be asked, or has one for nothing", spec.Name)
		}
		for _, ask := range login.Asks {
			if ask.Method != http.MethodGet && ask.Method != http.MethodPost || !strings.HasPrefix(ask.Base, "https://") {
				t.Errorf("%s: %+v", spec.Name, ask)
			}
		}
	}
}

func TestNothingIsWrittenAtGoogleAds(t *testing.T) {
	reached, away := 0, false
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		reached++
		if away {
			http.Redirect(w, r, "/ads/1/campaigns:mutate", http.StatusFound)

			return
		}
		fmt.Fprint(w, `{}`)
	})
	s := f.session(nil)
	s.Bases = map[string]string{googleAdsAPI: f.URL + "/ads", googleUserinfo: f.URL + "/me", "https://oauth2.googleapis.com/token": f.URL + "/token"}
	s.Lock(googleAds{}.Spec())
	body := map[string]any{"operations": []any{}}
	for _, call := range []*Call{
		{URL: f.URL + "/ads/1/campaigns:mutate", JSON: body}, {URL: f.URL + "/ads/1/googleAds:mutate", JSON: body}, {URL: f.URL + "/ads/1/campaigns:mutate"},
		{URL: f.URL + "/ads/1/googleAds:search", Method: http.MethodDelete}, {URL: f.URL + "/ads/1/googleAds:search", Method: http.MethodPut, JSON: body},
		{URL: f.URL + "/ads/1/googleAds:search/x", JSON: body}, {URL: f.URL + "/ads/1/2/googleAds:search", JSON: body}, {URL: f.URL + "/ads/1%2F2/campaigns:mutate", JSON: body},
		{URL: f.URL + "/ads:listAccessibleCustomers", JSON: body}, {URL: "https://googleads.googleapis.com/v1/customers/1/googleAds:search", JSON: body},
		{URL: f.URL + "/ads/1/googleAds:search", JSON: body, Header: http.Header{"X-HTTP-Method-Override": {"PATCH"}}},
	} {
		if _, err := s.Do(t.Context(), call); !Is(err, Refused) || err.(*Failure).Reason != "writes" {
			t.Errorf("%s %s: %v", call.Method, call.URL, err)
		}
	}
	if reached != 0 {
		t.Errorf("%d requests left", reached)
	}
	for _, call := range []*Call{
		{URL: f.URL + "/ads/1/googleAds:search", JSON: map[string]any{"query": "SELECT 1"}}, {URL: f.URL + "/ads:listAccessibleCustomers"}, {URL: f.URL + "/me"},
		{URL: f.URL + "/token", Form: map[string][]string{"code": {"c"}}},
	} {
		if _, err := s.Do(t.Context(), call); err != nil {
			t.Errorf("%s: %v", call.URL, err)
		}
	}
	// A redirect does not lead out of the list.
	reached, away = 0, true
	if _, err := s.Do(t.Context(), &Call{URL: f.URL + "/ads:listAccessibleCustomers"}); !Is(err, Refused) || reached != 1 {
		t.Error(err, reached)
	}
}
