package feature_test

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/recovery"
	"app/tests"
)

// restored is an installation with content, a file of data and a secret.
func restored(t *testing.T) (directory string, client *laraveltest.Client) {
	t.Helper()
	directory = t.TempDir()
	client = tests.New(t, map[string]string{"MD_SQLITE_ROOT": directory})
	client.Command("db:seed demo --force").AssertSuccessful()
	stored, err := crypt.EncryptString(client.Context(), "a-password-nobody-may-see")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Table("data_sources").Update(client.Context(), db.Values{"password": stored}); err != nil {
		t.Fatal(err)
	}

	return directory, client
}

func TestARestoredCopyIsCheckedWithoutSayingWhatIsInIt(t *testing.T) {
	directory, client := restored(t)
	result := client.Command("mad-dash:check-recovery " + directory).AssertSuccessful()
	var report recovery.Report
	if err := json.Unmarshal([]byte(result.Stdout), &report); err != nil {
		t.Fatalf("%v in %q", err, result.Stdout)
	}
	if !report.Boot || report.Pending != 0 || report.Records["dashboards"] == 0 || report.Secrets == 0 ||
		report.Files == 0 || report.Tables == 0 || report.Rows == 0 || report.Local == 0 {
		t.Errorf("got %+v", report)
	}
	for _, secret := range []string{"a-password-nobody-may-see", "demo@", directory} {
		if strings.Contains(result.Stdout+result.Stderr, secret) {
			t.Errorf("it says %q", secret)
		}
	}
}

func TestARestoredCopyWithSomethingMissingIsRefused(t *testing.T) {
	for name, tt := range map[string]struct {
		breaks func(t *testing.T, directory string, client *laraveltest.Client)
		says   string
	}{
		"another key": {func(t *testing.T, _ string, client *laraveltest.Client) {
			if _, err := db.Table("data_sources").Update(client.Context(), db.Values{"password": "sealed with another key"}); err != nil {
				t.Fatal(err)
			}
		}, "APP_KEY does not open"},
		"no files": {func(t *testing.T, directory string, _ *laraveltest.Client) {
			for _, path := range databases(t, directory) {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}
		}, "did not come back"},
		"a damaged file": {func(t *testing.T, directory string, _ *laraveltest.Client) {
			path := databases(t, directory)[0]
			text, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			for i := 4096; i < len(text); i++ {
				text[i] = 0xff
			}
			if err := os.WriteFile(path, text, 0o600); err != nil {
				t.Fatal(err)
			}
		}, "is damaged"},
		"an older database": {func(t *testing.T, _ string, client *laraveltest.Client) {
			if _, err := db.Table("migrations").WhereLike("migration", "%add_the_reason%", true).Delete(client.Context()); err != nil {
				t.Fatal(err)
			}
		}, "1 migrations did not run"},
	} {
		t.Run(name, func(t *testing.T) {
			directory, client := restored(t)
			tt.breaks(t, directory, client)
			if result := client.Command("mad-dash:check-recovery " + directory).AssertFailed(); result.Err == nil || !strings.Contains(result.Err.Error(), tt.says) {
				t.Errorf("got %v", result.Err)
			}
		})
	}
}

func databases(t *testing.T, directory string) (paths []string) {
	t.Helper()
	filepath.WalkDir(directory, func(path string, _ os.DirEntry, _ error) error {
		if strings.HasSuffix(path, ".sqlite") {
			paths = append(paths, path)
		}

		return nil
	})
	if len(paths) == 0 {
		t.Fatal("the content has no file")
	}

	return paths
}
