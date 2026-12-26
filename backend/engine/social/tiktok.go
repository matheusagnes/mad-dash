package social

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"time"

	"app/engine/connector"
)

const tiktokAPI = "https://open.tiktokapis.com/v2"

// The network asks that nobody finds a choice already made for them, so all of these are asked:
// https://developers.tiktok.com/doc/content-sharing-guidelines
var tiktokFields = []Field{
	{Name: "privacy", Kind: ChoiceField, Required: true, Live: true},
	{Name: "comments", Kind: YesField}, {Name: "duet", Kind: YesField}, {Name: "stitch", Kind: YesField},
	{Name: "ownBrand", Kind: YesField}, {Name: "paidPartnership", Kind: YesField},
	{Name: "title", Kind: TextField, Max: 90},
}

// tiktok takes a video in parts, and publishes it by itself when the last one is there. The
// photos it brings from here.
var tiktok = &Network{
	Name: "tiktok", Title: "TikTok", Docs: "https://developers.tiktok.com/doc/content-posting-api-reference-direct-post",
	Login: connector.TiktokLogin("tiktok_posts", "user.info.basic", "video.publish"),
	// Each user may begin six posts in a minute.
	Limit: []connector.Limit{{Requests: 20, Per: time.Minute}}, Approval: true, Fields: tiktokFields,
	Rules: []Rules{
		{Kind: Feed, Text: 2200, Unit: Units, Least: 1, Most: 1, Video: &Limits{}},
		{Kind: Photos, Text: 4000, Unit: Units, Fetches: true, Least: 1, Most: 35, Image: &Limits{}},
	},
	also: func(p *Post) []Problem {
		if p.Options["paidPartnership"] == "true" && p.Options["privacy"] == "SELF_ONLY" {
			return []Problem{{Field: "privacy", Code: "partnership"}}
		}

		return nil
	},
	who: func(ctx context.Context, s *connector.Session) (*connector.Identity, error) {
		me, err := s.Ask(ctx, connector.TiktokUser(s, "open_id,display_name"))
		if err != nil {
			return nil, err
		}

		return &connector.Identity{ID: connector.Plain(connector.At(me, "data.user.open_id")), Name: connector.Plain(connector.At(me, "data.user.display_name"))}, nil
	},
	profiles: func(ctx context.Context, s *connector.Session) ([]Profile, error) {
		me, err := s.Ask(ctx, connector.TiktokUser(s, "open_id,display_name"))
		if err != nil {
			return nil, err
		}

		return []Profile{{ID: connector.Plain(connector.At(me, "data.user.open_id")), Name: connector.Plain(connector.At(me, "data.user.display_name"))}}, nil
	},
	choices: func(ctx context.Context, s *connector.Session, _ *Profile) (map[string][]Choice, error) {
		creator, err := s.Ask(ctx, atTiktok(s, "/post/publish/creator_info/query/", map[string]any{}))
		if err != nil {
			return nil, err
		}
		choices := map[string][]Choice{"privacy": {}}
		list, _ := connector.List(creator, "data.privacy_level_options")
		for _, one := range list {
			choices["privacy"] = append(choices["privacy"], Choice{Value: connector.Plain(one), Label: connector.Plain(one)})
		}
		// What the creator turned off cannot be turned on from here.
		for name, off := range map[string]string{"comments": "comment_disabled", "duet": "duet_disabled", "stitch": "stitch_disabled"} {
			if connector.Plain(connector.At(creator, "data."+off)) == "true" {
				choices[name] = []Choice{}
			}
		}
		if most := connector.Plain(connector.At(creator, "data.max_video_post_duration_sec")); most != "" {
			choices["longest"] = []Choice{{Value: most, Label: most}}
		}

		return choices, nil
	},
	prepare: func(ctx context.Context, s *connector.Session, p *Post) (string, error) {
		// The person chose among what the creator allowed then, and it may be another thing now.
		creator, err := s.Ask(ctx, atTiktok(s, "/post/publish/creator_info/query/", map[string]any{}))
		if err != nil {
			return "", err
		}
		allowed, _ := connector.List(creator, "data.privacy_level_options")
		if !slices.ContainsFunc(allowed, func(one any) bool { return connector.Plain(one) == p.Options["privacy"] }) {
			return "", refusal("privacy_level_option_mismatch")
		}
		if p.Kind == Photos {
			return "", nil
		}
		video := &p.Files[0]
		if most, err := strconv.ParseFloat(connector.Plain(connector.At(creator, "data.max_video_post_duration_sec")), 64); err == nil && video.Seconds > most {
			return "", refusal("duration_check_failed")
		}
		part, parts := partsOf(video.Bytes)
		answer, err := s.Ask(ctx, atTiktok(s, "/post/publish/video/init/", map[string]any{
			"post_info":   ofTiktok(p, map[string]any{"title": p.Text, "disable_duet": p.Options["duet"] != "true", "disable_stitch": p.Options["stitch"] != "true"}),
			"source_info": map[string]any{"source": "FILE_UPLOAD", "video_size": video.Bytes, "chunk_size": part, "total_chunk_count": parts},
		}))
		if err != nil {
			return "", err
		}
		upload := begun{ID: connector.Plain(connector.At(answer, "data.publish_id")), To: connector.Plain(connector.At(answer, "data.upload_url"))}
		if upload.ID == "" || upload.To == "" {
			return "", connector.Fail(connector.Unexpected, "upload_url")
		}

		return upload.text()
	},
	send: func(ctx context.Context, s *connector.Session, p *Post, reference string) (*Out, error) {
		if p.Kind == Photos {
			addresses := make([]string, len(p.Files))
			for i, file := range p.Files {
				addresses[i] = file.Address
			}
			info := map[string]any{"description": p.Text}
			if title := p.Options["title"]; title != "" {
				info["title"] = title
			}
			answer, err := s.Once(ctx, atTiktok(s, "/post/publish/content/init/", map[string]any{
				"media_type": "PHOTO", "post_mode": "DIRECT_POST", "post_info": ofTiktok(p, info),
				"source_info": map[string]any{"source": "PULL_FROM_URL", "photo_images": addresses, "photo_cover_index": 0},
			}))
			if err != nil {
				return nil, err
			}
			decoded, err := connector.Decode(answer.Body)
			if err != nil {
				return nil, err
			}
			id := connector.Plain(connector.At(decoded, "data.publish_id"))
			if id == "" {
				return nil, connector.Fail(connector.Unexpected, "publish_id")
			}

			return later(begun{ID: id})
		}
		upload, err := readBegun(reference)
		if err != nil {
			return nil, neverSent(connector.Fail(connector.Unexpected, "reference"))
		}
		video := &p.Files[0]
		part, parts := partsOf(video.Bytes)
		for i := range parts {
			first, last := i*part, (i+1)*part-1
			if i == parts-1 {
				last = video.Bytes - 1
			}
			_, err := s.Once(ctx, &connector.Call{
				URL: upload.To, Method: http.MethodPut, Upload: slice(video, first, last),
				Header: http.Header{"Content-Range": {fmt.Sprintf("bytes %d-%d/%d", first, last, video.Bytes)}},
			})
			if err != nil && i < parts-1 {
				return nil, neverSent(err) // a video that is not whole is not published
			}
			if err != nil {
				return nil, err
			}
		}

		return later(upload)
	},
	look: func(ctx context.Context, s *connector.Session, _ *Post, reference string, _, _ time.Time) (Answer, *Out, error) {
		upload, err := readBegun(reference)
		if err != nil || upload.ID == "" {
			return Unknown, nil, nil // the answer with the id of the photos was lost, and no list has them
		}
		state, err := s.Ask(ctx, atTiktok(s, "/post/publish/status/fetch/", map[string]any{"publish_id": upload.ID}))
		if err != nil {
			return Unknown, nil, err
		}
		switch connector.Plain(connector.At(state, "data.status")) {
		case "PUBLISH_COMPLETE":
			return IsOut, &Out{ID: connector.Plain(connector.At(state, "data.publicaly_available_post_id.0"))}, nil
		case "FAILED":
			return NotOut, nil, refusal(connector.Plain(connector.At(state, "data.fail_reason")))
		}

		return Unknown, nil, nil
	},
}

func atTiktok(s *connector.Session, path string, body map[string]any) *connector.Call {
	return &connector.Call{URL: s.Base(tiktokAPI) + path, JSON: body, Sign: s.Bearer, Judge: connector.JudgeTiktok}
}

func ofTiktok(p *Post, info map[string]any) map[string]any {
	info["privacy_level"] = p.Options["privacy"]
	info["disable_comment"] = p.Options["comments"] != "true"
	info["brand_content_toggle"] = p.Options["paidPartnership"] == "true"
	info["brand_organic_toggle"] = p.Options["ownBrand"] == "true"

	return info
}

// partsOf is how a video is cut: in parts of ten megabytes, with what is left in the last one.
func partsOf(size int64) (part, parts int64) {
	const usual = 10_000_000
	if size < 2*usual {
		return size, 1
	}

	return usual, size / usual
}

// begun is an upload that the network waits for.
type begun struct {
	ID string `json:"id"`
	To string `json:"to,omitzero"`
}

func (b begun) text() (string, error) {
	written, err := json.Marshal(b)

	return string(written), err
}

func readBegun(reference string) (begun, error) {
	var upload begun
	if reference == "" {
		return upload, nil
	}

	return upload, json.Unmarshal([]byte(reference), &upload)
}

func later(upload begun) (*Out, error) {
	text, err := upload.text()

	return &Out{ID: text, Later: true}, err
}

// slice is a part of a file, both ends in it.
func slice(file *File, first, last int64) *connector.Upload {
	return &connector.Upload{Type: file.Type, Size: last - first + 1, Open: func() (io.ReadCloser, error) {
		opened, err := file.Open()
		if err != nil {
			return nil, err
		}
		if _, err := opened.Seek(first, io.SeekStart); err != nil {
			opened.Close()

			return nil, err
		}

		return struct {
			io.Reader
			io.Closer
		}{io.LimitReader(opened, last-first+1), opened}, nil
	}}
}
