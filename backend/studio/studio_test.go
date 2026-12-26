package studio_test

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/services"
	"app/studio"
)

var script = strings.Repeat("let sales = 1\n", 200)

func built(t *testing.T) (directory string, server *httptest.Server) {
	t.Helper()
	directory = filepath.Join(t.TempDir(), "frontend")
	var smaller bytes.Buffer
	writer := gzip.NewWriter(&smaller)
	io.WriteString(writer, script)
	writer.Close()
	for name, text := range map[string]string{
		"index.html": "the studio", "embed.html": "the embed", "embed-demo.html": "the demo", "inside.html": "the pages", "frame.html": "the frame", "code.html": "the code", "public.html": "the link", "favicon.svg": "<svg/>",
		"assets/app-1.js": script, "assets/app-1.js.gz": smaller.String(), "../secret.txt": "a secret",
	} {
		path := filepath.Join(directory, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	app, err := laravel.New(laravel.Options{
		Env:      config.NewEnv(map[string]string{"APP_KEY": "base64:" + strings.Repeat("A", 43) + "=", "APP_URL": "http://localhost:8000", "MD_ALLOWED_SITES": "cdn.example.com"}),
		Services: laravel.BuildServices(services.New),
		Routes: laravel.Routes{Bare: func(route *routing.Router, _ *config.Config) {
			route.Fallback(studio.Handler(directory))
		}},
		Middleware: func(m *laravel.Middleware, _ *config.Config) { m.Global = nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close() })
	server = httptest.NewServer(app)
	t.Cleanup(server.Close)

	return directory, server
}

func get(t *testing.T, server *httptest.Server, path string, headers ...string) (*http.Response, string) {
	t.Helper()
	r, err := http.NewRequest(http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.URL.Opaque = path // as it is, with its dots
	r.Header.Set("Accept-Encoding", "identity")
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	response, err := http.DefaultTransport.RoundTrip(r)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}

	return response, string(body)
}

func TestEachAddressGetsItsPage(t *testing.T) {
	_, server := built(t)
	for path, want := range map[string]string{
		"/": "the studio", "/index.html": "the studio", "/dashboards/12/edit": "the studio", "/p": "the studio",
		"/embed.html": "the embed", "/inside.html": "the pages", "/p/a-token": "the link", "/p/a-token/": "the link", "/p/posts/a-token": "the link", "/public.html": "the link",
		"/favicon.svg": "<svg/>", "/assets/app-1.js": script,
		"/../secret.txt": "the studio", "/%2e%2e/secret.txt": "the studio", "/assets/..%2f..%2fsecret.txt": "the studio",
	} {
		response, body := get(t, server, path)
		if response.StatusCode != http.StatusOK || body != want {
			t.Errorf("%s: got %d %.40q, want %.40q", path, response.StatusCode, body, want)
		}
		if response.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: the browser may guess what it is", path)
		}
	}
}

func TestPicturesAndPagesComeFromTheAllowedSitesOnly(t *testing.T) {
	_, server := built(t)
	for _, path := range []string{"/", "/embed.html", "/p/a-token"} {
		response, _ := get(t, server, path)
		if policy := response.Header.Get("Content-Security-Policy"); !strings.Contains(policy, "; img-src 'self' data: blob: https://cdn.example.com; ") {
			t.Errorf("%s: %s", path, policy)
		}
		if _, frames, _ := strings.Cut(response.Header.Get("Content-Security-Policy"), "frame-src "); !strings.Contains(frames, ".html https://cdn.example.com; ") {
			t.Errorf("%s: frames of %s", path, frames)
		}
	}
}

// Code of a card could take its frame somewhere else, with what it read in the address.
func TestTheCodeOfACardStaysInItsFrame(t *testing.T) {
	_, server := built(t)
	host := strings.TrimPrefix(server.URL, "http://")
	for path, want := range map[string]string{
		"/":                "; frame-src " + host + "/frame.html localhost:8000/frame.html " + host + "/embed.html localhost:8000/embed.html https://cdn.example.com; ",
		"/embed-demo.html": "; frame-src " + host + "/frame.html localhost:8000/frame.html " + host + "/embed.html localhost:8000/embed.html https://cdn.example.com; ",
		"/embed.html":      "; frame-src " + host + "/frame.html localhost:8000/frame.html https://cdn.example.com; ",
		"/p/a-token":       "; frame-src " + host + "/frame.html localhost:8000/frame.html https://cdn.example.com; ",
	} {
		response, _ := get(t, server, path)
		if policy := response.Header.Get("Content-Security-Policy"); !strings.Contains(policy, want) {
			t.Errorf("%s: %s", path, policy)
		}
	}
	for path, want := range map[string]string{
		"/frame.html": "frame-src " + host + "/code.html localhost:8000/code.html",
		"/code.html":  "require-trusted-types-for 'script'; trusted-types default",
	} {
		response, body := get(t, server, path)
		policy := response.Header.Get("Content-Security-Policy")
		if body != "the "+strings.TrimSuffix(path[1:], ".html") || !strings.HasPrefix(policy, "sandbox allow-scripts; default-src 'none'; ") ||
			!strings.HasSuffix(policy, "; "+want) || strings.Contains(policy, "allow-same-origin") || strings.Contains(policy, "http") ||
			strings.Contains(policy, "example.com") || strings.Contains(policy, "'self'") {
			t.Errorf("%s: got %q with %s", path, body, policy)
		}
		for name, want := range map[string]string{"X-DNS-Prefetch-Control": "off", "Referrer-Policy": "no-referrer", "X-Frame-Options": "", "Set-Cookie": ""} {
			if got := response.Header.Get(name); got != want {
				t.Errorf("%s: %s is %q", path, name, got)
			}
		}
	}
}

func TestWhatIsNotAPageIsNotFound(t *testing.T) {
	_, server := built(t)
	for _, path := range []string{"/assets/app-0.js", "/assets/", "/assets", "/api/nowhere", "/scim/v2/nowhere", "/mcp/nowhere", "/.well-known/oauth-protected-resource"} {
		if response, body := get(t, server, path); response.StatusCode != http.StatusNotFound || strings.Contains(body, "the studio") {
			t.Errorf("%s: got %d %.40q", path, response.StatusCode, body)
		}
	}
}

func TestOnlyTheStudioRefusesToBeInAnotherSite(t *testing.T) {
	_, server := built(t)
	for path, want := range map[string]string{"/": "SAMEORIGIN", "/dashboards": "SAMEORIGIN", "/embed.html": "", "/inside.html": "", "/p/a-token": ""} {
		if response, _ := get(t, server, path); response.Header.Get("X-Frame-Options") != want {
			t.Errorf("%s: got %q", path, response.Header.Get("X-Frame-Options"))
		}
	}
}

func TestAnotherVersionIsSeenEvenWhenItsFilesAreOlder(t *testing.T) {
	directory, server := built(t)
	first, _ := get(t, server, "/")
	if first.Header.Get("Cache-Control") != "no-cache" || first.Header.Get("Last-Modified") != "" {
		t.Fatalf("got %v", first.Header)
	}
	tag := first.Header.Get("ETag")
	if again, _ := get(t, server, "/", "If-None-Match", tag); again.StatusCode != http.StatusNotModified {
		t.Fatalf("got %d for the same page", again.StatusCode)
	}

	home := filepath.Join(directory, "index.html")
	if err := os.WriteFile(home, []byte("the old one"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(home, time.Unix(1, 0), time.Unix(1, 0)); err != nil {
		t.Fatal(err)
	}
	if other, body := get(t, server, "/", "If-None-Match", tag); other.StatusCode != http.StatusOK || body != "the old one" {
		t.Fatalf("got %d %q", other.StatusCode, body)
	}
}

func TestScriptsAreKeptByTheBrowserAndTravelCompressed(t *testing.T) {
	_, server := built(t)
	response, body := get(t, server, "/assets/app-1.js", "Accept-Encoding", "br, gzip;q=0.8")
	if response.Header.Get("Content-Encoding") != "gzip" || response.Header.Get("Vary") != "Accept-Encoding" ||
		!strings.HasPrefix(response.Header.Get("Content-Type"), "text/javascript") || !strings.Contains(response.Header.Get("Cache-Control"), "immutable") {
		t.Errorf("got %v", response.Header)
	}
	reader, err := gzip.NewReader(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if text, _ := io.ReadAll(reader); string(text) != script {
		t.Errorf("got %.40q", text)
	}
	for _, accepted := range []string{"identity", "br", "gzip;q=0", "gzip; q=0.0"} {
		response, body = get(t, server, "/assets/app-1.js", "Accept-Encoding", accepted)
		if response.Header.Get("Content-Encoding") != "" || response.Header.Get("Vary") != "Accept-Encoding" || body != script {
			t.Errorf("%s: got %v", accepted, response.Header)
		}
	}
	if response, _ := get(t, server, "/favicon.svg"); response.Header.Get("Cache-Control") != "no-cache" {
		t.Errorf("a file without a hash in its name is kept: %v", response.Header)
	}
}
