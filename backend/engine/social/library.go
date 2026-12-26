package social

import (
	"context"
	"net/url"
	"strings"
	"time"

	"app/engine/connector"
)

// Library is a place where people already have the pictures. Each one sees only what is of their
// own account there, and a copy of the chosen file stays here.
type Library struct {
	Name  string
	Title string
	Docs  string
	Login *connector.OAuth
	Limit []connector.Limit

	who  func(ctx context.Context, s *connector.Session) (*connector.Identity, error)
	list func(ctx context.Context, s *connector.Session, words, page string) (*Shelf, error)
	// from gives the request that brings the file. The kind is Image or Video.
	from func(ctx context.Context, s *connector.Session, id, kind string) (*connector.Call, error)
}

// Shelf is one page of a library.
type Shelf struct {
	Files []Found `json:"files"`
	Next  string  `json:"next"`
}

type Found struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Kinds []string `json:"kinds"` // what it may come as
	// Changed is when, as the library writes it.
	Changed string `json:"changed"`
	Pages   int64  `json:"pages,omitzero"`
}

var Libraries = []*Library{drive, canva}

func FindLibrary(name string) *Library {
	for _, library := range Libraries {
		if library.Name == name {
			return library
		}
	}

	return nil
}

func (l *Library) Who(ctx context.Context, s *connector.Session) (*connector.Identity, error) {
	return l.who(ctx, s)
}

func (l *Library) List(ctx context.Context, s *connector.Session, words, page string) (*Shelf, error) {
	return l.list(ctx, s, words, page)
}

func (l *Library) From(ctx context.Context, s *connector.Session, id, kind string) (*connector.Call, error) {
	return l.from(ctx, s, id, kind)
}

const driveAPI = "https://www.googleapis.com/drive/v3/files"

var drive = &Library{
	Name: "google_drive", Title: "Google Drive", Docs: "https://developers.google.com/drive/api/guides/search-files",
	Login: connector.GoogleLogin("google_drive", "https://www.googleapis.com/auth/drive.readonly"), Limit: minute,
	who: func(ctx context.Context, s *connector.Session) (*connector.Identity, error) {
		return connector.GoogleIdentity(ctx, s)
	},
	list: func(ctx context.Context, s *connector.Session, words, page string) (*Shelf, error) {
		question := "trashed = false and (mimeType = 'image/jpeg' or mimeType = 'image/png' or mimeType = 'video/mp4' or mimeType = 'video/quicktime')"
		if words != "" {
			question += " and name contains '" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(words) + "'"
		}
		query := url.Values{
			"q": {question}, "pageSize": {"50"}, "orderBy": {"modifiedTime desc"}, "supportsAllDrives": {"true"}, "includeItemsFromAllDrives": {"true"},
			"fields": {"nextPageToken,files(id,name,mimeType,modifiedTime)"},
		}
		if page != "" {
			query.Set("pageToken", page)
		}
		answer, err := s.Ask(ctx, &connector.Call{URL: s.Base(driveAPI), Query: query, Sign: s.Bearer})
		if err != nil {
			return nil, err
		}
		shelf := &Shelf{Files: []Found{}, Next: at("nextPageToken")(answer)}
		files, _ := connector.List(answer, "files")
		for _, file := range files {
			kind := Image
			if strings.HasPrefix(at("mimeType")(file), "video/") {
				kind = Video
			}
			shelf.Files = append(shelf.Files, Found{ID: at("id")(file), Name: at("name")(file), Kinds: []string{kind}, Changed: at("modifiedTime")(file)})
		}

		return shelf, nil
	},
	from: func(_ context.Context, s *connector.Session, id, _ string) (*connector.Call, error) {
		return &connector.Call{URL: s.Base(driveAPI) + "/" + url.PathEscape(id), Query: url.Values{"alt": {"media"}, "supportsAllDrives": {"true"}}, Sign: s.Bearer}, nil
	},
}

const canvaAPI = "https://api.canva.com/rest/v1"

var canva = &Library{
	Name: "canva", Title: "Canva", Docs: "https://www.canva.dev/docs/connect/",
	Login: &connector.OAuth{
		App: "canva", Authorize: "https://www.canva.com/api/oauth/authorize", Token: canvaAPI + "/oauth/token",
		Scopes: []string{"design:meta:read", "design:content:read"}, PKCE: true, Basic: true,
	},
	Limit: minute,
	who: func(context.Context, *connector.Session) (*connector.Identity, error) {
		return &connector.Identity{Name: "Canva"}, nil // its name takes one more permission
	},
	list: func(ctx context.Context, s *connector.Session, words, page string) (*Shelf, error) {
		query := url.Values{"limit": {"50"}, "sort_by": {"modified_descending"}}
		if words != "" {
			query = url.Values{"limit": {"50"}, "query": {words}}
		}
		if page != "" {
			query.Set("continuation", page)
		}
		answer, err := s.Ask(ctx, &connector.Call{URL: s.Base(canvaAPI) + "/designs", Query: query, Sign: s.Bearer})
		if err != nil {
			return nil, err
		}
		shelf := &Shelf{Files: []Found{}, Next: at("continuation")(answer)}
		designs, _ := connector.List(answer, "items")
		for _, design := range designs {
			found := Found{ID: at("id")(design), Name: at("title")(design), Kinds: []string{Image, Video}}
			if seconds, ok := connector.At(design, "updated_at").(int64); ok {
				found.Changed = time.Unix(seconds, 0).UTC().Format(time.RFC3339)
			}
			found.Pages, _ = connector.At(design, "page_count").(int64)
			shelf.Files = append(shelf.Files, found)
		}

		return shelf, nil
	},
	// A design is only a file after an export, which takes the first page of a picture.
	from: func(ctx context.Context, s *connector.Session, id, kind string) (*connector.Call, error) {
		format := map[string]any{"type": "jpg", "quality": 95, "pages": []int{1}}
		if kind == Video {
			format = map[string]any{"type": "mp4", "quality": "horizontal_1080p"}
		}
		job, err := s.Ask(ctx, &connector.Call{URL: s.Base(canvaAPI) + "/exports", JSON: map[string]any{"design_id": id, "format": format}, Sign: s.Bearer})
		if err != nil {
			return nil, err
		}
		err = until(ctx, s, func() (bool, error) {
			switch at("job.status")(job) {
			case "success":
				return true, nil
			case "failed":
				return false, refusal(at("job.error.code")(job))
			}
			var err error
			job, err = s.Ask(ctx, &connector.Call{URL: s.Base(canvaAPI) + "/exports/" + url.PathEscape(at("job.id")(job)), Sign: s.Bearer})

			return err == nil && at("job.status")(job) == "success", err
		})
		if err != nil {
			return nil, err
		}
		address := at("job.urls.0")(job)
		if address == "" {
			return nil, connector.Fail(connector.Unexpected, "urls")
		}

		return &connector.Call{URL: address, File: true}, nil
	},
}
