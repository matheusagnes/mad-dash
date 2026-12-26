package social

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"io"
	"mime/multipart"
	"net/url"
	"time"

	"app/engine/connector"
	"app/engine/ordered"
)

const pinterestAPI = "https://api.pinterest.com/v5"

var pinterest = &Network{
	Name: "pinterest", Title: "Pinterest", Docs: "https://developers.pinterest.com/docs/api/v5/pins-create/",
	Login: connector.PinterestLogin("pinterest_posts", "boards:read", "boards:write", "pins:read", "pins:write"),
	Limit: minute, Approval: true,
	Fields: []Field{
		{Name: "board", Kind: ChoiceField, Required: true, Live: true}, {Name: "title", Kind: TextField, Max: 100}, {Name: "link", Kind: LinkField, Max: 2048},
	},
	Rules: []Rules{{Kind: Feed, Text: 800, Unit: Letters, Least: 1, Most: 5, Image: &Limits{Alt: 500}, Video: &Limits{}}},
	who: func(ctx context.Context, s *connector.Session) (*connector.Identity, error) {
		return connector.PinterestUser(ctx, s)
	},
	profiles: func(ctx context.Context, s *connector.Session) ([]Profile, error) {
		me, err := connector.PinterestUser(ctx, s)
		if err != nil {
			return nil, err
		}

		return []Profile{{ID: me.ID, Name: me.Name}}, nil
	},
	choices: func(ctx context.Context, s *connector.Session, _ *Profile) (map[string][]Choice, error) {
		boards := []Choice{}
		paging := connector.Paging{Kind: connector.ByCursor, Param: "bookmark", SizeParam: "page_size", Size: 250, Next: "bookmark"}
		_, err := s.Each(ctx, atPinterest(s, "/boards"), "items", paging, "", func(_ any, records []any) (bool, error) {
			for _, board := range records {
				boards = append(boards, Choice{Value: at("id")(board), Label: at("name")(board)})
			}

			return true, nil
		})

		return map[string][]Choice{"board": boards}, err
	},
	prepare: func(ctx context.Context, s *connector.Session, p *Post) (string, error) {
		if p.Files[0].Kind != Video {
			return "", nil
		}
		call := atPinterest(s, "/media")
		call.JSON = map[string]any{"media_type": "video"}
		answer, err := s.Ask(ctx, call)
		if err != nil {
			return "", err
		}
		id, to := at("media_id")(answer), at("upload_url")(answer)
		if id == "" || to == "" {
			return "", connector.Fail(connector.Unexpected, "upload_url")
		}
		fields, _ := connector.At(answer, "upload_parameters").(*ordered.Map)
		upload, err := inForm(fields, &p.Files[0])
		if err != nil {
			return "", err
		}
		_, err = s.Do(ctx, &connector.Call{URL: to, Upload: upload})

		return id, err
	},
	ready: func(ctx context.Context, s *connector.Session, p *Post, media string) (bool, error) {
		if p.Files[0].Kind != Video {
			return true, nil
		}
		answer, err := s.Ask(ctx, atPinterest(s, "/media/"+url.PathEscape(media)))
		if err != nil {
			return false, err
		}
		switch at("status")(answer) {
		case "succeeded":
			return true, nil
		case "failed":
			return false, refusal("media")
		}

		return false, nil
	},
	send: func(ctx context.Context, s *connector.Session, p *Post, media string) (*Out, error) {
		pin := map[string]any{"board_id": p.Options["board"]}
		for name, value := range map[string]string{"title": p.Options["title"], "description": p.Text, "link": p.Options["link"], "alt_text": p.Files[0].Alt} {
			if value != "" {
				pin[name] = value
			}
		}
		if p.Files[0].Kind == Video {
			pin["media_source"] = map[string]any{"source_type": "video_id", "media_id": media, "cover_image_key_frame_time": 0}
		} else {
			images := make([]any, len(p.Files))
			for i := range p.Files {
				data, err := encoded(&p.Files[i])
				if err != nil {
					return nil, neverSent(connector.Fail(connector.Refused, "file"))
				}
				images[i] = map[string]any{"content_type": p.Files[i].Type, "data": data}
			}
			if len(images) == 1 {
				image := images[0].(map[string]any)
				image["source_type"] = "image_base64"
				pin["media_source"] = image
			} else {
				pin["media_source"] = map[string]any{"source_type": "multiple_image_base64", "items": images}
			}
		}
		call := atPinterest(s, "/pins")
		call.JSON = pin
		id, err := sentID(ctx, s, call)
		if err != nil {
			return nil, err
		}

		return &Out{ID: id, URL: pinAddress(id)}, nil
	},
	look: func(ctx context.Context, s *connector.Session, p *Post, _ string, sent, _ time.Time) (Answer, *Out, error) {
		call := atPinterest(s, "/boards/"+url.PathEscape(p.Options["board"])+"/pins")
		call.Query = url.Values{"page_size": {"100"}}
		list, err := s.Ask(ctx, call)
		if err != nil {
			return Unknown, nil, err
		}
		records, _ := connector.List(list, "items")
		said, words := at("description"), p.Text
		if same(words) == "" {
			said, words = at("title"), p.Options["title"]
		}
		found, out := listed(records, sent, words, said, "created_at", func(record any) *Out {
			id := at("id")(record)

			return &Out{ID: id, URL: pinAddress(id)}
		})

		return found, out, nil
	},
}

func atPinterest(s *connector.Session, path string) *connector.Call {
	return &connector.Call{URL: s.Base(pinterestAPI) + path, Sign: s.Bearer}
}

func pinAddress(id string) string { return "https://www.pinterest.com/pin/" + url.PathEscape(id) + "/" }

func encoded(file *File) (string, error) {
	opened, err := file.Open()
	if err != nil {
		return "", err
	}
	defer opened.Close()
	read, err := io.ReadAll(opened)

	return base64.StdEncoding.EncodeToString(read), err
}

// inForm puts a file at the end of a form, without bringing all of it to memory.
func inForm(fields *ordered.Map, file *File) (*connector.Upload, error) {
	var around bytes.Buffer
	form := multipart.NewWriter(&around)
	for name, value := range fields.All() {
		if err := form.WriteField(name, cmp.Or(connector.Plain(value), "")); err != nil {
			return nil, err
		}
	}
	name := "video.mp4"
	if file.Type == "video/quicktime" {
		name = "video.mov"
	}
	if _, err := form.CreateFormFile("file", name); err != nil {
		return nil, err
	}
	head := bytes.Clone(around.Bytes())
	around.Reset()
	if err := form.Close(); err != nil {
		return nil, err
	}
	tail := bytes.Clone(around.Bytes())

	return &connector.Upload{Type: form.FormDataContentType(), Size: int64(len(head)+len(tail)) + file.Bytes, Open: func() (io.ReadCloser, error) {
		opened, err := file.Open()
		if err != nil {
			return nil, err
		}

		return struct {
			io.Reader
			io.Closer
		}{io.MultiReader(bytes.NewReader(head), opened, bytes.NewReader(tail)), opened}, nil
	}}, nil
}
