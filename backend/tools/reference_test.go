package tools

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"app/engine/widget"
)

// The list of types comes from the code, but what each one reads is written by hand.
func TestTheReferencesKnowEveryTypeAndNoOtherError(t *testing.T) {
	spec, err := files.ReadFile("reference/widget-spec.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range widget.Types {
		if !regexp.MustCompile(`(?m)^\| (?:[\w, ]+, )?` + string(kind) + `(?:, [\w, ]+)? \| `).Match(spec) {
			t.Errorf("widget-spec does not tell what %s reads", kind)
		}
	}

	codes, err := os.ReadFile("../api/codes.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range regexp.MustCompile("(?m)^\\| .*? \\|").FindAllString(written("errors", nil), -1) {
		for _, code := range regexp.MustCompile("`(.+?)`").FindAllStringSubmatch(row, -1) {
			if !strings.Contains(string(codes), `"`+code[1]+`"`) {
				t.Errorf("there is no error %s", code[1])
			}
		}
	}
}

// Every tool that a text for the agent names has to exist.
func TestTheTextsNameToolsThatExist(t *testing.T) {
	texts := Instructions() + BuildDashboard("Sales", "")
	for _, reference := range References {
		texts += reference.Text()
	}
	for _, tool := range All {
		texts += tool.Description
	}
	verbs := regexp.MustCompile(`\b(?:list|get|create|update|delete|move|run|test|preview|render|publish|rollback|share|revoke)_[a-z_]+\b`)
	for _, name := range verbs.FindAllString(texts, -1) {
		if Find(name) == nil {
			t.Errorf("a text names the tool %s", name)
		}
	}
}
