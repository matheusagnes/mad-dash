package api

import (
	"maps"
	"os"
	"regexp"
	"slices"
	"testing"
)

func TestCodesAreTheOnesOfPHP(t *testing.T) {
	read := func(path, pattern string) []string {
		source, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		codes := map[string]bool{}
		for _, match := range regexp.MustCompile(pattern).FindAllSubmatch(source, -1) {
			codes[string(match[1])] = true
		}

		return slices.Sorted(maps.Keys(codes))
	}

	php := read("../../backend/app/Support/ErrorCodes.php", `const \w+ = '([^']+)'`)
	if ours := read("codes.go", `= "([^"]+)"`); len(php) == 0 || !slices.Equal(ours, php) {
		t.Errorf("Go has %v\nPHP has %v", ours, php)
	}
}
