package social

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/engine/connector"
)

const metaApp = "meta_posts"

var (
	minute    = []connector.Limit{{Requests: 60, Per: time.Minute}}
	megabytes = func(n int64) int64 { return n << 20 }
)

// every is how long there is between two questions about a file that the network is working on.
const every = 10 * time.Second

// until asks for some minutes whether something is done.
func until(ctx context.Context, s *connector.Session, done func() (bool, error)) error {
	for range 30 {
		if ok, err := done(); ok || err != nil {
			return err
		}
		if err := s.Pause(ctx, every); err != nil {
			return err
		}
	}

	return connector.Fail(connector.Unavailable, "processing")
}

// posted is a request to the graph that makes something.
func posted(s *connector.Session, path, token string, form url.Values) *connector.Call {
	call := connector.MetaCall(s, path, token, nil)
	call.Form = form

	return call
}

// idOf is the id in an answer to something that was made. An answer without one is as good as lost.
func idOf(answer any) (string, error) {
	if id := connector.Plain(connector.At(answer, "id")); id != "" {
		return id, nil
	}

	return "", connector.Fail(connector.Unexpected, "id")
}

// instagram publishes in a professional profile, through the page that it belongs to. Everything is
// put in a container first, which knows whether it was published.
var instagram = &Network{
	Name: "instagram", Title: "Instagram", Docs: "https://developers.facebook.com/docs/instagram-platform/content-publishing",
	Login: connector.MetaLogin(metaApp, "instagram_basic", "instagram_content_publish", "pages_show_list", "pages_read_engagement"),
	Limit: minute, PerDay: 50, Approval: true, Fields: []Field{},
	Rules: []Rules{
		{
			Kind: Feed, Text: 2200, Unit: Letters, Hashtags: 30, Fetches: true, Least: 1, Most: 20, MostVideos: 20, Mixed: true,
			Image: &Limits{Bytes: megabytes(8), Width: 320, Narrowest: 0.8, Widest: 1.91, Alt: 1000}, Video: &Limits{},
		},
		{Kind: Reel, Text: 2200, Unit: Letters, Hashtags: 30, Fetches: true, Least: 1, Most: 1, Video: &Limits{Bytes: megabytes(300), Shortest: 3, Longest: 900}},
		{Kind: Story, Wordless: true, Fetches: true, Least: 1, Most: 1, Image: &Limits{Bytes: megabytes(8), Width: 320}, Video: &Limits{Bytes: megabytes(100), Shortest: 3, Longest: 60}},
	},
	// Alone, a video is a reel: the network has no other kind.
	also: func(p *Post) []Problem {
		if p.Kind == Feed && len(p.Files) == 1 && p.Files[0].Kind == Video {
			return []Problem{{Field: "files", Code: "reel"}}
		}

		return nil
	},
	who: func(ctx context.Context, s *connector.Session) (*connector.Identity, error) {
		return connector.MetaIdentity(ctx, s, []string{"instagram_content_publish"})
	},
	profiles: func(ctx context.Context, s *connector.Session) ([]Profile, error) {
		return pagesOf(ctx, s, "instagram_business_account{id,username}", func(page any) *Profile {
			id := connector.Plain(connector.At(page, "instagram_business_account.id"))
			if id == "" {
				return nil
			}

			return &Profile{ID: id, Name: "@" + connector.Plain(connector.At(page, "instagram_business_account.username"))}
		})
	},
	prepare: func(ctx context.Context, s *connector.Session, p *Post) (string, error) {
		contain := func(form url.Values) (string, error) {
			answer, err := s.Ask(ctx, posted(s, "/"+p.Profile.ID+"/media", "", form))
			if err != nil {
				return "", err
			}

			return idOf(answer)
		}
		if len(p.Files) == 1 {
			form := ofInstagram(&p.Files[0])
			switch p.Kind {
			case Reel:
				form.Set("media_type", "REELS")
				form.Set("caption", p.Text)
			case Story:
				form.Set("media_type", "STORIES")
				form.Del("alt_text")
			default:
				form.Set("caption", p.Text)
			}

			return contain(form)
		}
		children := make([]string, len(p.Files))
		for i := range p.Files {
			form := ofInstagram(&p.Files[i])
			form.Set("is_carousel_item", "true")
			if p.Files[i].Kind == Video {
				form.Set("media_type", "VIDEO")
			}
			var err error
			if children[i], err = contain(form); err != nil {
				return "", err
			}
		}
		for i, child := range children {
			if p.Files[i].Kind != Video {
				continue
			}
			if err := until(ctx, s, func() (bool, error) { return contained(ctx, s, child) }); err != nil {
				return "", err
			}
		}

		return contain(url.Values{"media_type": {"CAROUSEL"}, "children": {strings.Join(children, ",")}, "caption": {p.Text}})
	},
	ready: func(ctx context.Context, s *connector.Session, _ *Post, container string) (bool, error) {
		return contained(ctx, s, container)
	},
	send: func(ctx context.Context, s *connector.Session, p *Post, container string) (*Out, error) {
		id, err := sentID(ctx, s, posted(s, "/"+p.Profile.ID+"/media_publish", "", url.Values{"creation_id": {container}}))
		if err != nil {
			return nil, err
		}

		return &Out{ID: id, URL: address(ctx, s, connector.MetaCall(s, "/"+id, "", url.Values{"fields": {"permalink"}}), "permalink")}, nil
	},
	look: func(ctx context.Context, s *connector.Session, p *Post, container string, sent, now time.Time) (Answer, *Out, error) {
		answer, err := s.Ask(ctx, connector.MetaCall(s, "/"+container, "", url.Values{"fields": {"status_code"}}))
		if err != nil {
			return Unknown, nil, err
		}
		found, isKnown := ofContainer(connector.Plain(connector.At(answer, "status_code")), sent, now)
		if found != IsOut || !isKnown {
			return found, nil, nil
		}
		out := &Out{}
		if p.Kind != Story {
			list, err := s.Ask(ctx, connector.MetaCall(s, "/"+p.Profile.ID+"/media", "", url.Values{"fields": {"id,caption,permalink,timestamp"}, "limit": {"25"}}))
			if err == nil {
				records, _ := connector.List(list, "data")
				if _, one := listed(records, sent, p.Text, at("caption"), "timestamp", outOf("id", "permalink")); one != nil {
					out = one
				}
			}
		}

		return IsOut, out, nil
	},
}

// ofContainer reads the state of a container of Instagram or of Threads. One that waits is only
// proof some minutes after the request, which the network may still be working on.
func ofContainer(state string, sent, now time.Time) (Answer, bool) {
	switch state {
	case "PUBLISHED":
		return IsOut, true
	case "ERROR", "EXPIRED":
		return NotOut, true
	case "FINISHED":
		if now.Sub(sent) > settles {
			return NotOut, true
		}
	}

	return Unknown, false
}

func outOf(id, link string) func(record any) *Out {
	return func(record any) *Out {
		return &Out{ID: connector.Plain(connector.At(record, id)), URL: connector.Plain(connector.At(record, link))}
	}
}

func ofInstagram(file *File) url.Values {
	if file.Kind == Video {
		return url.Values{"video_url": {file.Address}}
	}
	form := url.Values{"image_url": {file.Address}}
	if file.Alt != "" {
		form.Set("alt_text", file.Alt)
	}

	return form
}

// contained tells whether the network finished with a container. One that it could not use is a
// refusal, and nothing was published.
func contained(ctx context.Context, s *connector.Session, container string) (bool, error) {
	answer, err := s.Ask(ctx, connector.MetaCall(s, "/"+container, "", url.Values{"fields": {"status_code"}}))
	if err != nil {
		return false, err
	}

	return isFinished(connector.Plain(connector.At(answer, "status_code")), "media")
}

func isFinished(state, reason string) (bool, error) {
	switch state {
	case "FINISHED":
		return true, nil
	case "ERROR", "EXPIRED":
		return false, refusal(reason)
	}

	return false, nil
}

// refusal is what a network says of a file after it took it.
func refusal(reason string) error {
	return &connector.Failure{Code: connector.Rejected, Status: 422, Reason: connector.Reason(reason)}
}

// sentID publishes, and gives the id of what came out.
func sentID(ctx context.Context, s *connector.Session, call *connector.Call) (string, error) {
	answer, err := s.Once(ctx, call)
	if err != nil {
		return "", err
	}
	decoded, err := connector.Decode(answer.Body)
	if err != nil {
		return "", err
	}

	return idOf(decoded)
}

// address is where people see a post that is already out. Not knowing it is not a failure.
func address(ctx context.Context, s *connector.Session, call *connector.Call, path string) string {
	answer, err := s.Ask(ctx, call)
	if err != nil {
		return ""
	}

	return connector.Plain(connector.At(answer, path))
}

// pagesOf lists the pages of the person, or what is behind each one.
func pagesOf(ctx context.Context, s *connector.Session, fields string, profile func(page any) *Profile) ([]Profile, error) {
	var found []Profile
	call := connector.MetaCall(s, "/me/accounts", "", url.Values{"fields": {fields}, "limit": {"100"}})
	_, err := s.Each(ctx, call, "data", connector.Paging{Kind: connector.ByCursor, Param: "after", Next: "paging.cursors.after"}, "", func(page any, records []any) (bool, error) {
		for _, one := range records {
			if profile := profile(one); profile != nil {
				found = append(found, *profile)
			}
		}

		return connector.At(page, "paging.next") != nil, nil
	})

	return found, err
}

// facebook publishes in a page.
var facebook = &Network{
	Name: "facebook", Title: "Facebook", Docs: "https://developers.facebook.com/docs/pages-api/posts",
	Login: connector.MetaLogin(metaApp, "pages_show_list", "pages_read_engagement", "pages_manage_posts"),
	Limit: minute, Approval: true,
	Fields: []Field{{Name: "link", Kind: LinkField}},
	Rules: []Rules{
		{Kind: Feed, Unit: Letters, Fetches: true, Most: mostFiles, Image: &Limits{Bytes: megabytes(4)}, Video: &Limits{}},
		{Kind: Reel, Unit: Letters, Fetches: true, Least: 1, Most: 1, Video: &Limits{Width: 540, Height: 960, Narrowest: 0.5625, Widest: 0.5625, Shortest: 3, Longest: 90}},
		{Kind: Story, Wordless: true, Fetches: true, Least: 1, Most: 1, Image: &Limits{Bytes: megabytes(4)}, Video: &Limits{Width: 540, Height: 960, Narrowest: 0.5625, Widest: 0.5625, Shortest: 3, Longest: 60}},
	},
	also: func(p *Post) []Problem {
		if p.Options["link"] != "" && (p.Kind != Feed || len(p.Files) > 0) {
			return []Problem{{Field: "link", Code: "with_files"}}
		}

		return nil
	},
	who: func(ctx context.Context, s *connector.Session) (*connector.Identity, error) {
		return connector.MetaIdentity(ctx, s, []string{"pages_manage_posts"})
	},
	profiles: func(ctx context.Context, s *connector.Session) ([]Profile, error) {
		return pagesOf(ctx, s, "id,name", func(page any) *Profile {
			return &Profile{ID: connector.Plain(connector.At(page, "id")), Name: connector.Plain(connector.At(page, "name"))}
		})
	},
	prepare: func(ctx context.Context, s *connector.Session, p *Post) (string, error) {
		token, err := ofPage(ctx, s, p)
		if err != nil {
			return "", err
		}
		video := len(p.Files) == 1 && p.Files[0].Kind == Video
		if video && p.Kind == Feed {
			return "", nil // it goes whole, with the words
		}
		if video {
			answer, err := s.Ask(ctx, posted(s, "/"+p.Profile.ID+"/"+ofKind[p.Kind], token, url.Values{"upload_phase": {"start"}}))
			if err != nil {
				return "", err
			}
			id, to := connector.Plain(connector.At(answer, "video_id")), connector.Plain(connector.At(answer, "upload_url"))
			if id == "" || to == "" {
				return "", connector.Fail(connector.Unexpected, "upload_url")
			}
			upload := connector.MetaCall(s, "", token, nil)
			upload.URL, upload.Method = s.Base(rupload)+strings.TrimPrefix(to, rupload), "POST"
			upload.Header = map[string][]string{"file_url": {p.Files[0].Address}}
			upload.Sign = signedOAuth(token)
			_, err = s.Ask(ctx, upload)

			return id, err
		}
		photos := make([]string, len(p.Files))
		for i, file := range p.Files {
			form := url.Values{"url": {file.Address}, "published": {"false"}}
			if file.Alt != "" {
				form.Set("alt_text_custom", file.Alt)
			}
			answer, err := s.Ask(ctx, posted(s, "/"+p.Profile.ID+"/photos", token, form))
			if err == nil {
				photos[i], err = idOf(answer)
			}
			if err != nil {
				return "", err
			}
		}

		return strings.Join(photos, ","), nil
	},
	ready: func(ctx context.Context, s *connector.Session, p *Post, video string) (bool, error) {
		if p.Kind == Feed || p.Files[0].Kind != Video {
			return true, nil
		}
		state, err := ofVideo(ctx, s, p, video)
		if err != nil {
			return false, err
		}
		switch connector.Plain(connector.At(state, "status.video_status")) {
		case "error", "expired", "upload_failed":
			return false, refusal("media")
		case "ready", "upload_complete":
			return true, nil
		}

		return connector.Plain(connector.At(state, "status.uploading_phase.status")) == "complete", nil
	},
	send: func(ctx context.Context, s *connector.Session, p *Post, reference string) (*Out, error) {
		token, err := ofPage(ctx, s, p)
		if err != nil {
			return nil, neverSent(err)
		}
		form, path := url.Values{}, "/"+p.Profile.ID+"/feed"
		switch video := len(p.Files) == 1 && p.Files[0].Kind == Video; {
		case video && p.Kind == Feed:
			path = "/" + p.Profile.ID + "/videos"
			form.Set("file_url", p.Files[0].Address)
			form.Set("description", p.Text)
		case video:
			path = "/" + p.Profile.ID + "/" + ofKind[p.Kind]
			form = url.Values{"upload_phase": {"finish"}, "video_id": {reference}}
			if p.Kind == Reel {
				form.Set("video_state", "PUBLISHED")
				form.Set("description", p.Text)
			}
		case p.Kind == Story:
			path = "/" + p.Profile.ID + "/photo_stories"
			form.Set("photo_id", reference)
		default:
			form.Set("message", p.Text)
			if link := p.Options["link"]; link != "" {
				form.Set("link", link)
			}
			for i, photo := range strings.FieldsFunc(reference, func(r rune) bool { return r == ',' }) {
				attached, err := json.Marshal(map[string]string{"media_fbid": photo})
				if err != nil {
					return nil, err
				}
				form.Set("attached_media["+strconv.Itoa(i)+"]", string(attached))
			}
		}
		answer, err := s.Once(ctx, posted(s, path, token, form))
		if err != nil {
			return nil, err
		}
		decoded, err := connector.Decode(answer.Body)
		if err != nil {
			return nil, err
		}
		id := connector.Plain(connector.At(decoded, "post_id"))
		if id == "" {
			id = connector.Plain(connector.At(decoded, "id"))
		}
		if id == "" && connector.Plain(connector.At(decoded, "success")) == "true" {
			id = reference
		}
		if id == "" {
			return nil, connector.Fail(connector.Unexpected, "id")
		}

		return &Out{ID: id, URL: "https://www.facebook.com/" + id}, nil
	},
	look: func(ctx context.Context, s *connector.Session, p *Post, reference string, sent, now time.Time) (Answer, *Out, error) {
		token, err := ofPage(ctx, s, p)
		if err != nil {
			return Unknown, nil, err
		}
		if p.Kind == Story {
			list, err := s.Ask(ctx, connector.MetaCall(s, "/"+p.Profile.ID+"/stories", token, url.Values{"fields": {"post_id,media_id,url"}}))
			if err != nil {
				return Unknown, nil, err
			}
			records, _ := connector.List(list, "data")
			for _, record := range records {
				if connector.Plain(connector.At(record, "media_id")) == reference {
					return IsOut, outOf("post_id", "url")(record), nil
				}
			}

			return Unknown, nil, nil
		}
		if p.Kind == Reel {
			state, err := ofVideo(ctx, s, p, reference)
			if err != nil {
				return Unknown, nil, err
			}
			switch phase := connector.Plain(connector.At(state, "status.publishing_phase.status")); {
			case phase == "complete":
				return IsOut, &Out{ID: reference, URL: "https://www.facebook.com/" + reference}, nil
			case phase == "not_started" && now.Sub(sent) > settles, phase == "error":
				return NotOut, nil, nil
			}

			return Unknown, nil, nil
		}
		list, err := s.Ask(ctx, connector.MetaCall(s, "/"+p.Profile.ID+"/published_posts", token, url.Values{"fields": {"id,message,created_time,permalink_url"}, "limit": {"25"}}))
		if err != nil {
			return Unknown, nil, err
		}
		records, _ := connector.List(list, "data")
		found, out := listed(records, sent, p.Text, at("message"), "created_time", outOf("id", "permalink_url"))

		return found, out, nil
	},
}

const rupload = "https://rupload.facebook.com"

var ofKind = map[Kind]string{Reel: "video_reels", Story: "video_stories"}

// signedOAuth is how the server that takes the videos wants the token.
func signedOAuth(token string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set("Authorization", "OAuth "+token) }
}

// ofPage is the token of the page, which is never kept.
func ofPage(ctx context.Context, s *connector.Session, p *Post) (string, error) {
	page, err := s.Ask(ctx, connector.MetaCall(s, "/"+p.Profile.ID, "", url.Values{"fields": {"access_token"}}))
	if err != nil {
		return "", err
	}
	token := connector.Plain(connector.At(page, "access_token"))
	if token == "" {
		return "", &connector.Failure{Code: connector.Forbidden, Reason: "access_token"}
	}

	return token, nil
}

// neverSent is for what goes wrong in Send before the request that publishes: nothing left, whatever
// the error says.
func neverSent(err error) error {
	failure := connector.FailureOf(err)
	if failure == nil {
		return err
	}

	return &connector.Failure{Code: connector.Refused, Status: failure.Status, Reason: failure.Reason, After: failure.After}
}

func ofVideo(ctx context.Context, s *connector.Session, p *Post, video string) (any, error) {
	token, err := ofPage(ctx, s, p)
	if err != nil {
		return nil, err
	}

	return s.Ask(ctx, connector.MetaCall(s, "/"+video, token, url.Values{"fields": {"status"}}))
}
