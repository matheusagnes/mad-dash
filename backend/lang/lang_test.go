package lang

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
)

var (
	// The last text of a call is its key: the plural, when there are two.
	inGo        = regexp.MustCompile(`(?:\.text\(|lang\.Get\([^",]+, |lang\.Choice\([^"]*"[^"]*", )"([^"]+)"`)
	inView      = regexp.MustCompile(`__ "([^"]+)"`)
	placeholder = regexp.MustCompile(`:[a-z]+`)
)

// A text without a translation is sent in English to who does not read it.
func TestEveryTextIsTranslated(t *testing.T) {
	texts := map[string]bool{}
	for pattern, key := range map[string]*regexp.Regexp{"../notify/*.go": inGo, "../mails/*.go": inGo, "../slack/*.go": inGo, "../resources/views/mails/*.html": inView} {
		files, err := filepath.Glob(pattern)
		if err != nil || len(files) == 0 {
			t.Fatalf("%s: %v %v", pattern, files, err)
		}
		for _, file := range files {
			source, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			for _, match := range key.FindAllSubmatch(source, -1) {
				texts[string(match[1])] = true
			}
		}
	}
	if len(texts) < 40 {
		t.Errorf("only %d texts were found", len(texts))
	}

	for _, language := range []string{"pt_BR", "es", "fr"} {
		content, err := Files.ReadFile(language + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var translations map[string]any
		if err := json.Unmarshal(content, &translations); err != nil {
			t.Fatal(err)
		}
		for text := range texts {
			if translations[text] == nil {
				t.Errorf("%s: no %q", language, text)
			}
		}
		for text, translation := range translations {
			if !texts[text] {
				t.Errorf("%s: nobody uses %q", language, text)
			}
			forms, ok := translation.(map[string]any)
			if !ok {
				forms = map[string]any{"other": translation}
			}
			for _, form := range forms {
				if got, want := names(form.(string)), names(text); !slices.Equal(got, want) {
					t.Errorf("%s: %q has %v", language, form, got)
				}
			}
		}
	}
}

func names(text string) []string {
	found := placeholder.FindAllString(text, -1)
	slices.Sort(found)

	return found
}
