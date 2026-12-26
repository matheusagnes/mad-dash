package connector

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	ahrefsAPI  = "https://api.ahrefs.com/v3"
	keywordAPI = "https://app.keyword.com/api/v2"
)

func ahrefsCall(s *Session, path string, query url.Values) *Call {
	return &Call{URL: s.Base(ahrefsAPI) + path, Query: query, Sign: bearer(s.Fields["token"])}
}

// rankings has the position of each word on a day. Ranked counts the ones that were found, so that
// the average is of these.
func rankings(name string, columns ...Column) Table {
	return Table{Name: name, Mode: Daily, Date: "date", Key: []string{"date", "keyword_id"}, Columns: append([]Column{
		{Name: "date", Type: Date}, {Name: "keyword_id", Type: Text}, {Name: "keyword", Type: Text}, {Name: "language", Type: Text},
	}, columns...)}
}

// ahrefs reads the projects of an account. Each request about a site is paid for with the units of
// the plan, so the history is short.
var ahrefs = &lister{
	spec: Spec{
		Name: "ahrefs", Title: "Ahrefs", Category: Analytics, Version: "v3", Docs: "https://docs.ahrefs.com/reference/site-explorer.json",
		Auth: Auth{Fields: typed("token!")}, Limits: []Limit{{Requests: 60, Per: time.Minute}}, Hours: 24,
	},
	who: func(ctx context.Context, s *Session) (*Identity, error) {
		if _, err := s.Ask(ctx, ahrefsCall(s, "/management/projects", nil)); err != nil {
			return nil, err
		}

		return &Identity{Name: "Ahrefs"}, nil
	},
	accounts: func(ctx context.Context, s *Session) ([]Account, error) {
		answer, err := s.Ask(ctx, ahrefsCall(s, "/management/projects", nil))
		if err != nil {
			return nil, err
		}
		projects, ok := List(answer, "projects")
		if !ok {
			return nil, fail(Unexpected, "records")
		}
		accounts := make([]Account, len(projects))
		for i, project := range projects {
			accounts[i] = Account{ID: plain(At(project, "project_id")), Name: plain(At(project, "project_name"))}
		}

		return accounts, nil
	},
	feeds: []feed{
		ahrefsHistory("search_traffic", "/site-explorer/metrics-history", "metrics", Column{Name: "organic_visits", Type: Integer, From: "org_traffic"}, Column{Name: "paid_visits", Type: Integer, From: "paid_traffic"}),
		ahrefsHistory("referring_sites", "/site-explorer/refdomains-history", "refdomains", Column{Name: "domains", Type: Integer, From: "refdomains"}),
		ahrefsHistory("authority", "/site-explorer/domain-rating-history", "domain_ratings", Column{Name: "domain_rating", Type: Number}),
		ahrefsKeywords("keywords", "desktop"), ahrefsKeywords("mobile_keywords", "mobile"),
	},
}

// ahrefsHistory is one number of the site of a project, by day.
func ahrefsHistory(name, path, records string, numbers ...Column) feed {
	return feed{
		Table: Table{
			Name: name, Mode: Window, Date: "date", Key: []string{"date"}, Again: 3, History: 180, Part: 60, Settles: 1,
			Columns: append([]Column{{Name: "date", Type: Date}}, numbers...),
		},
		calls: func(s *Session, r *Request) []*Call {
			return []*Call{ahrefsCall(s, path, url.Values{
				"project_id": {r.Account.ID}, "date_from": {Day(r.Since)}, "date_to": {Day(r.Until.AddDate(0, 0, -1))}, "history_grouping": {"daily"},
			})}
		},
		records: records,
		// The reports are about a site, and not about a project.
		complete: func(ctx context.Context, s *Session, call *Call) error {
			answer, err := s.Ask(ctx, ahrefsCall(s, "/management/projects", url.Values{"project_id": {call.Query.Get("project_id")}}))
			if err != nil {
				return err
			}
			site := plain(At(answer, "projects.0.url"))
			if site == "" {
				return fail(Missing, "project")
			}
			call.Query.Del("project_id")
			call.Query.Set("target", site)
			if name == "authority" {
				return nil // it is of the whole domain
			}
			for _, scope := range []string{"mode", "protocol"} {
				if value := plain(At(answer, "projects.0."+scope)); value != "" {
					call.Query.Set(scope, value)
				}
			}

			return nil
		},
	}
}

func ahrefsKeywords(name, device string) feed {
	return feed{
		Table: rankings(name,
			Column{Name: "location", Type: Text}, Column{Name: "ranked", Type: Integer}, Column{Name: "rank", Type: Integer, From: "position"},
			Column{Name: "search_volume", Type: Integer, From: "volume"}, Column{Name: "page", Type: Text, From: "url"},
		),
		calls: func(s *Session, r *Request) []*Call {
			return []*Call{ahrefsCall(s, "/rank-tracker/overview", url.Values{
				"project_id": {r.Account.ID}, "date": {Day(r.Since)}, "device": {device}, "limit": {"100000"},
				"select": {"keyword,country,location,language,position,volume,url"},
			})}
		},
		records: "overviews",
		made: values{
			"keyword_id": func(record, _ any) any {
				return strings.Join([]string{plain(At(record, "keyword")), plain(At(record, "location")), plain(At(record, "language"))}, " / ")
			},
			"ranked": func(record, _ any) any { return found(At(record, "position")) },
		},
	}
}

// found counts a word that has a position. The services say 0, or nothing, for the others.
func found(position any) any {
	if n, _ := Cast(position, Integer, time.UTC); n != nil && n != int64(0) {
		return int64(1)
	}

	return int64(0)
}

func keywordCall(s *Session, path string) *Call {
	return &Call{URL: s.Base(keywordAPI) + path, Query: url.Values{}, Sign: func(r *http.Request) {
		r.Header.Set("Authorization", strings.TrimSpace(s.Fields["token"]))
	}}
}

// keywordProjects are named, and not numbered, in the addresses of the service.
func keywordProjects(ctx context.Context, s *Session) ([]Account, error) {
	answer, err := s.Ask(ctx, keywordCall(s, "/groups/active"))
	if err != nil {
		return nil, err
	}
	projects, ok := List(answer, "data")
	if !ok {
		return nil, fail(Unexpected, "records")
	}
	accounts := make([]Account, len(projects))
	for i, project := range projects {
		accounts[i] = Account{ID: plain(At(project, "id")), Name: plain(At(project, "attributes.name"))}
	}

	return accounts, nil
}

var keywordCom = &lister{
	spec: Spec{
		Name: "keyword_com", Title: "Keyword.com", Category: Analytics, Version: "v2", Docs: "https://docs.keyword.com/serp/llms.txt",
		Auth: Auth{Fields: typed("token!")}, Limits: []Limit{{Requests: 60, Per: time.Minute}}, Hours: 24,
	},
	who: func(ctx context.Context, s *Session) (*Identity, error) {
		if _, err := keywordProjects(ctx, s); err != nil {
			return nil, err
		}

		return &Identity{Name: "Keyword.com"}, nil
	},
	accounts: keywordProjects,
	feeds: []feed{{
		Table: rankings("keywords",
			Column{Name: "location", Type: Text, From: "attributes.region"}, Column{Name: "ranked", Type: Integer}, Column{Name: "rank", Type: Integer},
			Column{Name: "search_volume", Type: Integer, From: "attributes.ms"}, Column{Name: "page", Type: Text, From: "attributes.rankingurl"},
		),
		calls: func(s *Session, r *Request) []*Call {
			return []*Call{keywordCall(s, "/groups/"+url.PathEscape(r.Account.ID)+"/keywords/")}
		},
		records: "data", paging: Paging{Kind: ByPage, Param: "page", SizeParam: "per_page", Size: 250, First: 1, Total: "meta.pagination.total_pages"},
		made: values{
			"keyword_id": func(record, _ any) any { return At(record, "id") }, "keyword": func(record, _ any) any { return At(record, "attributes.kw") },
			"language": func(record, _ any) any { return At(record, "attributes.language") },
			"ranked":   func(record, _ any) any { return found(At(record, "attributes.grank_int")) },
			"rank": func(record, _ any) any {
				if found(At(record, "attributes.grank_int")) == int64(0) {
					return nil
				}

				return At(record, "attributes.grank_int")
			},
		},
	}},
}
