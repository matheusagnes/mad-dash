// Package reference holds what the PHP backend answered, for tests to compare with. The
// format is described in docs/engine-reference.md and docs/api-contract.md.
package reference

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// Case is one call to a PHP function.
type Case struct {
	In     map[string]jsontext.Value `json:"in"`
	Out    jsontext.Value            `json:"out"`
	Error  *Error                    `json:"error"`
	Config map[string]jsontext.Value `json:"config"`
	Now    string                    `json:"now"`
	Engine string                    `json:"engine"`
	// Engines is the outcome in each database, in place of Out and Error.
	Engines map[string]Outcome `json:"engines"`
}

type Outcome struct {
	Out   jsontext.Value `json:"out"`
	Error *Error         `json:"error"`
}

// Error is the exception a call ended in.
type Error struct {
	Code    string         `json:"code"`
	Status  int            `json:"status"`
	Message string         `json:"message"`
	Details jsontext.Value `json:"details"`
}

//go:embed php.tar.gz
var archive []byte

// Dir is where the recording was unpacked. That happens once for each machine, in the
// user's cache: systems remove old files from the temporary directory one by one, and
// tests would quietly run fewer cases.
func Dir(t testing.TB) string {
	t.Helper()
	dir, err := unpacked()
	if err != nil {
		t.Fatal(err)
	}

	return dir
}

var unpacked = sync.OnceValues(func() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	cache = filepath.Join(cache, "mad-dash")
	dir := filepath.Join(cache, fmt.Sprintf("php-%x", sha256.Sum256(archive))[:20])
	if _, err := os.Stat(dir); err == nil {
		return dir, nil
	}

	if err := os.MkdirAll(cache, 0o755); err != nil {
		return "", err
	}
	temporary, err := os.MkdirTemp(cache, "unpacking-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(temporary)
	if err := unpack(temporary); err != nil {
		return "", err
	}
	// Packages are tested at the same time, and another one may have finished first.
	if err := os.Rename(temporary, dir); err != nil {
		if _, missing := os.Stat(dir); missing != nil {
			return "", err
		}
	}

	return dir, nil
})

func unpack(dir string) error {
	compressed, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return err
	}
	files := tar.NewReader(compressed)
	for {
		header, err := files.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		content, err := io.ReadAll(files)
		if err != nil {
			return err
		}
		path := filepath.Join(dir, header.Name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, content, 0o444); err != nil {
			return err
		}
	}
}

// Each runs check for every recorded call of a function, such as "Json.hash".
func Each(t *testing.T, function string, check func(t *testing.T, c Case)) {
	t.Helper()
	file, err := os.Open(filepath.Join(Dir(t), "engine", function+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	lines := bufio.NewReaderSize(file, 1<<20)
	decoder := jsontext.NewDecoder(lines, jsontext.AllowDuplicateNames(true))
	count := 0
	for ; decoder.PeekKind() != 0; count++ {
		var c Case
		if err := json.UnmarshalDecode(decoder, &c); err != nil {
			t.Fatalf("%s, case %d: %v", function, count+1, err)
		}
		check(t, c)
		if t.Failed() {
			t.Fatalf("%s differs from PHP in case %d", function, count+1)
		}
	}
	if count == 0 {
		t.Fatalf("%s has no cases", function)
	}
	t.Logf("%s: %d cases", function, count)
}
