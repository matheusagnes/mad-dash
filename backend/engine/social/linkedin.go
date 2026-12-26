package social

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"app/engine/connector"
)

const organization = "urn:li:organization:"

// linkedin publishes in the pages that the person administers.
var linkedin = &Network{
	Name: "linkedin", Title: "LinkedIn", Docs: "https://learn.microsoft.com/en-us/linkedin/marketing/community-management/shares/posts-api",
	Login: connector.LinkedinLogin("linkedin_posts", "w_organization_social", "r_organization_social", "rw_organization_admin"),
	Limit: minute, Approval: true, Fields: []Field{{Name: "title", Kind: TextField}},
	Rules: []Rules{{
		Kind: Feed, Unit: Letters, NeedsText: true, Most: 20,
		Image: &Limits{}, Video: &Limits{Bytes: megabytes(500), Shortest: 3, Longest: 1800},
	}},
	who: func(ctx context.Context, s *connector.Session) (*connector.Identity, error) {
		pages, err := connector.LinkedinPages(ctx, s)
		if err != nil {
			return nil, err
		}
		if len(pages) == 0 {
			return nil, connector.Fail(connector.Missing, "accounts")
		}

		return &connector.Identity{Name: pages[0].Name}, nil
	},
	profiles: func(ctx context.Context, s *connector.Session) ([]Profile, error) {
		pages, err := connector.LinkedinPages(ctx, s)
		found := make([]Profile, len(pages))
		for i, page := range pages {
			found[i] = Profile{ID: page.ID, Name: page.Name}
		}

		return found, err
	},
	prepare: func(ctx context.Context, s *connector.Session, p *Post) (string, error) {
		media := make([]string, len(p.Files))
		for i := range p.Files {
			var err error
			if p.Files[i].Kind == Video {
				media[i], err = linkedinVideo(ctx, s, p, &p.Files[i])
			} else {
				media[i], err = linkedinImage(ctx, s, p, &p.Files[i])
			}
			if err != nil {
				return "", err
			}
		}

		return strings.Join(media, ","), nil
	},
	ready: func(ctx context.Context, s *connector.Session, p *Post, reference string) (bool, error) {
		if len(p.Files) != 1 || p.Files[0].Kind != Video {
			return true, nil
		}
		answer, err := s.Ask(ctx, connector.LinkedinCall(s, "/videos/"+url.PathEscape(reference), ""))
		if err != nil {
			return false, err
		}
		switch connector.Plain(connector.At(answer, "status")) {
		case "AVAILABLE":
			return true, nil
		case "PROCESSING_FAILED":
			return false, refusal("media")
		}

		return false, nil
	},
	send: func(ctx context.Context, s *connector.Session, p *Post, reference string) (*Out, error) {
		body := map[string]any{
			"author": organization + p.Profile.ID, "commentary": littleText(p.Text), "visibility": "PUBLIC", "lifecycleState": "PUBLISHED",
			"distribution":              map[string]any{"feedDistribution": "MAIN_FEED", "targetEntities": []any{}, "thirdPartyDistributionChannels": []any{}},
			"isReshareDisabledByAuthor": false,
		}
		media := []any{}
		for i, id := range strings.FieldsFunc(reference, func(r rune) bool { return r == ',' }) {
			one := map[string]any{"id": id}
			if p.Files[i].Kind == Image && p.Files[i].Alt != "" {
				one["altText"] = p.Files[i].Alt
			}
			media = append(media, one)
		}
		switch len(media) {
		case 0:
		case 1:
			if title := p.Options["title"]; title != "" && p.Files[0].Kind == Video {
				media[0].(map[string]any)["title"] = title
			}
			body["content"] = map[string]any{"media": media[0]}
		default:
			body["content"] = map[string]any{"multiImage": map[string]any{"images": media}}
		}
		call := connector.LinkedinCall(s, "/posts", "")
		call.JSON = body
		answer, err := s.Once(ctx, call)
		if err != nil {
			return nil, err
		}
		id := answer.Header.Get("X-Restli-Id")
		if id == "" {
			return nil, connector.Fail(connector.Unexpected, "id")
		}

		return &Out{ID: id, URL: linkedinAddress(id)}, nil
	},
	look: func(ctx context.Context, s *connector.Session, p *Post, _ string, sent, _ time.Time) (Answer, *Out, error) {
		call := connector.LinkedinCall(s, "/posts", "author="+url.QueryEscape(organization+p.Profile.ID)+"&q=author&count=20&sortBy=CREATED")
		call.Header.Set("X-Restli-Method", "FINDER")
		list, err := s.Ask(ctx, call)
		if err != nil {
			return Unknown, nil, err
		}
		records, _ := connector.List(list, "elements")
		said := func(record any) string { return plainText(at("commentary")(record)) }
		found, out := listed(records, sent, p.Text, said, "createdAt", func(record any) *Out {
			id := at("id")(record)

			return &Out{ID: id, URL: linkedinAddress(id)}
		})

		return found, out, nil
	},
}

func linkedinAddress(id string) string {
	return "https://www.linkedin.com/feed/update/" + url.PathEscape(id)
}

func linkedinImage(ctx context.Context, s *connector.Session, p *Post, file *File) (string, error) {
	call := connector.LinkedinCall(s, "/images", "action=initializeUpload")
	call.JSON = map[string]any{"initializeUploadRequest": map[string]any{"owner": organization + p.Profile.ID}}
	answer, err := s.Ask(ctx, call)
	if err != nil {
		return "", err
	}
	id, to := at("value.image")(answer), at("value.uploadUrl")(answer)
	if id == "" || to == "" {
		return "", connector.Fail(connector.Unexpected, "uploadUrl")
	}
	_, err = s.Do(ctx, &connector.Call{URL: to, Method: http.MethodPut, Sign: s.Bearer, Upload: slice(file, 0, file.Bytes-1)})

	return id, err
}

func linkedinVideo(ctx context.Context, s *connector.Session, p *Post, file *File) (string, error) {
	call := connector.LinkedinCall(s, "/videos", "action=initializeUpload")
	call.JSON = map[string]any{"initializeUploadRequest": map[string]any{
		"owner": organization + p.Profile.ID, "fileSizeBytes": file.Bytes, "uploadCaptions": false, "uploadThumbnail": false,
	}}
	answer, err := s.Ask(ctx, call)
	if err != nil {
		return "", err
	}
	id := at("value.video")(answer)
	parts, _ := connector.List(answer, "value.uploadInstructions")
	if id == "" || len(parts) == 0 {
		return "", connector.Fail(connector.Unexpected, "uploadInstructions")
	}
	tags := make([]string, len(parts))
	for i, part := range parts {
		first, isFirst := connector.At(part, "firstByte").(int64)
		last, isLast := connector.At(part, "lastByte").(int64)
		if !isFirst || !isLast || first < 0 || last < first || last >= file.Bytes {
			return "", connector.Fail(connector.Unexpected, "uploadInstructions")
		}
		upload := slice(file, first, last)
		upload.Type = "application/octet-stream"
		answer, err := s.Do(ctx, &connector.Call{URL: at("uploadUrl")(part), Method: http.MethodPut, Upload: upload})
		if err != nil {
			return "", err
		}
		tags[i] = strings.Trim(answer.Header.Get("ETag"), `"`)
	}
	call = connector.LinkedinCall(s, "/videos", "action=finalizeUpload")
	call.JSON = map[string]any{"finalizeUploadRequest": map[string]any{
		"video": id, "uploadToken": at("value.uploadToken")(answer), "uploadedPartIds": tags,
	}}
	_, err = s.Do(ctx, call)

	return id, err
}

// The network reads some signs of a text as a mark: https://learn.microsoft.com/en-us/linkedin/marketing/community-management/shares/little-text-format
var (
	marks       = strings.NewReplacer(`\`, `\\`, "|", `\|`, "{", `\{`, "}", `\}`, "@", `\@`, "[", `\[`, "]", `\]`, "(", `\(`, ")", `\)`, "<", `\<`, ">", `\>`, "#", `\#`, "*", `\*`, "_", `\_`, "~", `\~`)
	ofHashtag   = regexp.MustCompile(`\{hashtag\|\\?#\|([^}]*)\}`)
	escapedSign = regexp.MustCompile(`\\(.)`)
)

func littleText(text string) string {
	var written strings.Builder
	from := 0
	for _, found := range hashtag.FindAllStringSubmatchIndex(text, -1) {
		word := found[2]
		written.WriteString(marks.Replace(text[from : word-1]))
		written.WriteString(`{hashtag|\#|` + marks.Replace(text[word:found[3]]) + `}`)
		from = found[3]
	}
	written.WriteString(marks.Replace(text[from:]))

	return written.String()
}

func plainText(little string) string {
	return escapedSign.ReplaceAllString(ofHashtag.ReplaceAllString(little, "#$1"), "$1")
}
