package feature_test

import (
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/laraveltest"

	"app/bootstrap"
	"app/services"
	"app/tests"
)

// started runs the command that does everything, in which each part waits to be told to stop,
// except for the ones in ends.
func started(client *laraveltest.Client, ends map[string]error) (ran []string, result *laraveltest.CommandResult) {
	var mu sync.Mutex
	services.From(client.Context()).Run = func(ctx context.Context, _ *console.Console, args ...string) error {
		mu.Lock()
		ran = append(ran, args[0])
		mu.Unlock()
		if err, ok := ends[args[0]]; ok {
			return err
		}
		<-ctx.Done()

		return nil
	}
	result = client.Command("mad-dash:start")

	return ran, result
}

func TestOneProcessDoesEverythingAndStopsWhole(t *testing.T) {
	broken := errors.New("broken")
	for _, part := range []string{"serve", "queue:work", "schedule:work"} {
		for _, err := range []error{nil, broken} {
			ran, result := started(tests.New(t, nil), map[string]error{"migrate": nil, part: err})
			if len(ran) != 4 || ran[0] != "migrate" {
				t.Errorf("%s: it ran %v", part, ran)
			}
			for _, name := range []string{"serve", "queue:work", "schedule:work"} {
				if !slices.Contains(ran, name) {
					t.Errorf("%s did not run", name)
				}
			}
			if err == nil {
				result.AssertSuccessful()
			} else {
				result.AssertFailed()
			}
		}
	}

	if ran, result := started(tests.New(t, nil), map[string]error{"migrate": broken}); len(ran) != 1 {
		t.Errorf("it went on without a database: %v", ran)
	} else {
		result.AssertFailed()
	}
}

func TestTheContainerIsHealthyWhileItsServerAnswers(t *testing.T) {
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/health" {
			t.Errorf("it asked for %s", r.URL.Path)
		}
		w.WriteHeader(status)
	}))
	address, _ := url.Parse(server.URL)
	client := tests.New(t, map[string]string{"SERVER_PORT": address.Port()})

	client.Command("mad-dash:healthy").AssertSuccessful()
	status = http.StatusBadGateway
	client.Command("mad-dash:healthy").AssertFailed()
	server.Close()
	client.Command("mad-dash:healthy").AssertExitCode(1)
}

func TestWhatWouldFailLaterDoesNotStart(t *testing.T) {
	start := func(key string) error {
		app, err := laravel.New(bootstrap.OptionsFrom(config.NewEnv(map[string]string{"APP_KEY": key, "DATABASE_URL": "sqlite::memory:"})))
		if err == nil {
			app.Close()
		}

		return err
	}
	const key = "base64:MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="
	if err := start(key); err != nil {
		t.Fatal(err)
	}
	if err := start(""); err == nil || !strings.Contains(err.Error(), "APP_KEY is not set") {
		t.Errorf("without a key: %v", err)
	}
	t.Setenv("TMPDIR", t.TempDir()+"/nowhere")
	if err := start(key); err == nil || !strings.Contains(err.Error(), "nowhere for temporary files") {
		t.Errorf("without temporary files: %v", err)
	}
}

func TestLongAnswersTravelCompressed(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_METRICS_ENABLED": "true", "MD_METRICS_TOKEN": "a-long-key"}).WithToken("a-long-key")
	plain := client.Get("/api/v1/metrics").AssertOK().AssertHeaderMissing("Content-Encoding")
	if len(plain.Body) < 2000 {
		t.Fatalf("this answer is too short to say anything: %d", len(plain.Body))
	}

	small := client.WithHeader("Accept-Encoding", "gzip").Get("/api/v1/metrics").AssertOK().AssertHeader("Content-Encoding", "gzip")
	if !slices.Contains(small.Header.Values("Vary"), "Accept-Encoding") {
		t.Errorf("got Vary %v", small.Header.Values("Vary"))
	}
	reader, err := gzip.NewReader(strings.NewReader(small.Body))
	if err != nil {
		t.Fatal(err)
	}
	if text, _ := io.ReadAll(reader); !strings.Contains(string(text), "mad_dash_build_info{") {
		t.Errorf("got %.80q", text)
	}
	client.WithHeader("Accept-Encoding", "gzip").Get("/api/v1/health").AssertOK().AssertHeaderMissing("Content-Encoding")
}
