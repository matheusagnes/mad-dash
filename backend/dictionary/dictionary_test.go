package dictionary

import (
	"encoding/json/v2"
	"strings"
	"testing"

	"app/engine/ordered"
)

// What a click or a filter sends back has to be what the database has.
func TestOnlyWhatPeopleReadIsSaid(t *testing.T) {
	for answer, want := range map[string]string{
		`{"title":"ink","type":"ink","data":[{"label":"ink","value":3,"k":{"@0":"ink"}}]}`:                    `{"title":"INK","type":"ink","data":[{"label":"INK","value":3,"k":{"@0":"ink"}}]}`,
		`{"categories":["ink",""," "],"series":[{"name":"ink","data":[1]}],"k":[{"@0":"ink"}]}`:               `{"categories":["INK",""," "],"series":[{"name":"INK","data":[1]}],"k":[{"@0":"ink"}]}`,
		`{"columns":[{"key":"ink","label":"ink"}],"rows":[{"ink":"ink","n":1,"no":null}],"k":[{"@0":"ink"}]}`: `{"columns":[{"key":"ink","label":"INK"}],"rows":[{"ink":"INK","n":1,"no":null}],"k":[{"@0":"ink"}]}`,
		`{"rows":[["ink"],null,"ink"]}`: `{"rows":[["ink"],null,"ink"]}`,
		`{"filters":[{"key":"ink","label":"ink","default":"ink","options":[{"value":"ink","label":"ink"}]}]}`:    `{"filters":[{"key":"ink","label":"INK","default":"ink","options":[{"value":"ink","label":"INK"}]}]}`,
		`{"layout":{"items":[{"kind":"text","text":"ink","url":"ink","bindings":{"a":{"field":"ink"}}}],"x":1}}`: `{"layout":{"items":[{"kind":"text","text":"INK","url":"ink","bindings":{"a":{"field":"ink"}}}],"x":1}}`,
	} {
		tree, err := ordered.Decode([]byte(answer))
		if err != nil {
			t.Fatal(err)
		}
		said, err := json.Marshal(walk(tree, strings.ToUpper))
		if err != nil || string(said) != want {
			t.Errorf("%s says %s, %v", answer, said, err)
		}
	}
}

func TestWhatALanguageIs(t *testing.T) {
	for text, want := range map[string]bool{
		"es": true, "pt-BR": true, "es-419": true, "zh-Hans-CN": true,
		"": false, "ES": false, "e": false, "es_MX": false, "es'": false, "es\n": false, "es-" + strings.Repeat("a", 30): false,
	} {
		if IsLocale(text) != want {
			t.Errorf("%q is a language: %v", text, !want)
		}
	}
}
