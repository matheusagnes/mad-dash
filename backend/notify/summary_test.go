package notify_test

import (
	"strings"
	"testing"

	"app/tests"
)

func TestASummarySaysTheNumbersOfTheMessage(t *testing.T) {
	ctx := tests.New(t, nil).Context()
	message := alert(t)
	missing := message.Say(ctx, "Down {{value}} on {{ DATE }}: {{condition}}. {{secret}} {{{{x}}}} <b>")
	if len(missing) != 2 || missing[0] != "secret" || missing[1] != "x" {
		t.Errorf("missing %q", missing)
	}
	for _, want := range []string{"31.5%", "2026", " — ", "{{—}}", "<b>"} {
		if !strings.Contains(message.Summary, want) {
			t.Errorf("no %q in %q", want, message.Summary)
		}
	}
	if missing := message.Say(ctx, "{{dashboard}}"); len(missing) != 1 {
		t.Errorf("an alert has no dashboard, and it said %q", message.Summary)
	}
}

// What a value has is not read again, or the name of a card could ask for another number.
func TestAValueIsNotReadAsASummary(t *testing.T) {
	message := alert(t)
	message.Title = "{{value}}"
	if message.Say(tests.New(t, nil).Context(), "{{card}}"); message.Summary != "{{value}}" {
		t.Errorf("got %q", message.Summary)
	}
}
