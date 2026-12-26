package social

import (
	"context"
	"net/url"
	"strings"
	"time"

	"app/engine/connector"
)

// threads publishes as Instagram does: a container that knows what became of it.
var threads = &Network{
	Name: "threads", Title: "Threads", Docs: "https://developers.facebook.com/docs/threads/posts",
	Login: connector.ThreadsLogin("threads_posts", "threads_basic", "threads_content_publish"),
	Limit: minute, PerDay: 250, Approval: true, Fields: []Field{},
	Rules: []Rules{{
		Kind: Feed, Text: 500, Unit: Emojis, Links: 5, Fetches: true, Most: 20, MostVideos: 20, Mixed: true,
		Image: &Limits{Bytes: megabytes(8), Width: 320, Widest: 10}, Video: &Limits{Bytes: megabytes(1024), Longest: 300},
	}},
	who: func(ctx context.Context, s *connector.Session) (*connector.Identity, error) {
		me, err := s.Ask(ctx, connector.ThreadsCall(s, "/me", url.Values{"fields": {"id,username"}}))
		if err != nil {
			return nil, err
		}

		return &connector.Identity{ID: connector.Plain(connector.At(me, "id")), Name: "@" + connector.Plain(connector.At(me, "username"))}, nil
	},
	profiles: func(ctx context.Context, s *connector.Session) ([]Profile, error) {
		me, err := s.Ask(ctx, connector.ThreadsCall(s, "/me", url.Values{"fields": {"id,username"}}))
		if err != nil {
			return nil, err
		}

		return []Profile{{ID: connector.Plain(connector.At(me, "id")), Name: "@" + connector.Plain(connector.At(me, "username"))}}, nil
	},
	prepare: func(ctx context.Context, s *connector.Session, p *Post) (string, error) {
		contain := func(form url.Values) (string, error) {
			call := connector.ThreadsCall(s, "/"+p.Profile.ID+"/threads", nil)
			call.Form = form
			answer, err := s.Ask(ctx, call)
			if err != nil {
				return "", err
			}

			return idOf(answer)
		}
		if len(p.Files) == 0 {
			return contain(url.Values{"media_type": {"TEXT"}, "text": {p.Text}})
		}
		if len(p.Files) == 1 {
			form := ofThreads(&p.Files[0])
			form.Set("text", p.Text)

			return contain(form)
		}
		children := make([]string, len(p.Files))
		for i := range p.Files {
			form := ofThreads(&p.Files[i])
			form.Set("is_carousel_item", "true")
			var err error
			if children[i], err = contain(form); err != nil {
				return "", err
			}
		}
		for _, child := range children {
			if err := until(ctx, s, func() (bool, error) { return threaded(ctx, s, child) }); err != nil {
				return "", err
			}
		}

		return contain(url.Values{"media_type": {"CAROUSEL"}, "children": {strings.Join(children, ",")}, "text": {p.Text}})
	},
	ready: func(ctx context.Context, s *connector.Session, _ *Post, container string) (bool, error) {
		return threaded(ctx, s, container)
	},
	send: func(ctx context.Context, s *connector.Session, p *Post, container string) (*Out, error) {
		call := connector.ThreadsCall(s, "/"+p.Profile.ID+"/threads_publish", nil)
		call.Form = url.Values{"creation_id": {container}}
		id, err := sentID(ctx, s, call)
		if err != nil {
			return nil, err
		}

		return &Out{ID: id, URL: address(ctx, s, connector.ThreadsCall(s, "/"+id, url.Values{"fields": {"permalink"}}), "permalink")}, nil
	},
	look: func(ctx context.Context, s *connector.Session, p *Post, container string, sent, now time.Time) (Answer, *Out, error) {
		answer, err := s.Ask(ctx, connector.ThreadsCall(s, "/"+container, url.Values{"fields": {"status"}}))
		if err != nil {
			return Unknown, nil, err
		}
		found, _ := ofContainer(connector.Plain(connector.At(answer, "status")), sent, now)
		if found != IsOut {
			return found, nil, nil
		}
		out := &Out{}
		list, err := s.Ask(ctx, connector.ThreadsCall(s, "/"+p.Profile.ID+"/threads", url.Values{"fields": {"id,text,permalink,timestamp"}, "limit": {"25"}}))
		if err == nil {
			records, _ := connector.List(list, "data")
			if _, one := listed(records, sent, p.Text, at("text"), "timestamp", outOf("id", "permalink")); one != nil {
				out = one
			}
		}

		return IsOut, out, nil
	},
}

func ofThreads(file *File) url.Values {
	form := url.Values{"media_type": {"IMAGE"}, "image_url": {file.Address}}
	if file.Kind == Video {
		form = url.Values{"media_type": {"VIDEO"}, "video_url": {file.Address}}
	}

	return form
}

func threaded(ctx context.Context, s *connector.Session, container string) (bool, error) {
	answer, err := s.Ask(ctx, connector.ThreadsCall(s, "/"+container, url.Values{"fields": {"status"}}))
	if err != nil {
		return false, err
	}

	return isFinished(connector.Plain(connector.At(answer, "status")), "media")
}
