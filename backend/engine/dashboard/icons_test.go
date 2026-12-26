package dashboard

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// An icon that only the server knows is a tab with nothing in it, and one that only the
// studio knows is lost when somebody saves.
func TestTheStudioDrawsEveryIcon(t *testing.T) {
	content, err := os.ReadFile("../../../frontend/src/shared/icons/tab-icons.ts")
	if err != nil {
		t.Fatal(err)
	}
	_, list, _ := strings.Cut(string(content), "TAB_ICONS = [")
	list, rest, found := strings.Cut(list, "]")
	_, drawings, drawn := strings.Cut(rest, "TAB_ICON_PATHS")
	if !found || !drawn {
		t.Fatal("tab-icons.ts has another shape")
	}
	var known []string
	for _, name := range regexp.MustCompile(`'([a-z-]+)'`).FindAllStringSubmatch(list, -1) {
		known = append(known, name[1])
	}
	if !slices.Equal(known, Icons) {
		t.Errorf("the studio has %q, and the server %q", known, Icons)
	}
	for _, name := range Icons {
		if !regexp.MustCompile(`(?m)^\s*'?` + name + `'?: \[`).MatchString(drawings) {
			t.Errorf("the studio has no drawing for %s", name)
		}
	}
}
