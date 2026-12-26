package bootstrap

import (
	"bufio"
	"bytes"
	"log/slog"
	"os"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
)

// Every settings file the product ships must start this server as it is.
func TestTheServerStartsWithTheSettingsOfAnInstallation(t *testing.T) {
	for name, file := range map[string]string{
		"development": "../.env.example",
		"production":  "../../docker/.env.prod.example",
	} {
		t.Run(name, func(t *testing.T) {
			for key, value := range settings(t, file) {
				t.Setenv(key, value)
			}
			t.Setenv("APP_KEY", "base64:MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDE=")

			app, err := laravel.New(Options())
			if err != nil {
				t.Fatal(err)
			}
			app.Close()
		})
	}
}

func settings(t *testing.T, path string) map[string]string {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	settings := map[string]string{}
	for lines := bufio.NewScanner(file); lines.Scan(); {
		if key, value, ok := strings.Cut(lines.Text(), "="); ok && !strings.HasPrefix(key, "#") {
			settings[key] = strings.Trim(value, `"`)
		}
	}
	if len(settings) < 10 {
		t.Fatalf("%s has only %d settings", path, len(settings))
	}

	return settings
}

func TestSettingsWithAnotherNameOrValueAreTranslated(t *testing.T) {
	env := environment(config.NewEnv(map[string]string{
		"LOG_CHANNEL": "json", "CACHE_STORE": "file", "CACHE_PREFIX": "acme_",
		"REDIS_HOST": "tls://cache.internal", "REDIS_PORT": "6380", "REDIS_PASSWORD": "p@ss/word", "REDIS_USERNAME": "null",
	}))

	for name, want := range map[string]string{
		"LOG_CHANNEL": "stderr", "LOG_FORMAT": "json", "CACHE_STORE": "database", "CACHE_PREFIX": "acme_go_",
		"REDIS_URL": "rediss://:p%40ss%2Fword@cache.internal:6380",
	} {
		if got := env.String(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

func TestTheLogOfAnInstallationHasNoSecrets(t *testing.T) {
	var out bytes.Buffer
	handler, err := OptionsFrom(config.NewEnv(nil)).LogHandler(slog.NewTextHandler(&out, nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	slog.New(handler).Error("no mailbox for ana@example.com")
	if strings.Contains(out.String(), "ana@") {
		t.Error(out.String())
	}
}

func TestFilesAreCheckedWithoutAnInstallation(t *testing.T) {
	arguments := os.Args
	t.Cleanup(func() { os.Args = arguments })
	for command, free := range map[string]bool{"mad-dash:validate": true, "key:generate": true, "mad-dash:import": false} {
		os.Args = []string{"app", command, "models"}
		if got := Options().Register == nil; got != free {
			t.Errorf("%s runs without a key: %v", command, got)
		}
	}
}
