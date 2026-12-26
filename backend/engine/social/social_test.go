package social

import (
	"bytes"
	"context"
	"encoding/json/v2"

	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"app/engine/connector"
	"app/engine/network"
)

var (
	sent = time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)
	soon = sent.Add(time.Minute)
	late = sent.Add(time.Hour)
)

// fake is a network. It answers by method and path, and remembers what it was asked.
type fake struct {
	*httptest.Server
	t       *testing.T
	mu      sync.Mutex
	asked   []string
	bodies  []string
	answers map[string]any // text, a status, or a function
}

func serve(t *testing.T, answers map[string]any) *fake {
	t.Helper()
	f := &fake{t: t, answers: answers}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		defer f.mu.Unlock()
		name := r.Method + " " + r.URL.Path
		f.asked, f.bodies = append(f.asked, name), append(f.bodies, r.URL.RawQuery+" "+string(body))
		switch answer := f.answers[name].(type) {
		case string:
			fmt.Fprint(w, strings.ReplaceAll(answer, "{url}", f.URL))
		case int:
			w.WriteHeader(answer)
			fmt.Fprint(w, `{}`)
		case func(http.ResponseWriter, *http.Request, string):
			answer(w, r, string(body))
		default:
			t.Errorf("nobody expected %s", name)
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	t.Cleanup(f.Close)

	return f
}

func (f *fake) session() *connector.Session {
	client := network.ClientForSecrets(&network.Guard{}, 5*time.Second, 1<<20)
	s := &connector.Session{HTTP: client, Secrets: client, Token: "t0ken", Sleep: func(context.Context, time.Duration) error { return nil }, Bases: map[string]string{}}
	for _, base := range []string{
		"https://graph.facebook.com/v27.0", rupload, "https://graph.threads.com/v1.0", tiktokAPI, "https://api.linkedin.com/rest", youtubeAPI, pinterestAPI,
		businessAccounts, businessLocations, businessPosts, driveAPI, canvaAPI,
	} {
		s.Bases[base] = f.URL
	}
	s.Bases[youtubeUpload] = f.URL + "/upload"

	return s
}

func (f *fake) count(name string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	total := 0
	for _, one := range f.asked {
		if one == name {
			total++
		}
	}

	return total
}

func (f *fake) body(name string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if i := slices.Index(f.asked, name); i >= 0 {
		return f.bodies[i]
	}

	return ""
}

type opened struct{ *bytes.Reader }

func (opened) Close() error { return nil }

func holding(kind, content string) File {
	file := File{
		Kind: kind, Type: "image/jpeg", Bytes: int64(len(content)), Width: 1080, Height: 1080, Address: "https://studio.example/file.jpg", Alt: "A cake",
		Open: func() (io.ReadSeekCloser, error) { return opened{bytes.NewReader([]byte(content))}, nil },
	}
	if kind == Video {
		file.Type, file.Seconds, file.Height, file.Address, file.Alt = "video/mp4", 20, 1920, "https://studio.example/file.mp4", ""
	}

	return file
}

// lose takes the request and hangs up, as a network whose answer is lost.
func lose(w http.ResponseWriter, _ *http.Request, _ string) { panic(http.ErrAbortHandler) }

type oneOf struct {
	post    *Post
	answers map[string]any
	// publishes is the request after which the post is there.
	publishes string
	id, url   string
	has       []string // in the body of what publishes
	// found and not are the answers of the network about a post that is there, and that is not.
	found map[string]any
	not   map[string]any
	// says is what it tells of one that is not: proof, or nothing.
	says Answer
}

func each() map[string]oneOf {
	page := Profile{ID: "77", Name: "Bakery"}

	return map[string]oneOf{
		"instagram": {
			post: &Post{Profile: page, Kind: Feed, Text: "Fresh bread", Files: []File{holding(Image, "a"), holding(Image, "b")}},
			answers: map[string]any{
				"POST /77/media": `{"id": "c1"}`, "GET /c1": `{"status_code": "FINISHED"}`, "POST /77/media_publish": `{"id": "m1"}`, "GET /m1": `{"permalink": "https://instagram.example/p/1"}`,
			},
			publishes: "POST /77/media_publish", id: "m1", url: "https://instagram.example/p/1", has: []string{"creation_id=c1"},
			found: map[string]any{"GET /c1": `{"status_code": "PUBLISHED"}`, "GET /77/media": `{"data": [{"id": "m1", "caption": "Fresh bread", "permalink": "https://instagram.example/p/1", "timestamp": "2027-01-10T12:00:03+0000"}]}`},
			not:   map[string]any{"GET /c1": `{"status_code": "FINISHED"}`}, says: NotOut,
		},
		"facebook": {
			post: &Post{Profile: page, Kind: Feed, Text: "Fresh bread", Files: []File{holding(Image, "a")}},
			answers: map[string]any{
				"GET /77": `{"access_token": "page-t0ken"}`, "POST /77/photos": `{"id": "p1"}`, "POST /77/feed": `{"id": "77_1"}`,
			},
			publishes: "POST /77/feed", id: "77_1", url: "https://www.facebook.com/77_1", has: []string{"message=Fresh+bread", "p1"},
			found: map[string]any{"GET /77/published_posts": `{"data": [{"id": "77_1", "message": "Fresh bread", "permalink_url": "https://www.facebook.com/77_1", "created_time": "2027-01-10T12:00:03+0000"}]}`},
			not:   map[string]any{"GET /77/published_posts": `{"data": [{"id": "77_0", "message": "Fresh bread", "created_time": "2027-01-09T12:00:03+0000"}]}`}, says: Unknown,
		},
		"threads": {
			post:      &Post{Profile: page, Kind: Feed, Text: "Fresh bread"},
			answers:   map[string]any{"POST /77/threads": `{"id": "c1"}`, "GET /c1": `{"status": "FINISHED"}`, "POST /77/threads_publish": `{"id": "m1"}`, "GET /m1": `{"permalink": "https://threads.example/1"}`},
			publishes: "POST /77/threads_publish", id: "m1", url: "https://threads.example/1", has: []string{"creation_id=c1"},
			found: map[string]any{"GET /c1": `{"status": "PUBLISHED"}`, "GET /77/threads": `{"data": [{"id": "m1", "text": "Fresh bread", "permalink": "https://threads.example/1", "timestamp": "2027-01-10T12:00:03+0000"}]}`},
			not:   map[string]any{"GET /c1": `{"status": "EXPIRED"}`}, says: NotOut,
		},
		"linkedin": {
			post: &Post{Profile: page, Kind: Feed, Text: "Fresh bread (today) #bakery", Files: []File{holding(Image, "a")}},
			answers: map[string]any{
				"POST /images": `{"value": {"image": "urn:li:image:1", "uploadUrl": "{url}/put"}}`, "PUT /put": 201,
				"POST /posts": func(w http.ResponseWriter, _ *http.Request, _ string) {
					w.Header().Set("X-Restli-Id", "urn:li:share:1")
					w.WriteHeader(http.StatusCreated)
				},
			},
			publishes: "POST /posts", id: "urn:li:share:1", url: "https://www.linkedin.com/feed/update/urn:li:share:1",
			has:   []string{`"commentary":"Fresh bread \\(today\\) {hashtag|\\#|bakery}"`, `"author":"urn:li:organization:77"`, "urn:li:image:1", "A cake"},
			found: map[string]any{"GET /posts": `{"elements": [{"id": "urn:li:share:1", "commentary": "Fresh bread \\(today\\) {hashtag|\\#|bakery}", "createdAt": 1799582403000}]}`},
			not:   map[string]any{"GET /posts": `{"elements": []}`}, says: Unknown,
		},
		"youtube": {
			post: &Post{Profile: page, Kind: Feed, Text: "How we bake", Files: []File{holding(Video, "0123456789")}, Options: map[string]string{"title": "Bread", "privacy": "public", "madeForKids": "false"}},
			answers: map[string]any{
				"POST /upload": func(w http.ResponseWriter, r *http.Request, _ string) {
					w.Header().Set("Location", "http://"+r.Host+"/session")
				},
				"PUT /session": `{"id": "v1"}`,
			},
			publishes: "PUT /session", id: "v1", url: "https://www.youtube.com/watch?v=v1", has: []string{"0123456789"},
			found: map[string]any{"PUT /session": `{"id": "v1"}`}, not: map[string]any{"PUT /session": 308}, says: NotOut,
		},
		"pinterest": {
			post:      &Post{Profile: page, Kind: Feed, Text: "Fresh bread", Files: []File{holding(Image, "abc")}, Options: map[string]string{"board": "9"}},
			answers:   map[string]any{"POST /pins": `{"id": "p1"}`},
			publishes: "POST /pins", id: "p1", url: "https://www.pinterest.com/pin/p1/", has: []string{`"board_id":"9"`, `"data":"YWJj"`, `"alt_text":"A cake"`},
			found: map[string]any{"GET /boards/9/pins": `{"items": [{"id": "p1", "description": "Fresh bread", "created_at": "2027-01-10T12:00:03"}]}`},
			not:   map[string]any{"GET /boards/9/pins": `{"items": []}`}, says: Unknown,
		},
		"google_business": {
			post:      &Post{Profile: Profile{ID: "accounts/1/locations/2"}, Kind: Feed, Text: "Fresh bread", Options: map[string]string{"button": "CALL"}},
			answers:   map[string]any{"POST /accounts/1/locations/2/localPosts": `{"name": "accounts/1/locations/2/localPosts/3", "state": "LIVE", "searchUrl": "https://google.example/3"}`},
			publishes: "POST /accounts/1/locations/2/localPosts", id: "accounts/1/locations/2/localPosts/3", url: "https://google.example/3", has: []string{`"summary":"Fresh bread"`, `"actionType":"CALL"`},
			found: map[string]any{"GET /accounts/1/locations/2/localPosts": `{"localPosts": [{"name": "accounts/1/locations/2/localPosts/3", "summary": "Fresh bread", "searchUrl": "https://google.example/3", "createTime": "2027-01-10T12:00:03Z"}]}`},
			not:   map[string]any{"GET /accounts/1/locations/2/localPosts": `{}`}, says: Unknown,
		},
	}
}

func TestEachNetworkPublishesOnce(t *testing.T) {
	for name, one := range each() {
		t.Run(name, func(t *testing.T) {
			f := serve(t, one.answers)
			n, s := Find(name), f.session()
			if problems := n.Check(one.post); len(problems) > 0 {
				t.Fatal(problems)
			}
			reference, err := n.Prepare(t.Context(), s, one.post)
			if err != nil {
				t.Fatal(err)
			}
			if ready, err := n.Ready(t.Context(), s, one.post, reference); !ready || err != nil {
				t.Fatal(ready, err)
			}
			if f.count(one.publishes) != 0 {
				t.Fatal("it was published before anybody sent it")
			}
			out, err := n.Send(t.Context(), s, one.post, reference)
			if err != nil || out.ID != one.id || out.URL != one.url {
				t.Fatal(out, err)
			}
			if f.count(one.publishes) != 1 {
				t.Errorf("published %d times", f.count(one.publishes))
			}
			for _, words := range one.has {
				if !strings.Contains(f.body(one.publishes), words) {
					t.Errorf("%s is not in %s", words, f.body(one.publishes))
				}
			}
		})
	}
}

// What was sent and had no answer is asked for, and never sent again, whatever the error was.
func TestALostAnswerIsAskedAndNotSentAgain(t *testing.T) {
	for name, one := range each() {
		for what, answer := range map[string]any{
			"hung up": lose, "out": http.StatusServiceUnavailable, "broken": `{"id": `, "strange": `{}`,
		} {
			t.Run(name+" "+what, func(t *testing.T) {
				f := serve(t, one.answers)
				n, s := Find(name), f.session()
				reference, err := n.Prepare(t.Context(), s, one.post)
				if err != nil {
					t.Fatal(err)
				}
				before := f.count(one.publishes)
				f.answers[one.publishes] = answer
				out, err := n.Send(t.Context(), s, one.post, reference)
				if err == nil || out != nil || Refused(err) {
					t.Fatalf("%v %v: nobody knows whether it is out", out, err)
				}
				if f.count(one.publishes) != before+1 {
					t.Errorf("sent %d times", f.count(one.publishes)-before)
				}

				for path, given := range one.found {
					f.answers[path] = given
				}
				answer, found, err := n.Look(t.Context(), s, one.post, reference, sent, soon)
				if answer != IsOut || err != nil || found.ID != one.id && found.ID != "" {
					t.Errorf("%v %v %v: it is there", answer, found, err)
				}
				for path, given := range one.not {
					f.answers[path] = given
				}
				if answer, _, _ := n.Look(t.Context(), s, one.post, reference, sent, late); answer != one.says {
					t.Errorf("%v, and not %v, for one that is not there", answer, one.says)
				}
			})
		}
	}
}

func TestARefusalIsNotALostAnswer(t *testing.T) {
	for name, one := range each() {
		for status, code := range map[int]string{http.StatusBadRequest: connector.Rejected, http.StatusForbidden: connector.Forbidden, http.StatusTooManyRequests: connector.Limited, http.StatusUnauthorized: connector.Unauthorized} {
			t.Run(fmt.Sprint(name, " ", status), func(t *testing.T) {
				f := serve(t, one.answers)
				n, s := Find(name), f.session()
				reference, err := n.Prepare(t.Context(), s, one.post)
				if err != nil {
					t.Fatal(err)
				}
				f.answers[one.publishes] = status
				_, err = n.Send(t.Context(), s, one.post, reference)
				if !Refused(err) || !connector.Is(err, code) || f.count(one.publishes) != 1 {
					t.Errorf("%v, sent %d times", err, f.count(one.publishes))
				}
			})
		}
	}
}

// An access that ended is the one thing after which the request goes again: the network said that it
// did nothing.
func TestAnAccessThatEndedIsRenewedInTheMiddle(t *testing.T) {
	one := each()["pinterest"]
	f := serve(t, map[string]any{"POST /pins": func(w http.ResponseWriter, r *http.Request, _ string) {
		if r.Header.Get("Authorization") != "Bearer another" {
			w.WriteHeader(http.StatusUnauthorized)

			return
		}
		fmt.Fprint(w, `{"id": "p1"}`)
	}})
	s := f.session()
	s.Renew = func(context.Context) (string, error) { return "another", nil }
	if out, err := pinterest.Send(t.Context(), s, one.post, ""); err != nil || out.ID != "p1" || f.count("POST /pins") != 2 {
		t.Error(out, err, f.asked)
	}
}

func TestTikTokTakesTheVideoInPartsAndSaysLaterHowItWent(t *testing.T) {
	video := holding(Video, strings.Repeat("x", 21_000_000))
	post := &Post{Kind: Feed, Text: "Bread", Files: []File{video}, Options: map[string]string{"privacy": "SELF_ONLY", "comments": "true"}}
	f := serve(t, map[string]any{
		"POST /post/publish/creator_info/query/": `{"data": {"privacy_level_options": ["SELF_ONLY"], "max_video_post_duration_sec": 60}, "error": {"code": "ok"}}`,
		"POST /post/publish/video/init/":         `{"data": {"publish_id": "x1", "upload_url": "{url}/put"}, "error": {"code": "ok"}}`,
		"PUT /put":                               206,
		"POST /post/publish/status/fetch/":       `{"data": {"status": "PROCESSING_UPLOAD"}, "error": {"code": "ok"}}`,
	})
	s := f.session()
	reference, err := tiktok.Prepare(t.Context(), s, post)
	if err != nil || f.count("PUT /put") != 0 {
		t.Fatal(err)
	}
	for _, words := range []string{`"chunk_size":10000000`, `"total_chunk_count":2`, `"disable_comment":false`, `"disable_duet":true`, `"privacy_level":"SELF_ONLY"`} {
		if !strings.Contains(f.body("POST /post/publish/video/init/"), words) {
			t.Error(words, f.body("POST /post/publish/video/init/"))
		}
	}
	out, err := tiktok.Send(t.Context(), s, post, reference)
	if err != nil || !out.Later || f.count("PUT /put") != 2 {
		t.Fatal(out, err, f.count("PUT /put"))
	}
	if answer, _, err := tiktok.Look(t.Context(), s, post, out.ID, sent, soon); answer != Unknown || err != nil {
		t.Error(answer, err)
	}
	f.answers["POST /post/publish/status/fetch/"] = `{"data": {"status": "PUBLISH_COMPLETE", "publicaly_available_post_id": [123]}, "error": {"code": "ok"}}`
	if answer, found, err := tiktok.Look(t.Context(), s, post, out.ID, sent, soon); answer != IsOut || err != nil || found.ID != "123" {
		t.Error(answer, found, err)
	}
	f.answers["POST /post/publish/status/fetch/"] = `{"data": {"status": "FAILED", "fail_reason": "file_format_check_failed"}, "error": {"code": "ok"}}`
	if answer, _, err := tiktok.Look(t.Context(), s, post, out.ID, sent, soon); answer != NotOut || connector.FailureOf(err).Reason != "file_format_check_failed" {
		t.Error(answer, err)
	}

	// The creator does not let everybody see it any more.
	post.Options["privacy"] = "PUBLIC_TO_EVERYONE"
	if _, err := tiktok.Prepare(t.Context(), s, post); !connector.Is(err, connector.Rejected) {
		t.Error(err)
	}
	// A refusal comes with the status of one that went well.
	photos := &Post{Kind: Photos, Files: []File{holding(Image, "a")}, Options: map[string]string{"privacy": "SELF_ONLY"}}
	f.answers["POST /post/publish/content/init/"] = `{"data": {}, "error": {"code": "url_ownership_unverified"}}`
	if _, err := tiktok.Send(t.Context(), s, photos, ""); !Refused(err) {
		t.Error(err)
	}
}

func TestAVideoThatTheNetworkCannotUseIsRefusedBeforeItIsSent(t *testing.T) {
	post := &Post{Profile: Profile{ID: "77"}, Kind: Reel, Files: []File{holding(Video, "x")}}
	f := serve(t, map[string]any{"POST /77/media": `{"id": "c1"}`, "GET /c1": `{"status_code": "ERROR"}`})
	reference, err := instagram.Prepare(t.Context(), f.session(), post)
	if err != nil || !strings.Contains(f.body("POST /77/media"), "media_type=REELS") {
		t.Fatal(err)
	}
	if ready, err := instagram.Ready(t.Context(), f.session(), post, reference); ready || !connector.Is(err, connector.Rejected) {
		t.Error(ready, err)
	}
}

func TestWhatANetworkTakes(t *testing.T) {
	photo, video := holding(Image, "a"), holding(Video, "b")
	wide := photo
	wide.Width = 3000
	long := video
	long.Seconds = 1000
	for what, one := range map[string]struct {
		network string
		post    Post
		wanted  string
	}{
		"nothing":                  {"threads", Post{Kind: Feed}, "text required"},
		"only words":               {"threads", Post{Kind: Feed, Text: "Bread"}, ""},
		"an emoji is four letters": {"threads", Post{Kind: Feed, Text: strings.Repeat("🍞", 126)}, "text long"},
		"too many links":           {"threads", Post{Kind: Feed, Text: strings.Repeat("https://a.example ", 6)}, "text links"},
		"no picture":               {"instagram", Post{Kind: Feed, Text: "Bread"}, "files few"},
		"a long caption":           {"instagram", Post{Kind: Feed, Text: strings.Repeat("é", 2201), Files: []File{photo}}, "text long"},
		"many hashtags":            {"instagram", Post{Kind: Feed, Text: strings.Repeat("#pão ", 31), Files: []File{photo}}, "text hashtags"},
		"a wide picture":           {"instagram", Post{Kind: Feed, Files: []File{wide}}, "files wide"},
		"a video that is a reel":   {"instagram", Post{Kind: Feed, Files: []File{video}}, "files reel"},
		"a long reel":              {"instagram", Post{Kind: Reel, Files: []File{long}}, "files lasting"},
		"a story with words":       {"instagram", Post{Kind: Story, Text: "Bread", Files: []File{photo}}, "text no_text"},
		"no kind of it":            {"youtube", Post{Kind: Story}, "kind kind"},
		"a picture as a video":     {"youtube", Post{Kind: Feed, Files: []File{photo}, Options: map[string]string{"title": "a", "privacy": "public", "madeForKids": "false"}}, "files no_image"},
		"nothing chosen":           {"youtube", Post{Kind: Feed, Files: []File{video}}, "title required, privacy required, madeForKids required"},
		"another choice":           {"youtube", Post{Kind: Feed, Files: []File{video}, Options: map[string]string{"title": "a <b>", "privacy": "friends", "madeForKids": "no"}}, "privacy choice, madeForKids choice, title angles"},
		"a link that is a script":  {"facebook", Post{Kind: Feed, Text: "a", Options: map[string]string{"link": "javascript:alert(1)"}}, "link link"},
		"a link beside a picture":  {"facebook", Post{Kind: Feed, Text: "a", Files: []File{photo}, Options: map[string]string{"link": "https://a.example"}}, "link with_files"},
		"an option of another":     {"facebook", Post{Kind: Feed, Text: "a", Options: map[string]string{"board": "1"}}, "board unknown"},
		"a button to nowhere":      {"google_business", Post{Kind: Feed, Text: "a", Options: map[string]string{"button": "SHOP"}}, "link required"},
		"a hidden advertisement":   {"tiktok", Post{Kind: Feed, Files: []File{video}, Options: map[string]string{"privacy": "SELF_ONLY", "paidPartnership": "true"}}, "privacy partnership"},
		"pictures and videos":      {"facebook", Post{Kind: Feed, Files: []File{photo, video}}, "files mixed"},
	} {
		var found []string
		for _, problem := range Find(one.network).Check(&one.post) {
			found = append(found, problem.Field+" "+problem.Code)
		}
		if got := strings.Join(found, ", "); got != one.wanted {
			t.Errorf("%s: %q, and not %q", what, got, one.wanted)
		}
	}
}

func TestEveryNetworkIsDescribed(t *testing.T) {
	apps := map[string]bool{}
	for _, service := range connector.All {
		if login := service.Spec().Auth.OAuth; login != nil {
			apps[login.App] = true
		}
	}
	for _, n := range All {
		if apps[n.Login.App] {
			t.Errorf("%s publishes with the app that reads", n.Name)
		}
		if n.Login.Longer == nil && strings.HasPrefix(n.Login.App, "meta") || !strings.HasPrefix(n.Docs, "https://") || len(n.Rules) == 0 || n.who == nil || n.profiles == nil || n.send == nil || n.look == nil {
			t.Errorf("%s is not whole", n.Name)
		}
		if _, err := json.Marshal([]any{n.Rules, n.Fields}); err != nil {
			t.Error(n.Name, err)
		}
	}
}

func TestLittleTextComesBackAsItWas(t *testing.T) {
	for _, text := range []string{"Bread (today) #bakery", `a_b*c~d\e|f {g} [h] <i> @j`, "#one#two #três, end", "a&#38; b"} {
		if again := plainText(littleText(text)); again != text {
			t.Errorf("%q came back as %q", text, again)
		}
	}
}

func TestLibraries(t *testing.T) {
	f := serve(t, map[string]any{
		"GET /": `{"files": [{"id": "f1", "name": "Cake.jpg", "mimeType": "image/jpeg"}, {"id": "f2", "name": "Cake.mp4", "mimeType": "video/mp4"}], "nextPageToken": "n"}`, "GET /f1": "picture",
		"GET /designs": `{"items": [{"id": "d1", "title": "Menu", "updated_at": 1799582403, "page_count": 3}]}`, "POST /exports": `{"job": {"id": "e1", "status": "in_progress"}}`,
		"GET /exports/e1": `{"job": {"id": "e1", "status": "success", "urls": ["{url}/file"]}}`, "GET /file": "design",
	})
	s := f.session()
	shelf, err := drive.List(t.Context(), s, "it's", "")
	if err != nil || len(shelf.Files) != 2 || shelf.Files[1].Kinds[0] != Video || shelf.Next != "n" || !strings.Contains(f.body("GET /"), `it%5C%27s`) {
		t.Error(shelf, err, f.body("GET /"))
	}
	for library, wanted := range map[*Library]string{drive: "picture", canva: "design"} {
		id := map[*Library]string{drive: "f1", canva: "d1"}[library]
		call, err := library.From(t.Context(), s, id, Image)
		if err != nil {
			t.Fatal(err)
		}
		var brought bytes.Buffer
		if err := s.Bring(t.Context(), call, &brought); err != nil || brought.String() != wanted {
			t.Error(brought.String(), err)
		}
	}
	if _, err := canva.List(t.Context(), s, "", ""); err != nil {
		t.Error(err)
	}
	f.answers["GET /exports/e1"] = `{"job": {"id": "e1", "status": "failed", "error": {"code": "license_required"}}}`
	if _, err := canva.From(t.Context(), s, "d1", Image); connector.FailureOf(err) == nil || connector.FailureOf(err).Reason != "license_required" {
		t.Error(err)
	}
}
