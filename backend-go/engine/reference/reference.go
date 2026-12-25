// Package reference reads what the PHP engine answered, recorded by
// backend/tests/Contract/record.sh, for tests to compare with. The format is
// described in docs/engine-reference.md.
package reference

import (
	"bufio"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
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
}

// Error is the exception a call ended in.
type Error struct {
	Code    string         `json:"code"`
	Status  int            `json:"status"`
	Message string         `json:"message"`
	Details jsontext.Value `json:"details"`
}

// Dir is where the recording is: MD_REFERENCE_DIR, or where record.sh writes it. A
// machine without one skips the comparison, except in CI, which sets the variable.
func Dir(t testing.TB) string {
	t.Helper()
	if dir := os.Getenv("MD_REFERENCE_DIR"); dir != "" {
		return dir
	}

	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for ; dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			break
		}
	}
	dir = filepath.Join(dir, "../backend/storage/framework/testing/contract")
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		t.Skip("no recording of the PHP backend: run backend/tests/Contract/record.sh")
	}

	return dir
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
