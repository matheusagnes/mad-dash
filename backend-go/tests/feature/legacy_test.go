package feature_test

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	laravel "go.laravel.com"

	"app/bootstrap"
)

// front starts the server with every request going to php.
func front(t *testing.T, php http.HandlerFunc) *httptest.Server {
	t.Helper()
	legacy := httptest.NewServer(php)
	t.Cleanup(legacy.Close)
	t.Setenv("LEGACY_URL", legacy.URL)
	t.Setenv("APP_ENV", "production")
	t.Setenv("APP_URL", "https://analytics.example.com")
	t.Setenv("APP_KEY", "base64:MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDE=")

	app, err := laravel.New(bootstrap.Options())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close() })
	server := httptest.NewServer(app)
	t.Cleanup(server.Close)

	return server
}

func TestPHPReceivesTheRequestAsItWasSent(t *testing.T) {
	large := make([]byte, 20<<20)
	rand.Read(large)

	for name, request := range map[string]struct{ method, path, contentType, body string }{
		"untrimmed json": {"POST", "/api/v1/datasources/1/row-policy?x=%2F&x=a+b", "application/json", `{"key":"  spaced ","empty":"","big":1.0e+25}`},
		"spoofed method": {"POST", "/api/v1/nowhere", "application/x-www-form-urlencoded", "_method=DELETE&name=+x+"},
		"encoded path":   {"DELETE", "/api/v1/files/a%2Fb/..%2Fc", "", ""},
		"options":        {"OPTIONS", "/api/v1/nowhere", "", ""},
		"large upload":   {"POST", "/api/v1/nowhere/files", "multipart/form-data; boundary=x", string(large)},
		"root":           {"GET", "/", "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			server := front(t, func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				if r.Method != request.method || r.RequestURI != request.path {
					t.Errorf("PHP got %s %s", r.Method, r.RequestURI)
				}
				if !bytes.Equal(body, []byte(request.body)) {
					t.Errorf("PHP got another body: %d bytes, %.80q", len(body), body)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer 1|secret" {
					t.Errorf("PHP got Authorization %q", got)
				}
				if r.Host != "studio.example.test" || r.Header.Get("X-Forwarded-For") == "" {
					t.Errorf("PHP got host %q and headers %v", r.Host, r.Header)
				}
				w.Header().Set("Access-Control-Allow-Origin", "https://customer.example")
				w.Header().Add("Set-Cookie", "a=1")
				w.WriteHeader(http.StatusTeapot)
				w.Write([]byte(`{"slash":"\/","empty":[]}`))
			})

			r, _ := http.NewRequest(request.method, server.URL+request.path, strings.NewReader(request.body))
			r.Host = "studio.example.test"
			r.Header.Set("Authorization", "Bearer 1|secret")
			if request.contentType != "" {
				r.Header.Set("Content-Type", request.contentType)
			}
			res, err := http.DefaultClient.Do(r)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			body, _ := io.ReadAll(res.Body)

			if res.StatusCode != http.StatusTeapot || string(body) != `{"slash":"\/","empty":[]}` {
				t.Errorf("the client got %d %s", res.StatusCode, body)
			}
			if origins := res.Header.Values("Access-Control-Allow-Origin"); len(origins) != 1 || res.Header.Get("Set-Cookie") != "a=1" {
				t.Errorf("the client got headers %v", res.Header)
			}
			for _, added := range []string{"X-Frame-Options", "X-Content-Type-Options"} {
				if res.Header.Get(added) != "" {
					t.Errorf("the front added %s", added)
				}
			}
		})
	}
}

func TestAStreamedAnswerArrivesWhileItIsWritten(t *testing.T) {
	read := make(chan struct{})
	server := front(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: first\n\n")
		w.(http.Flusher).Flush()
		<-read
		io.WriteString(w, "data: second\n\n")
	})

	res, err := http.Post(server.URL+"/api/v1/nowhere", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	lines := bufio.NewReader(res.Body)
	if line, _ := lines.ReadString('\n'); line != "data: first\n" {
		t.Fatalf("got %q first", line)
	}
	close(read)
	if rest, _ := io.ReadAll(lines); !strings.Contains(string(rest), "second") {
		t.Fatalf("got %q after it", rest)
	}
}

func TestPHPBeingDownIsABadGateway(t *testing.T) {
	server := front(t, func(w http.ResponseWriter, r *http.Request) { panic(http.ErrAbortHandler) })

	res, err := http.Get(server.URL + "/api/v1/nowhere")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusBadGateway {
		t.Fatalf("got %d", res.StatusCode)
	}
}

func TestDirectoriesAreNotAnsweredByPHP(t *testing.T) {
	t.Setenv("DATABASE_URL", "sqlite::memory:")
	t.Setenv("CACHE_STORE", "array")
	server := front(t, func(_ http.ResponseWriter, r *http.Request) { t.Errorf("PHP got %s", r.RequestURI) })
	response, err := http.Get(server.URL + "/scim/v2/Users")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized || response.Header.Get("Content-Type") != "application/scim+json" {
		t.Errorf("got %d in %s", response.StatusCode, response.Header.Get("Content-Type"))
	}
}
