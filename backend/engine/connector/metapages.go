package connector

import (
	"context"
	"net/url"
	"strconv"
	"time"
)

// facebookPages reads what a page publishes, and what became of it.
type facebookPages struct{}

func (facebookPages) Spec() *Spec {
	return &Spec{
		Name: "facebook_pages", Title: "Facebook", Category: Social, Version: metaVersion,
		Docs:   "https://developers.facebook.com/docs/graph-api/reference/insights/",
		Auth:   Auth{OAuth: meta("pages_show_list", "pages_read_engagement", "read_insights")},
		Limits: []Limit{{Requests: 60, Per: time.Minute}}, Hours: 6,
	}
}

func (p facebookPages) Check(ctx context.Context, s *Session) (*Identity, error) {
	return metaIdentity(ctx, s, p.Spec().Auth.OAuth.Scopes)
}

func (facebookPages) Accounts(ctx context.Context, s *Session) ([]Account, error) {
	var accounts []Account
	err := eachOfMeta(ctx, s, metaCall(s, "/me/accounts", "", url.Values{"fields": {"id,name"}, "limit": {"100"}}), func(records []any) error {
		for _, one := range records {
			accounts = append(accounts, Account{ID: plain(At(one, "id")), Name: plain(At(one, "name")), Timezone: metaZone})
		}

		return nil
	})

	return accounts, err
}

func (facebookPages) Tables(*Account) ([]Table, error) {
	count := func(name, from string) Column { return Column{Name: name, Type: Integer, From: from} }

	return []Table{{
		Name: "days", Mode: Window, Date: "date", Key: []string{"date"}, Again: 4, History: 365, Part: 30, Settles: 2,
		Columns: []Column{
			{Name: "date", Type: Date}, count("new_followers", "page_daily_follows_unique"), count("views", "page_media_view"),
			count("reach", "page_total_media_view_unique"), count("engagement", "page_post_engagements"), count("video_views", "page_video_views"),
			count("reactions", "page_actions_post_reactions_total"), count("profile_views", "page_views_total"),
		},
	}, {
		Name: "followers", Mode: Daily, Date: "date", Key: []string{"date"},
		Columns: []Column{{Name: "date", Type: Date}, count("followers", "followers_count"), count("page_likes", "fan_count")},
	}, {
		Name: "posts", Mode: Window, Date: "date", Key: []string{"post_id"}, Again: 30, History: 365, Part: 30,
		Columns: []Column{
			{Name: "date", Type: Date, From: "created_time"}, {Name: "published_at", Type: Moment, From: "created_time"}, {Name: "post_id", Type: Text, From: "id"},
			{Name: "post", Type: Text, From: "message"}, {Name: "link", Type: Text, From: "permalink_url"}, {Name: "format", Type: Text, From: "status_type"},
			count("views", "post_media_view"), count("reach", "post_total_media_view_unique"), count("clicks", "post_clicks"),
			count("reactions", "post_reactions_by_type_total"), count("shares", "shares.count"),
		},
	}}, nil
}

func (p facebookPages) Read(ctx context.Context, s *Session, r *Request, row func([]any) error) (*Next, error) {
	// A page is read with a token of its own, which is never kept.
	page, err := s.Ask(ctx, metaCall(s, "/"+r.Account.ID, "", url.Values{"fields": {"access_token,followers_count,fan_count"}}))
	if err != nil {
		return nil, err
	}
	token := plain(At(page, "access_token"))
	if token == "" {
		return nil, fail(Forbidden, "access_token")
	}
	mapper := &Mapper{Columns: r.Columns, Zone: r.Account.Zone()}
	asked := &metrics{s: s, token: token, gone: map[string]bool{}}
	switch r.Table.Name {
	case "followers":
		mapper.Fixed = map[string]any{"date": Day(r.Since)}
		err = mapper.each([]any{page}, row)
	case "days":
		err = p.days(ctx, asked, r, mapper, row)
	case "posts":
		call := metaCall(s, "/"+r.Account.ID+"/published_posts", token, url.Values{
			"fields": {"id,created_time,message,permalink_url,status_type,shares"}, "limit": {"100"}, "since": {startOf(r.Since, r)}, "until": {startOf(r.Until, r)},
		})
		err = eachOfMeta(ctx, s, call, func(posts []any) error {
			return postsOf(ctx, asked, posts, mapper, r, func(any) []string {
				return []string{"post_media_view", "post_total_media_view_unique", "post_clicks", "post_reactions_by_type_total"}
			}, row)
		})
	}

	return &Next{Missing: mapper.Missing()}, err
}

// startOf is the moment when a day begins for the account.
func startOf(day time.Time, r *Request) string {
	return strconv.FormatInt(time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, r.Account.Zone()).Unix(), 10)
}

func (facebookPages) days(ctx context.Context, asked *metrics, r *Request, mapper *Mapper, row func([]any) error) error {
	var names []string
	for _, column := range r.Columns {
		if column.From != "" {
			names = append(names, column.From)
		}
	}
	found, err := asked.of(ctx, r.Account.ID, names, url.Values{"period": {"day"}, "since": {startOf(r.Since, r)}, "until": {startOf(r.Until, r)}})
	if err != nil {
		return err
	}

	return byDay(found, r, mapper, row)
}

// byDay turns a list of metrics, each with its days, into a row for each day.
func byDay(found []any, r *Request, mapper *Mapper, row func([]any) error) error {
	days := map[string]map[string]any{}
	for _, metric := range found {
		values, _ := List(metric, "values")
		for _, value := range values {
			day := metaDay(At(value, "end_time"))
			if days[day] == nil {
				days[day] = map[string]any{}
			}
			days[day][plain(At(metric, "name"))] = amount(At(value, "value"))
		}
	}
	for at := r.Since; at.Before(r.Until); at = at.AddDate(0, 0, 1) {
		day := Day(at)
		if days[day] == nil {
			continue // it has less than what the network needs to say anything
		}
		cells, err := mapper.RowOf(func(c Column) any {
			if c.Name == "date" {
				return day
			}

			return days[day][c.From]
		})
		if err == nil {
			err = row(cells)
		}
		if err != nil {
			return err
		}
	}

	return nil
}

// postsOf gives a row for each post, with its numbers until now.
func postsOf(ctx context.Context, asked *metrics, posts []any, mapper *Mapper, r *Request, names func(post any) []string, row func([]any) error) error {
	for _, post := range posts {
		found, err := asked.of(ctx, plain(At(post, "id")), names(post), url.Values{})
		if err != nil && !invalidOfMeta(err) && !tooFew(err, r) {
			return err
		}
		numbers := map[string]any{}
		for _, metric := range found {
			value := At(metric, "values.0.value")
			if value == nil {
				value = At(metric, "total_value.value")
			}
			numbers[plain(At(metric, "name"))] = amount(value)
		}
		cells, err := mapper.RowOf(func(c Column) any {
			if value, ok := numbers[c.From]; ok {
				return value
			}
			if c.From == "" {
				return At(post, c.Name)
			}

			return At(post, c.From)
		})
		if err != nil {
			return err
		}
		if day, _ := cells[0].(string); r.Table.Mode == Window && (day < Day(r.Since) || day >= Day(r.Until)) {
			continue // of the edge, which the days beside it have
		}
		if err := row(cells); err != nil {
			return err
		}
	}

	return nil
}

// tooFew is what the network says of a story that less than five people saw.
func tooFew(err error, r *Request) bool {
	failure, ok := err.(*Failure)

	return ok && failure.Code == Forbidden && failure.Reason == "10" && r.Table.Name == "stories"
}
