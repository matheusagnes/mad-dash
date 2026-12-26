package connector

import (
	"context"
	"net/url"
	"time"

	"app/engine/ordered"
)

const tiktokAPI = "https://open.tiktokapis.com/v2"

// tiktok reads the videos of a profile. The network says how each one is until now, and nothing of
// each day.
var tiktok = &lister{
	spec: Spec{
		Name: "tiktok", Title: "TikTok", Category: Social, Version: "v2", Docs: "https://developers.tiktok.com/doc/tiktok-api-v2-video-list",
		Auth: Auth{OAuth: &OAuth{
			App: "tiktok", Authorize: "https://www.tiktok.com/v2/auth/authorize/", Token: tiktokAPI + "/oauth/token/", ClientName: "client_key",
			Scopes: []string{"user.info.basic", "user.info.profile", "user.info.stats", "video.list"}, Separator: ",",
		}},
		Limits: []Limit{{Requests: 60, Per: time.Minute}}, Hours: 6,
	},
	who: func(ctx context.Context, s *Session) (*Identity, error) {
		me, err := s.Ask(ctx, tiktokUser(s, "open_id,display_name"))
		if err != nil {
			return nil, err
		}

		return &Identity{ID: plain(At(me, "data.user.open_id")), Name: plain(At(me, "data.user.display_name"))}, nil
	},
	accounts: func(ctx context.Context, s *Session) ([]Account, error) {
		me, err := s.Ask(ctx, tiktokUser(s, "open_id,display_name,username"))
		if err != nil {
			return nil, err
		}

		return []Account{{ID: plain(At(me, "data.user.open_id")), Name: "@" + plain(At(me, "data.user.username"))}}, nil
	},
	feeds: []feed{{
		Table: Table{Name: "followers", Mode: Daily, Date: "date", Key: []string{"date"}, Columns: []Column{
			{Name: "date", Type: Date}, {Name: "followers", Type: Integer, From: "follower_count"}, {Name: "following", Type: Integer, From: "following_count"},
			{Name: "posts", Type: Integer, From: "video_count"}, {Name: "all_likes", Type: Integer, From: "likes_count"},
		}},
		calls: func(s *Session, _ *Request) []*Call {
			return []*Call{tiktokUser(s, "follower_count,following_count,likes_count,video_count")}
		},
		records: "data.user",
	}, {
		Table: Table{Name: "posts", Mode: Whole, Key: []string{"post_id"}, Columns: []Column{
			{Name: "date", Type: Date, From: "create_time"}, {Name: "published_at", Type: Moment, From: "create_time"}, {Name: "post_id", Type: Text, From: "id"},
			{Name: "post", Type: Text, From: "video_description"}, {Name: "link", Type: Text, From: "share_url"},
			{Name: "views", Type: Integer, From: "view_count"}, {Name: "likes", Type: Integer, From: "like_count"},
			{Name: "comments", Type: Integer, From: "comment_count"}, {Name: "shares", Type: Integer, From: "share_count"},
		}},
		calls: func(s *Session, _ *Request) []*Call {
			return []*Call{{
				URL: s.Base(tiktokAPI) + "/video/list/", Sign: s.Bearer, Judge: judgeTikTok, JSON: map[string]any{},
				Query: url.Values{"fields": {"id,create_time,video_description,share_url,view_count,like_count,comment_count,share_count"}},
			}}
		},
		records: "data.videos",
		paging:  Paging{Kind: ByCursor, Param: "cursor", SizeParam: "max_count", Size: 20, Next: "data.cursor", More: "data.has_more", Number: true},
	}},
}

func tiktokUser(s *Session, fields string) *Call {
	return &Call{URL: s.Base(tiktokAPI) + "/user/info/", Query: url.Values{"fields": {fields}}, Sign: s.Bearer, Judge: judgeTikTok}
}

// judgeTikTok also looks at the answers that say that they are fine. All of them have an error, whose
// code is "ok" when there is none: https://developers.tiktok.com/doc/tiktok-api-v2-error-handling
func judgeTikTok(answer *Answer) error {
	decoded, _ := ordered.Decode(answer.Body)
	code := plain(At(decoded, "error.code"))
	switch code {
	case "", "ok":
		return judge(answer)
	case "access_token_invalid":
		return &Failure{Code: Unauthorized, Status: answer.Status, Reason: code}
	case "scope_not_authorized", "scope_permission_missed":
		return &Failure{Code: Forbidden, Status: answer.Status, Reason: code}
	case "rate_limit_exceeded":
		return &Failure{Code: Limited, Status: answer.Status, Reason: code, After: waitOf(answer.Header)}
	case "internal_error":
		return &Failure{Code: Unavailable, Status: answer.Status, Reason: code}
	}
	if err := judge(answer); err != nil {
		return err
	}

	return &Failure{Code: Rejected, Status: answer.Status, Reason: reason(code)}
}
