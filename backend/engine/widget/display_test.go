package widget

import (
	"encoding/json/v2"
	"testing"
)

func TestAnnotateIsOneForAllOrOneForEachGap(t *testing.T) {
	for text, want := range map[string][3]Annotation{
		`{"annotate":"ratio"}`:           {Ratio, Ratio, Ratio},
		`{"annotate":["delta","ratio"]}`: {Delta, Ratio, Off},
		`{"annotate":[]}`:                {Off, Off, Off},
		`{}`:                             {Off, Off, Off},
	} {
		var style Style
		if err := json.Unmarshal([]byte(text), &style); err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		if got := [3]Annotation{style.Annotate.At(0), style.Annotate.At(1), style.Annotate.At(2)}; got != want {
			t.Errorf("%s: %v, not %v", text, got, want)
		}
		if back, err := json.Marshal(style); err != nil || string(back) != text {
			t.Errorf("%s came back as %s (%v)", text, back, err)
		}
	}
}
