package connector

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"time"
)

const (
	youtubeAPI     = "https://www.googleapis.com/youtube/v3"
	youtubeReports = "https://youtubeanalytics.googleapis.com/v2/reports"
)

// youtube reads a channel. The numbers of each day come from the reports, and the ones of each
// video from the other API, which has them until now.
type youtube struct{}

func (youtube) Spec() *Spec {
	return &Spec{
		Name: "youtube", Title: "YouTube", Category: Social, Version: "v3",
		Docs: "https://developers.google.com/youtube/analytics/channel_reports",
		Auth: Auth{OAuth: google("https://www.googleapis.com/auth/youtube.readonly", "https://www.googleapis.com/auth/yt-analytics.readonly")},
		// A project has 10,000 requests of lists in a day, for all of its channels.
		Limits: []Limit{{Requests: 60, Per: time.Minute}}, Hours: 6,
	}
}

func (youtube) Check(ctx context.Context, s *Session) (*Identity, error) {
	return googleIdentity(ctx, s)
}

func (youtube) ask(s *Session, path string, query url.Values) *Call {
	return &Call{URL: s.Base(youtubeAPI) + path, Query: query, Sign: s.Bearer}
}

var youtubePages = Paging{Kind: ByCursor, Param: "pageToken", SizeParam: "maxResults", Size: 50, Next: "nextPageToken"}

func (y youtube) Accounts(ctx context.Context, s *Session) ([]Account, error) {
	var accounts []Account
	call := y.ask(s, "/channels", url.Values{"part": {"snippet"}, "mine": {"true"}})
	_, err := s.Each(ctx, call, "items", youtubePages, "", func(_ any, channels []any) (bool, error) {
		for _, channel := range channels {
			// The days of the reports are the ones of the offices of the company.
			accounts = append(accounts, Account{ID: plain(At(channel, "id")), Name: plain(At(channel, "snippet.title")), Timezone: "America/Los_Angeles"})
		}

		return true, nil
	})

	return accounts, err
}

func (youtube) Tables(*Account) ([]Table, error) {
	count := func(name, from string) Column { return Column{Name: name, Type: Integer, From: from} }
	views, watched := count("views", "views"), count("watch_minutes", "estimatedMinutesWatched")
	daily := func(name string, by []Column, numbers ...Column) Table {
		table := Table{
			Name: name, Mode: Window, Date: "date", Key: []string{"date"}, Again: 7, History: 395, Part: 30, Settles: 3,
			Columns: slices.Concat([]Column{{Name: "date", Type: Date, From: "day"}}, by, numbers),
		}
		for _, column := range by {
			table.Key = append(table.Key, column.Name)
		}

		return table
	}

	return []Table{
		daily("days", nil, views, watched, count("likes", "likes"), count("comments", "comments"), count("shares", "shares"),
			count("new_followers", "subscribersGained"), count("lost_followers", "subscribersLost")),
		daily("traffic", []Column{{Name: "source", Type: Text, From: "insightTrafficSourceType"}}, views, watched),
		daily("devices", []Column{{Name: "device", Type: Text, From: "deviceType"}}, views, watched),
		{Name: "followers", Mode: Daily, Date: "date", Key: []string{"date"}, Columns: []Column{
			{Name: "date", Type: Date}, count("followers", "statistics.subscriberCount"), count("posts", "statistics.videoCount"),
		}},
		{Name: "posts", Mode: Whole, Key: []string{"post_id"}, Columns: []Column{
			{Name: "date", Type: Date, From: "snippet.publishedAt"}, {Name: "published_at", Type: Moment, From: "snippet.publishedAt"},
			{Name: "post_id", Type: Text, From: "id"}, {Name: "post", Type: Text, From: "snippet.title"}, {Name: "link", Type: Text},
			count("views", "statistics.viewCount"),
			// Whoever publishes a video may hide them.
			{Name: "likes", Type: Integer, From: "statistics.likeCount", Rare: true}, {Name: "comments", Type: Integer, From: "statistics.commentCount", Rare: true},
		}},
	}, nil
}

func (y youtube) Read(ctx context.Context, s *Session, r *Request, row func([]any) error) (*Next, error) {
	mapper := &Mapper{Columns: r.Columns, Zone: r.Account.Zone()}
	var err error
	switch r.Table.Name {
	case "followers":
		mapper.Fixed = map[string]any{"date": Day(r.Since)}
		var answer any
		if answer, err = s.Ask(ctx, y.ask(s, "/channels", url.Values{"part": {"statistics"}, "id": {r.Account.ID}})); err == nil {
			channels, _ := List(answer, "items")
			err = mapper.each(channels, row)
		}
	case "posts":
		err = y.videos(ctx, s, r, mapper, row)
	default:
		err = y.report(ctx, s, r, mapper, row)
	}

	return &Next{Missing: mapper.Missing()}, err
}

func (y youtube) videos(ctx context.Context, s *Session, r *Request, mapper *Mapper, row func([]any) error) error {
	answer, err := s.Ask(ctx, y.ask(s, "/channels", url.Values{"part": {"contentDetails"}, "id": {r.Account.ID}}))
	if err != nil {
		return err
	}
	uploads := plain(At(answer, "items.0.contentDetails.relatedPlaylists.uploads"))
	if uploads == "" {
		return fail(Missing, "channel")
	}
	call := y.ask(s, "/playlistItems", url.Values{"part": {"contentDetails"}, "playlistId": {uploads}})
	_, err = s.Each(ctx, call, "items", youtubePages, "", func(_ any, items []any) (bool, error) {
		var ids []string
		for _, item := range items {
			ids = append(ids, plain(At(item, "contentDetails.videoId")))
		}
		if len(ids) == 0 {
			return true, nil
		}
		answer, err := s.Ask(ctx, y.ask(s, "/videos", url.Values{"part": {"snippet,statistics"}, "id": {strings.Join(ids, ",")}}))
		if err != nil {
			return false, err
		}
		videos, _ := List(answer, "items")
		for _, video := range videos {
			cells, err := mapper.RowOf(func(c Column) any {
				if c.Name == "link" {
					return "https://www.youtube.com/watch?v=" + url.QueryEscape(plain(At(video, "id")))
				}

				return At(video, c.From)
			})
			if err == nil {
				err = row(cells)
			}
			if err != nil {
				return false, err
			}
		}

		return true, nil
	})

	return err
}

func (youtube) report(ctx context.Context, s *Session, r *Request, mapper *Mapper, row func([]any) error) error {
	var dimensions, metrics []string
	for _, column := range r.Columns {
		if slices.Contains(r.Table.Key, column.Name) {
			dimensions = append(dimensions, column.From)
		} else {
			metrics = append(metrics, column.From)
		}
	}
	ask := func(since time.Time, metrics ...string) (any, error) {
		return s.Ask(ctx, &Call{URL: s.Base(youtubeReports), Sign: s.Bearer, Query: url.Values{
			"ids": {"channel==" + r.Account.ID}, "startDate": {Day(since)}, "endDate": {Day(r.Until.AddDate(0, 0, -1))},
			"dimensions": {strings.Join(dimensions, ",")}, "metrics": {strings.Join(metrics, ",")}, "sort": {"day"},
		}})
	}
	answer, err := ask(r.Since, metrics...)
	if isRejected(err) {
		// One of the numbers may be gone.
		metrics, err = accepted(metrics, func(name string) error {
			_, err := ask(r.Until.AddDate(0, 0, -1), name)

			return err
		}, isRejected)
		if err == nil {
			answer, err = ask(r.Since, metrics...)
		}
	}
	if err != nil {
		return err
	}
	headers, ok := List(answer, "columnHeaders")
	if !ok {
		return fail(Unexpected, "columnHeaders")
	}
	places := map[string]int{}
	for i, header := range headers {
		places[plain(At(header, "name"))] = i
	}
	// It is not there when nothing happened.
	rows, _ := At(answer, "rows").([]any)
	for _, record := range rows {
		values, ok := record.([]any)
		if !ok || len(values) != len(headers) {
			return fail(Unexpected, "rows")
		}
		cells, err := mapper.RowOf(func(c Column) any {
			if i, ok := places[c.From]; ok {
				return values[i]
			}

			return nil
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
