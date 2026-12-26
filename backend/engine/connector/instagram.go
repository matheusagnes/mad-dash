package connector

import (
	"context"
	"net/url"
	"time"
)

// instagram reads a professional profile through the page that it belongs to.
type instagram struct{}

func (instagram) Spec() *Spec {
	return &Spec{
		Name: "instagram", Title: "Instagram", Category: Social, Version: metaVersion,
		Docs:   "https://developers.facebook.com/docs/instagram-platform/instagram-graph-api/reference/ig-user/insights",
		Auth:   Auth{OAuth: meta("instagram_basic", "instagram_manage_insights", "pages_read_engagement", "pages_show_list")},
		Limits: []Limit{{Requests: 60, Per: time.Minute}}, Hours: 6,
	}
}

func (i instagram) Check(ctx context.Context, s *Session) (*Identity, error) {
	return metaIdentity(ctx, s, i.Spec().Auth.OAuth.Scopes)
}

func (instagram) Accounts(ctx context.Context, s *Session) ([]Account, error) {
	var accounts []Account
	call := metaCall(s, "/me/accounts", "", url.Values{"fields": {"instagram_business_account{id,username,name}"}, "limit": {"100"}})
	err := eachOfMeta(ctx, s, call, func(records []any) error {
		for _, page := range records {
			if one := At(page, "instagram_business_account"); one != nil {
				accounts = append(accounts, Account{ID: plain(At(one, "id")), Name: "@" + plain(At(one, "username")), Timezone: metaZone})
			}
		}

		return nil
	})

	return accounts, err
}

func (instagram) Tables(*Account) ([]Table, error) {
	count := func(name, from string) Column { return Column{Name: name, Type: Integer, From: from} }
	text := func(name, from string) Column { return Column{Name: name, Type: Text, From: from} }
	published := []Column{
		{Name: "date", Type: Date, From: "timestamp"}, {Name: "published_at", Type: Moment, From: "timestamp"}, text("post_id", "id"),
		text("post", "caption"), text("link", "permalink"), text("format", "media_product_type"),
	}

	return []Table{{
		// The network does not say the days of what it counts once, so each day is asked for alone.
		Name: "days", Mode: Window, Date: "date", Key: []string{"date"}, Again: 3, History: 90, Part: 15, Settles: 2,
		Columns: []Column{
			{Name: "date", Type: Date}, count("reach", "reach"), count("views", "views"), count("accounts_engaged", "accounts_engaged"),
			count("engagement", "total_interactions"), count("likes", "likes"), count("comments", "comments"), count("saves", "saves"), count("shares", "shares"),
			count("profile_views", "profile_views"), count("link_clicks", "website_clicks"), count("new_followers", "follower_count"),
		},
	}, {
		Name: "followers", Mode: Daily, Date: "date", Key: []string{"date"},
		Columns: []Column{{Name: "date", Type: Date}, count("followers", "followers_count"), count("following", "follows_count"), count("posts", "media_count")},
	}, {
		Name: "posts", Mode: Window, Date: "date", Key: []string{"post_id"}, Again: 30, History: 365, Part: 30,
		Columns: append(published[:len(published):len(published)],
			count("likes", "like_count"), count("comments", "comments_count"), count("views", "views"), count("reach", "reach"),
			count("engagement", "total_interactions"), count("saves", "saved"), count("shares", "shares"), count("new_followers", "follows"),
			count("profile_views", "profile_visits"), Column{Name: "watch_ms", Type: Number, From: "ig_reels_avg_watch_time"},
		),
	}, {
		// The network only has the ones of the last day.
		Name: "stories", Mode: Changed, Keeps: true, Key: []string{"post_id"},
		Columns: append(published[:len(published):len(published)],
			count("views", "views"), count("reach", "reach"), count("engagement", "total_interactions"), count("shares", "shares"), count("replies", "replies"),
			count("new_followers", "follows"), count("profile_views", "profile_visits"), count("taps", "navigation"),
		),
	}}, nil
}

const mediaFields = "id,caption,media_product_type,permalink,timestamp"

func (i instagram) Read(ctx context.Context, s *Session, r *Request, row func([]any) error) (*Next, error) {
	mapper := &Mapper{Columns: r.Columns, Zone: r.Account.Zone()}
	asked := &metrics{s: s, gone: map[string]bool{}}
	var err error
	switch r.Table.Name {
	case "days":
		err = i.days(ctx, asked, r, mapper, row)
	case "followers":
		var profile any
		profile, err = s.Ask(ctx, metaCall(s, "/"+r.Account.ID, "", url.Values{"fields": {"followers_count,follows_count,media_count"}}))
		if err == nil {
			mapper.Fixed = map[string]any{"date": Day(r.Since)}
			err = mapper.each([]any{profile}, row)
		}
	case "posts":
		call := metaCall(s, "/"+r.Account.ID+"/media", "", url.Values{
			"fields": {mediaFields + ",like_count,comments_count"}, "limit": {"100"}, "since": {startOf(r.Since, r)}, "until": {startOf(r.Until, r)},
		})
		err = eachOfMeta(ctx, s, call, func(posts []any) error { return postsOf(ctx, asked, posts, mapper, r, metricsOfPost, row) })
	case "stories":
		call := metaCall(s, "/"+r.Account.ID+"/stories", "", url.Values{"fields": {mediaFields}, "limit": {"100"}})
		err = eachOfMeta(ctx, s, call, func(posts []any) error { return postsOf(ctx, asked, posts, mapper, r, metricsOfPost, row) })
	}

	return &Next{Missing: mapper.Missing()}, err
}

// metricsOfPost are the ones of its kind: asking for one of another kind is refused.
func metricsOfPost(post any) []string {
	switch plain(At(post, "media_product_type")) {
	case "REELS":
		return []string{"views", "reach", "total_interactions", "saved", "shares", "ig_reels_avg_watch_time"}
	case "STORY":
		return []string{"views", "reach", "total_interactions", "shares", "replies", "follows", "profile_visits", "navigation"}
	}

	return []string{"views", "reach", "total_interactions", "saved", "shares", "follows", "profile_visits"}
}

// recent is how far back the network says who began to follow.
const recent = 30

func (instagram) days(ctx context.Context, asked *metrics, r *Request, mapper *Mapper, row func([]any) error) error {
	var names []string
	for _, column := range r.Columns {
		if column.From != "" && column.From != "follower_count" {
			names = append(names, column.From)
		}
	}
	followed := map[string]any{}
	oldest := time.Date(r.Now.Year(), r.Now.Month(), r.Now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, 1-recent)
	if r.Until.After(oldest) {
		since := r.Since
		if since.Before(oldest) {
			since = oldest
		}
		found, err := asked.of(ctx, r.Account.ID, []string{"follower_count"}, url.Values{"period": {"day"}, "since": {startOf(since, r)}, "until": {startOf(r.Until, r)}})
		if err != nil && !invalidOfMeta(err) {
			return err
		}
		for _, metric := range found {
			values, _ := List(metric, "values")
			for _, value := range values {
				followed[metaDay(At(value, "end_time"))] = At(value, "value")
			}
		}
	}
	for at := r.Since; at.Before(r.Until); at = at.AddDate(0, 0, 1) {
		found, err := asked.of(ctx, r.Account.ID, names, url.Values{
			"period": {"day"}, "metric_type": {"total_value"}, "since": {startOf(at, r)}, "until": {startOf(at.AddDate(0, 0, 1), r)},
		})
		if err != nil {
			return err
		}
		numbers := map[string]any{"follower_count": followed[Day(at)]}
		for _, metric := range found {
			numbers[plain(At(metric, "name"))] = At(metric, "total_value.value")
		}
		cells, err := mapper.RowOf(func(c Column) any {
			if c.Name == "date" {
				return Day(at)
			}

			return numbers[c.From]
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
