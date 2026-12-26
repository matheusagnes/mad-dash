package social

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/engine/connector"
)

const (
	youtubeAPI    = "https://www.googleapis.com/youtube/v3"
	youtubeUpload = "https://www.googleapis.com/upload/youtube/v3/videos"
	googleApp     = "google_posts"
)

// youtube publishes a video when its last byte arrives, and the address of the upload tells whether
// it did.
var youtube = &Network{
	Name: "youtube", Title: "YouTube", Docs: "https://developers.google.com/youtube/v3/docs/videos/insert",
	Login: connector.GoogleLogin(googleApp, "https://www.googleapis.com/auth/youtube.upload", "https://www.googleapis.com/auth/youtube.readonly"),
	Limit: minute, Approval: true,
	Fields: []Field{
		{Name: "title", Kind: TextField, Required: true, Max: 100},
		{Name: "privacy", Kind: ChoiceField, Required: true, Choices: []string{"public", "unlisted", "private"}},
		{Name: "madeForKids", Kind: YesField, Required: true},
	},
	Rules: []Rules{{Kind: Feed, Text: 5000, Unit: Letters, Least: 1, Most: 1, Video: &Limits{Bytes: 256 << 30}}},
	also: func(p *Post) []Problem {
		var problems []Problem
		for field, text := range map[string]string{"text": p.Text, "title": p.Options["title"]} {
			if strings.ContainsAny(text, "<>") {
				problems = append(problems, Problem{Field: field, Code: "angles"})
			}
		}

		return problems
	},
	who: func(ctx context.Context, s *connector.Session) (*connector.Identity, error) {
		return connector.GoogleIdentity(ctx, s)
	},
	profiles: func(ctx context.Context, s *connector.Session) ([]Profile, error) {
		answer, err := s.Ask(ctx, &connector.Call{URL: s.Base(youtubeAPI) + "/channels", Query: url.Values{"part": {"snippet"}, "mine": {"true"}}, Sign: s.Bearer})
		if err != nil {
			return nil, err
		}
		var found []Profile
		channels, _ := connector.List(answer, "items")
		for _, channel := range channels {
			found = append(found, Profile{ID: at("id")(channel), Name: at("snippet.title")(channel)})
		}

		return found, nil
	},
	prepare: func(ctx context.Context, s *connector.Session, p *Post) (string, error) {
		file := &p.Files[0]
		answer, err := s.Do(ctx, &connector.Call{
			URL: s.Base(youtubeUpload), Query: url.Values{"uploadType": {"resumable"}, "part": {"snippet,status"}}, Sign: s.Bearer,
			Header: http.Header{"X-Upload-Content-Length": {strconv.FormatInt(file.Bytes, 10)}, "X-Upload-Content-Type": {file.Type}},
			JSON: map[string]any{
				"snippet": map[string]any{"title": p.Options["title"], "description": p.Text},
				"status":  map[string]any{"privacyStatus": p.Options["privacy"], "selfDeclaredMadeForKids": p.Options["madeForKids"] == "true"},
			},
		})
		if err != nil {
			return "", err
		}
		to := answer.Header.Get("Location")
		if to == "" {
			return "", connector.Fail(connector.Unexpected, "location")
		}

		return to, nil
	},
	send: func(ctx context.Context, s *connector.Session, p *Post, to string) (*Out, error) {
		id, err := sentID(ctx, s, &connector.Call{URL: to, Method: http.MethodPut, Sign: s.Bearer, Upload: slice(&p.Files[0], 0, p.Files[0].Bytes-1)})
		if err != nil {
			return nil, err
		}

		return &Out{ID: id, URL: youtubeAddress(id)}, nil
	},
	look: func(ctx context.Context, s *connector.Session, p *Post, to string, _, _ time.Time) (Answer, *Out, error) {
		answer, err := s.Do(ctx, &connector.Call{
			URL: to, Method: http.MethodPut, Sign: s.Bearer, Header: http.Header{"Content-Range": {"bytes */" + strconv.FormatInt(p.Files[0].Bytes, 10)}},
			Judge: func(answer *connector.Answer) error {
				if answer.Status == http.StatusPermanentRedirect {
					return nil
				}

				return connector.JudgeStatus(answer)
			},
		})
		switch {
		case connector.Is(err, connector.Missing):
			return Unknown, nil, nil // the address ended, and it says nothing of the video
		case err != nil:
			return Unknown, nil, err
		case answer.Status == http.StatusPermanentRedirect:
			return NotOut, nil, nil // a part is missing, and nobody else sends it
		}
		decoded, err := connector.Decode(answer.Body)
		if err != nil {
			return Unknown, nil, err
		}
		id, err := idOf(decoded)
		if err != nil {
			return Unknown, nil, err
		}

		return IsOut, &Out{ID: id, URL: youtubeAddress(id)}, nil
	},
}

func youtubeAddress(id string) string {
	return "https://www.youtube.com/watch?v=" + url.QueryEscape(id)
}
