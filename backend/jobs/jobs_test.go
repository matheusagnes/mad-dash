package jobs

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// The compiler says nothing about a job that is not in the list, and sending it to the queue fails
// only when somebody needs it. So the source is read here.
func TestEveryJobIsInTheList(t *testing.T) {
	known := map[string]bool{}
	for _, job := range All {
		known[reflect.TypeOf(job).String()] = true
	}
	handles := regexp.MustCompile(`(?m)^func \((?:\w+ )?\*?(\w+)\) Handle\(\w+ context\.Context\) error`)
	found := 0
	err := filepath.WalkDir("..", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return err
		}
		source, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, match := range handles.FindAllStringSubmatch(string(source), -1) {
			found++
			name := regexp.MustCompile(`(?m)^package (\w+)`).FindStringSubmatch(string(source))[1] + "." + match[1]
			if !known[name] {
				t.Errorf("%s in %s: add it to All, or the queue refuses it", name, path)
			}
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if found < 10 {
		t.Errorf("only %d jobs were recognized", found)
	}
}
