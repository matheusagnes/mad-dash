package feature_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.laravel.com/db"

	"app/models"
	"app/tests"
)

const setupFile = `version: 1
organizations:
  - slug: acme
    name: Acme
    content: content
    people:
      - {email: ana@example.com, name: Ana, role: owner, password: "${TEST_ANA_PASSWORD}"}
      - {email: eva@example.com, role: viewer}
    connections:
      - name: Shop
        engine: sqlite
        database: "${TEST_SHOP}"
        password: "${TEST_ANA_PASSWORD}"
`

func TestAnInstallationBeginsFromAFile(t *testing.T) {
	folder := t.TempDir()
	path := filepath.Join(folder, "setup.yaml")
	write := func(name, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(folder, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("setup.yaml", setupFile)
	write("content/models/sales.yaml", salesFile("sales", ""))
	client := tests.New(t, map[string]string{"MD_SETUP_FILE": path})
	eva := tests.Join(t, client, "eva@example.com", models.Owner, nil)
	const password = "a-long-password-of-ana"
	t.Setenv("TEST_SHOP", shop(t))

	// Without one of the variables, nothing at all is made.
	missing := client.Command("mad-dash:setup").AssertExitCode(1)
	missing.AssertErrorOutputContains("TEST_ANA_PASSWORD is not set")
	client.AssertDatabaseMissing("organizations", db.Values{"slug": "acme"})
	client.AssertDatabaseMissing("users", db.Values{"email": "ana@example.com"})

	t.Setenv("TEST_ANA_PASSWORD", password)
	client.Command("mad-dash:setup").AssertSuccessful().AssertErrorOutputContains("Made acme: 2 people, 1 connections, 1 things from files.")
	token := data[struct{ Token string }](t, client.PostJSON("/api/v1/auth/login", map[string]any{"email": "ana@example.com", "password": password}).AssertOK()).Token
	owner := client.WithToken(token)
	contains(t, owner.Get("/api/v1/datasets").AssertOK().Body, `"slug":"sales"`)
	source := owner.Get("/api/v1/datasources").AssertOK().Body
	contains(t, source, `"hasPassword":true`)
	if strings.Contains(source, password) {
		t.Error("the password comes back")
	}
	client.AssertDatabaseMissing("data_sources", db.Values{"password": password})
	// Who has an account keeps it, and gets in with the role of the file.
	client.WithToken(eva.Token).PostJSON("/api/v1/organizations/switch", map[string]any{"organization": "acme"})
	client.AssertDatabaseCount("users", 2)

	// What somebody took away does not come back when the server starts again.
	owner.Delete("/api/v1/datasources/" + firstULID(t, source)).AssertNoContent()
	client.Command("mad-dash:setup").AssertSuccessful().AssertOutputContains("acme already exists, and was left as it is.")
	contains(t, owner.Get("/api/v1/datasources").AssertOK().Body, `"data":[]`)

	for text, want := range map[string]string{
		strings.Replace(strings.Replace(setupFile, "acme", "other", 1), "role: owner", "role: admin", 1):  "one of them must be the owner",
		strings.Replace(strings.Replace(setupFile, "acme", "other", 1), "engine: sqlite", "engine: x", 1): "engine broke",
		strings.Replace(setupFile, "people:", "persons:", 1):                                              `"persons" is not known`,
	} {
		write("wrong.yaml", text)
		wrong := client.CommandArgs([]string{"mad-dash:setup", filepath.Join(folder, "wrong.yaml")}).AssertExitCode(1)
		wrong.AssertErrorOutputContains(want)
		client.AssertDatabaseMissing("organizations", db.Values{"slug": "other"})
	}
}
