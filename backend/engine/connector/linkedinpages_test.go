package connector

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestLinkedInPages(t *testing.T) {
	first := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC).UnixMilli()
	f := withToken(t, func(w http.ResponseWriter, r *http.Request) {
		if intervals := fmt.Sprintf("timeIntervals=(timeRange:(start:%d,end:%d),timeGranularityType:DAY)", first, first+6*24*3600*1000); strings.Contains(r.URL.Path, "Statistics") && !strings.Contains(r.URL.RawQuery, intervals) {
			t.Error(r.URL.RawQuery)
		}
		switch r.URL.Path {
		case "/organizationAcls":
			fmt.Fprint(w, `{"elements": [{"role": "ADMINISTRATOR", "organizationTarget": "urn:li:organization:24"}, {"role": "ADMINISTRATOR", "organization": "urn:li:organizationBrand:9"}]}`)
		case "/organizations":
			fmt.Fprint(w, `{"results": {"24": {"localizedName": "Loja"}}}`)
		case "/organizationalEntityShareStatistics":
			fmt.Fprintf(w, `{"elements": [{"timeRange": {"start": %d, "end": %d}, "totalShareStatistics": {"impressionCount": 90, "uniqueImpressionsCount": 50, "clickCount": 4, "likeCount": -1, "commentCount": 2, "shareCount": 0}}]}`, first, first+86400000)
		case "/organizationalEntityFollowerStatistics":
			fmt.Fprintf(w, `{"elements": [{"timeRange": {"start": %d, "end": %d}, "followerGains": {"organicFollowerGain": 7, "paidFollowerGain": 0}}]}`, first, first+86400000)
		case "/networkSizes/urn:li:organization:24":
			fmt.Fprint(w, `{"firstDegreeSize": 2191}`)
		default:
			t.Error(r.URL)
		}
	})
	s := f.of(linkedinAPI)
	accounts, err := linkedinPages.Accounts(t.Context(), s)
	if err != nil || len(accounts) != 1 || accounts[0].ID != "24" || accounts[0].Name != "Loja" {
		t.Fatal(accounts, err)
	}
	rows, _, err := readTable(t, linkedinPages, s, &accounts[0], "days", "date", "impressions", "reach", "likes")
	equal(t, rows, err, "2026-01-05 90 50 -1")
	rows, _, err = readTable(t, linkedinPages, s, &accounts[0], "new_followers_by_day", "date", "organic_followers")
	equal(t, rows, err, "2026-01-05 7")
	rows, _, err = readTable(t, linkedinPages, s, &accounts[0], "followers", "date", "followers")
	equal(t, rows, err, "2026-01-05 2191")
}
