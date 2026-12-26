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
			t.Setenv("DATABASE_URL", "sqlite::memory:") // the image and compose.prod.yml have one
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

func TestAnInstallationSaysWhatItNeeds(t *testing.T) {
	complete := map[string]string{
		"APP_KEY": "base64:MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDE=", "DATABASE_URL": "sqlite::memory:",
	}
	for _, missing := range []string{"APP_KEY", "DATABASE_URL"} {
		app, err := laravel.New(OptionsFrom(config.NewEnv(complete).With(map[string]string{missing: ""})))
		if err == nil {
			app.Close()
		}
		if err == nil || !strings.Contains(err.Error(), missing+" is not set") {
			t.Errorf("without %s: %v", missing, err)
		}
	}

	app, err := laravel.New(OptionsFrom(config.NewEnv(complete)))
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	if cache, queue := app.Config().Cache.Store, app.Config().Queue.Default; cache != "database" || queue != "database" {
		t.Errorf("the cache is in %s and the queue in %s", cache, queue)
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
