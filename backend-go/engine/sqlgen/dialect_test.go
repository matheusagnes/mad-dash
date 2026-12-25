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
// database writes it. MySQL 8.4, PostgreSQL 17 and SQLite gave the same results for them.
//
//go:embed testdata/dialects.txt
var dialectsText string

func TestEveryDialect(t *testing.T) {
	for block := range strings.SplitSeq(strings.TrimSpace(dialectsText), "\n\n") {
		source, lines, _ := strings.Cut(block, "\n")
		m := shop(t)
		dimension, options := Dimension{Field: "tested"}, Options{Now: time.Date(2025, 7, 1, 0, 0, 0, 0, time.UTC)}
		if bucket, ok := strings.CutPrefix(source, "bucket "); ok {
			parts := strings.Fields(bucket)
			dimension = Dimension{Field: parts[1], Bucket: parts[0]}
			if len(parts) == 3 {
				options.Timezone = parts[2]
			}
		} else {
			m = shop(t, withField("tested", model.String, source))
		}

		var got []string
		for _, engine := range Engines() {
			w := &writer{dialect: dialects[engine], model: m, resolved: map[string]operand{}}
			out, _, err := w.dimension(dimension, options)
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
