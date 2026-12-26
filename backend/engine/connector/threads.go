package connector

import (
	"context"
	"net/url"
	"time"
)

const (
	threadsHost  = "https://graph.threads.com"
	threadsAPI   = threadsHost + "/v1.0"
	threadsToken = threadsHost + "/oauth/access_token"
	// The network knows nothing of the days before.
	threadsBegan = "2024-06-01"
)

// threads reads a profile. It is of Meta, with an app and a login of its own.
type threads struct{}

func (threads) Spec() *Spec {
	return &Spec{
		Name: "threads", Title: "Threads", Category: Social, Version: "v1.0", Docs: "https://developers.facebook.com/docs/threads/insights",
		Auth: Auth{OAuth: &OAuth{
			App: "threads", Authorize: "https://threads.com/oauth/authorize", Token: threadsToken,
			Scopes: []string{"threads_basic", "threads_manage_insights"}, Separator: ",",
			// The token of the login ends in one hour. The secret goes in the address, because the
			// documentation has no other way: no error and no log of ours has an address.
			Longer: func(ctx context.Context, s *Session, app *App, token string, now time.Time) (*Tokens, error) {
				return threadsTrade(ctx, s, "/access_token", url.Values{"grant_type": {"th_exchange_token"}, "client_secret": {app.ClientSecret}, "access_token": {token}}, now)
			},
			Again: func(ctx context.Context, s *Session, _ *App, token string, now time.Time) (*Tokens, error) {
				return threadsTrade(ctx, s, "/refresh_access_token", url.Values{"grant_type": {"th_refresh_token"}, "access_token": {token}}, now)
			},
		}},
		Limits: []Limit{{Requests: 60, Per: time.Minute}}, Hours: 6,
	}
}

func threadsTrade(ctx context.Context, s *Session, path string, query url.Values, now time.Time) (*Tokens, error) {
	plainly := *s
	plainly.Renew, plainly.Wait = nil, nil
	answer, err := plainly.Ask(ctx, &Call{URL: s.Base(threadsHost) + path, Query: query, Judge: judgeMeta})
	if err != nil {
		return nil, err
	}

	return TokensFrom(answer, 0, now)
}

func threadsCall(s *Session, path string, query url.Values) *Call {
	return &Call{URL: s.Base(threadsAPI) + path, Query: query, Judge: judgeMeta, Sign: s.Bearer}
}

func (threads) profile(ctx context.Context, s *Session) (*Identity, error) {
	me, err := s.Ask(ctx, threadsCall(s, "/me", url.Values{"fields": {"id,username"}}))
	if err != nil {
		return nil, err
	}

	return &Identity{ID: plain(At(me, "id")), Name: "@" + plain(At(me, "username"))}, nil
}

func (t threads) Check(ctx context.Context, s *Session) (*Identity, error) { return t.profile(ctx, s) }

func (t threads) Accounts(ctx context.Context, s *Session) ([]Account, error) {
	me, err := t.profile(ctx, s)
	if err != nil {
		return nil, err
	}

	return []Account{{ID: me.ID, Name: me.Name, Timezone: metaZone}}, nil
}

func (threads) Tables(*Account) ([]Table, error) {
	count := func(name, from string) Column { return Column{Name: name, Type: Integer, From: from} }
	numbers := []Column{count("views", "views"), count("likes", "likes"), count("replies", "replies"), count("reposts", "reposts"), count("quotes", "quotes")}

	return []Table{{
		// Only the views come with their days. The others are asked for one day at a time.
		Name: "days", Mode: Window, Date: "date", Key: []string{"date"}, Again: 3, History: 90, Part: 15, Settles: 2,
		Columns: append(append([]Column{{Name: "date", Type: Date}}, numbers...), count("link_clicks", "clicks")),
	}, {
		Name: "followers", Mode: Daily, Date: "date", Key: []string{"date"},
		Columns: []Column{{Name: "date", Type: Date}, count("followers", "followers_count")},
	}, {
		Name: "posts", Mode: Window, Date: "date", Key: []string{"post_id"}, Again: 30, History: 365, Part: 30,
		Columns: append(append([]Column{
			{Name: "date", Type: Date, From: "timestamp"}, {Name: "published_at", Type: Moment, From: "timestamp"}, {Name: "post_id", Type: Text, From: "id"},
			{Name: "post", Type: Text, From: "text"}, {Name: "link", Type: Text, From: "permalink"}, {Name: "format", Type: Text, From: "media_type"},
		}, numbers...), count("shares", "shares")),
	}}, nil
}

func (t threads) Read(ctx context.Context, s *Session, r *Request, row func([]any) error) (*Next, error) {
	mapper := &Mapper{Columns: r.Columns, Zone: r.Account.Zone()}
	ofProfile := &metrics{s: s, gone: map[string]bool{}, at: func(_ string, query url.Values) *Call { return threadsCall(s, "/me/threads_insights", query) }}
	var err error
	switch r.Table.Name {
	case "followers":
		var found []any
		if found, err = ofProfile.of(ctx, r.Account.ID, []string{"followers_count"}, url.Values{}); err == nil {
			mapper.Fixed = map[string]any{"date": Day(r.Since)}
			err = t.row(found, mapper, row)
		}
	case "days":
		err = t.days(ctx, ofProfile, r, mapper, row)
	case "posts":
		ofPost := &metrics{s: s, gone: map[string]bool{}, at: func(id string, query url.Values) *Call { return threadsCall(s, "/"+id+"/insights", query) }}
		call := threadsCall(s, "/me/threads", url.Values{
			"fields": {"id,media_type,permalink,text,timestamp"}, "limit": {"100"}, "since": {startOf(r.Since, r)}, "until": {startOf(r.Until, r)},
		})
		err = eachOfMeta(ctx, s, call, func(posts []any) error {
			return postsOf(ctx, ofPost, posts, mapper, r, func(any) []string { return []string{"views", "likes", "replies", "reposts", "quotes", "shares"} }, row)
		})
	}

	return &Next{Missing: mapper.Missing()}, err
}

func (t threads) days(ctx context.Context, asked *metrics, r *Request, mapper *Mapper, row func([]any) error) error {
	var names []string
	for _, column := range r.Columns {
		if column.From != "" {
			names = append(names, column.From)
		}
	}
	for at := r.Since; at.Before(r.Until); at = at.AddDate(0, 0, 1) {
		if Day(at) < threadsBegan {
			continue
		}
		found, err := asked.of(ctx, r.Account.ID, names, url.Values{"since": {startOf(at, r)}, "until": {startOf(at.AddDate(0, 0, 1), r)}})
		if err != nil {
			return err
		}
		mapper.Fixed = map[string]any{"date": Day(at)}
		if err := t.row(found, mapper, row); err != nil {
			return err
		}
	}

	return nil
}

// row puts the numbers in one row. They come in three ways: a total, one for each day and one for
// each link.
func (threads) row(found []any, mapper *Mapper, row func([]any) error) error {
	numbers := map[string]any{}
	for _, metric := range found {
		name := plain(At(metric, "name"))
		if total := At(metric, "total_value.value"); total != nil {
			numbers[name] = total

			continue
		}
		for _, parts := range []string{"values", "link_total_values"} {
			list, ok := At(metric, parts).([]any)
			if !ok {
				continue
			}
			sum := 0.0
			for _, part := range list {
				if n, ok := Cast(At(part, "value"), Number, time.UTC); ok && n != nil {
					sum += n.(float64)
				}
			}
			numbers[name] = sum
		}
	}
	cells, err := mapper.RowOf(func(c Column) any { return numbers[c.From] })
	if err != nil {
		return err
	}

	return row(cells)
}
