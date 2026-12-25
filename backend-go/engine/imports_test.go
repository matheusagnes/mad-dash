package engine

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestTheEngineDoesNotKnowTheFrameworkOrTheApplication(t *testing.T) {
	err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, spec := range file.Imports {
			name, _ := strconv.Unquote(spec.Path.Value)
			if strings.HasPrefix(name, "go.laravel.com") || (strings.HasPrefix(name, "app/") && !strings.HasPrefix(name, "app/engine")) {
				t.Errorf("engine/%s imports %s", path, name)
			}
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
