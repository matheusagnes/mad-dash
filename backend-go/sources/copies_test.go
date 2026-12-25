package sources

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"app/engine/sqlgen"
	"app/engine/transport"
	"app/models"
)

func TestNoSourceIsInTheFilesOfTheCopies(t *testing.T) {
	root := t.TempDir()
	copies, others := filepath.Join(root, "kept", "copies"), filepath.Join(root, "others")
	for _, directory := range []string{copies, others} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(copies, "org_a.sqlite")
	for _, path := range []string{file, filepath.Join(others, "shop.sqlite"), filepath.Join(others, "copies.sqlite")} {
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for link, to := range map[string]string{"file.sqlite": file, "folder": copies, "above": filepath.Dir(copies)} {
		if err := os.Symlink(to, filepath.Join(others, link)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(others, "file.sqlite"), filepath.Join(others, "twice.sqlite")); err != nil {
		t.Fatal(err)
	}
	t.Chdir(others)

	refused := []string{
		file, copies, file + "-wal", filepath.Join(copies, "org_new.sqlite"), others + "/../kept/copies/org_a.sqlite",
		others + "/./..//kept/copies/../copies/org_a.sqlite", "../kept/copies/org_a.sqlite", "file.sqlite", "twice.sqlite",
		"folder/org_a.sqlite", "above/copies/org_a.sqlite", "folder/org_new.sqlite", strings.ToUpper(file), file + "?mode=ro", file + "#x",
	}
	allowed := []string{filepath.Join(others, "shop.sqlite"), filepath.Join(others, "copies.sqlite")}
	for _, settings := range []Settings{{}, {SQLiteRoot: root}} {
		settings.AllowSQLite, settings.Copies = true, copies
		databases := New(settings)
		for _, path := range refused {
			source := &models.DataSource{Engine: transport.SQLite, Database: &path}
			if databases.Check(t.Context(), source) == nil {
				t.Errorf("%q can be stored, with %q", path, settings.SQLiteRoot)
			}
			if _, err := databases.pools.Run(t.Context(), address(source), "SELECT 1"); err == nil {
				t.Errorf("%q can be opened, with %q", path, settings.SQLiteRoot)
			}
		}
		for _, path := range allowed {
			if err := databases.Check(t.Context(), &models.DataSource{Engine: transport.SQLite, Database: &path}); err != nil {
				t.Errorf("%q: %v", path, err)
			}
		}
		// A URI is only the name of a file that is not there.
		for _, path := range []string{"file:" + file, "file://" + file, "file:" + file + "?mode=ro", "file:%2E%2E/kept/copies/org_a.sqlite"} {
			source := transport.Source{Engine: transport.SQLite, Database: path, ReadOnly: true}
			if _, err := databases.pools.Run(t.Context(), source, "SELECT 1"); err == nil {
				t.Errorf("%q can be opened, with %q", path, settings.SQLiteRoot)
			}
		}
		databases.Close()
	}
}

// Some databases stop at the limit of the connection without a word, and what came before
// it would be taken for everything.
func TestACopyIsRefusedWhenTheConnectionWouldCutIt(t *testing.T) {
	databases := New(Settings{AllowSQLite: true, CopyRows: 200_000})
	defer databases.Close()
	for limit, cut := range map[int]bool{0: true, 200_000: false, 200_001: true} {
		path := filepath.Join(t.TempDir(), "none.sqlite")
		source := &models.DataSource{Engine: transport.SQLite, Database: &path}
		_, err := databases.everything(t.Context(), source, &sqlgen.Query{SQL: "no query", Limit: limit}, Origin{})
		if got := err != nil && strings.Contains(err.Error(), "cannot be copied"); got != cut {
			t.Errorf("%d rows: %v", limit, err)
		}
	}
}
