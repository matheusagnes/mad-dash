package connector

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const organizationURN = "urn:li:organization:"

// linkedinPages reads the pages that the person administers. Its API asks for an app that has no
// other product, so the one of the ads does not do.
var linkedinPages = &lister{
	spec: Spec{
		Name: "linkedin_pages", Title: "LinkedIn", Category: Social, Version: linkedinVersion, Ends: "2027-11-15",
		Docs: "https://learn.microsoft.com/en-us/linkedin/marketing/community-management/organizations/share-statistics",
		// The numbers of a page have no permission of their own.
		Auth: pagesLogin(), Limits: []Limit{{Requests: 60, Per: time.Minute}}, Hours: 6,
	},
	who: func(ctx context.Context, s *Session) (*Identity, error) {
		pages, err := linkedinOrganizations(ctx, s)
		if err != nil {
			return nil, err
		}
		if len(pages) == 0 {
			return nil, fail(Missing, "accounts")
		}

		return &Identity{Name: pages[0].Name}, nil
	},
	accounts: linkedinOrganizations,
	feeds: []feed{{
		Table: Table{Name: "days", Mode: Window, Date: "date", Key: []string{"date"}, Again: 7, History: 360, Part: 30, Settles: 2, Columns: []Column{
			{Name: "date", Type: Date}, {Name: "impressions", Type: Integer, From: "totalShareStatistics.impressionCount"},
			{Name: "reach", Type: Integer, From: "totalShareStatistics.uniqueImpressionsCount"}, {Name: "clicks", Type: Integer, From: "totalShareStatistics.clickCount"},
			{Name: "likes", Type: Integer, From: "totalShareStatistics.likeCount"}, {Name: "comments", Type: Integer, From: "totalShareStatistics.commentCount"},
			{Name: "shares", Type: Integer, From: "totalShareStatistics.shareCount"},
		}},
		calls: linkedinStatistics("organizationalEntityShareStatistics"), records: "elements", paging: Paging{Kind: OnePage}, made: values{"date": linkedinStart},
	}, {
		Table: Table{Name: "new_followers_by_day", Mode: Window, Date: "date", Key: []string{"date"}, Again: 7, History: 360, Part: 30, Settles: 2, Columns: []Column{
			{Name: "date", Type: Date}, {Name: "organic_followers", Type: Integer, From: "followerGains.organicFollowerGain"},
			{Name: "paid_followers", Type: Integer, From: "followerGains.paidFollowerGain"},
		}},
		calls: linkedinStatistics("organizationalEntityFollowerStatistics"), records: "elements", paging: Paging{Kind: OnePage}, made: values{"date": linkedinStart},
	}, {
		Table: Table{Name: "followers", Mode: Daily, Date: "date", Key: []string{"date"}, Columns: []Column{
			{Name: "date", Type: Date}, {Name: "followers", Type: Integer, From: "firstDegreeSize"},
		}},
		calls: func(s *Session, r *Request) []*Call {
			return []*Call{linkedinCall(s, "/networkSizes/"+organizationURN+url.PathEscape(r.Account.ID), "edgeType=COMPANY_FOLLOWED_BY_MEMBER")}
		},
		paging: Paging{Kind: OnePage},
	}},
}

func pagesLogin() Auth {
	login := atLinkedin("rw_organization_admin")
	login.App, login.WritesToo = "linkedin_pages", true
	auth := Auth{OAuth: login}
	for _, path := range []string{
		"/organizationAcls", "/organizations", "/organizationalEntityShareStatistics", "/organizationalEntityFollowerStatistics", "/networkSizes/" + organizationURN + "*",
	} {
		auth.Asks = append(auth.Asks, Ask{http.MethodGet, linkedinAPI, path})
	}

	return auth
}

func linkedinOrganizations(ctx context.Context, s *Session) ([]Account, error) {
	const size = 50
	var ids []string
	for start := 0; ; start += size {
		answer, err := s.Ask(ctx, linkedinCall(s, "/organizationAcls", fmt.Sprintf("q=roleAssignee&role=ADMINISTRATOR&state=APPROVED&count=%d&start=%d", size, start)))
		if err != nil {
			return nil, err
		}
		found, ok := List(answer, "elements")
		if !ok {
			return nil, fail(Unexpected, "records")
		}
		for _, one := range found {
			// The documentation has both names, and the brands are not pages of their own here.
			for _, name := range []string{"organization", "organizationTarget"} {
				if id, is := strings.CutPrefix(plain(At(one, name)), organizationURN); is {
					ids = append(ids, id)

					break
				}
			}
		}
		if len(found) < size {
			break
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	answer, err := s.Ask(ctx, linkedinCall(s, "/organizations", "ids=List("+strings.Join(ids, ",")+")"))
	if err != nil {
		return nil, err
	}
	accounts := make([]Account, len(ids))
	for i, id := range ids {
		accounts[i] = Account{ID: id, Name: plain(At(answer, "results."+id+".localizedName")), Timezone: "UTC"}
	}

	return accounts, nil
}

func linkedinStatistics(of string) func(*Session, *Request) []*Call {
	return func(s *Session, r *Request) []*Call {
		return []*Call{linkedinCall(s, "/"+of, fmt.Sprintf(
			"q=organizationalEntity&organizationalEntity=%s&timeIntervals=(timeRange:(start:%d,end:%d),timeGranularityType:DAY)",
			url.QueryEscape(organizationURN+r.Account.ID), utcDay(r.Since).UnixMilli(), utcDay(r.Until).UnixMilli(),
		))}
	}
}

// utcDay is when the same date begins in UTC, whose days are the ones of the statistics.
func utcDay(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
}

func linkedinStart(record, _ any) any {
	if at, ok := At(record, "timeRange.start").(int64); ok {
		return Day(time.UnixMilli(at).UTC())
	}

	return nil
}
