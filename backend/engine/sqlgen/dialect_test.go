package sqlgen

import (
	_ "embed"
	"encoding/json/v2"
	"strings"
	"testing"
	"time"

	"app/engine/model"
)

// Each block has an expression, or a bucket of a field in a time zone, and how each
// database writes it. What they answer is in databases_test.go.
//
//go:embed testdata/dialects.txt
var dialectsText string

func TestEveryDialect(t *testing.T) {
	for block := range strings.SplitSeq(strings.TrimSpace(dialectsText), "\n\n") {
		source, lines, _ := strings.Cut(block, "\n")
		m := Shop(t)
		dimension, options := Dimension{Field: "tested"}, Options{Now: time.Date(2025, 7, 1, 0, 0, 0, 0, time.UTC)}
		if bucket, ok := strings.CutPrefix(source, "bucket "); ok {
			parts := strings.Fields(bucket)
			dimension = Dimension{Field: parts[1], Bucket: parts[0]}
			if len(parts) == 3 {
				options.Timezone = parts[2]
			}
		} else if !strings.HasPrefix(source, "filter ") {
			m = Shop(t, WithField("tested", model.String, source))
		}

		filter, isFilter := strings.CutPrefix(source, "filter ")
		if isFilter {
			m = Shop(t)
			filter, options.Timezone, _ = strings.Cut(filter, "} ")
			filter += "}"
		}

		var got []string
		for _, engine := range Engines() {
			options.Rows = EveryRow
			w := &writer{options: options, dialect: dialects[engine], model: m, resolved: map[string]operand{}}
			out, _, err := w.dimension(dimension)
			if isFilter {
				out, err = w.where(unmarshal[model.Filter](t, []byte(filter)))
			}
			if err != nil {
				t.Fatalf("%s: %v", source, err)
			}
			line := engine + ": " + out.sql
			if len(out.args) > 0 {
				args, err := json.Marshal(out.args)
				if err != nil {
					t.Fatal(err)
				}
				line += " <- " + string(args)
			}
			got = append(got, line)
		}
		if got := strings.Join(got, "\n"); got != lines {
			t.Errorf("%s\ngot\n%s\nwant\n%s", source, got, lines)
		}
	}
}
