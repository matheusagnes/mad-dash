package rollup

import (
	"encoding/json/v2"
	"os"
	"testing"
)

func TestTheStudioHasASentenceForEachReason(t *testing.T) {
	for _, language := range []string{"pt-BR", "en", "es"} {
		content, err := os.ReadFile("../../../frontend/src/app/i18n/" + language + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var texts struct {
			Rollups struct {
				Reasons map[Reason]string `json:"reasons"`
			} `json:"rollups"`
		}
		if err := json.Unmarshal(content, &texts); err != nil {
			t.Fatal(err)
		}
		for _, reason := range append(reasons, "unknown") {
			if texts.Rollups.Reasons[reason] == "" {
				t.Errorf("%s has no rollups.reasons.%s", language, reason)
			}
		}
	}
}
