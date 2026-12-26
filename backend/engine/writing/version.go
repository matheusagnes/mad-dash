package writing

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"time"

	"app/engine/ordered"
	"app/engine/result"
)

var zoned = regexp.MustCompile(`^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d(\.\d+)?( ?)[+-]\d\d(:\d\d)?$`)

// Version is another one when any of the values changed. It is made only of what the person sees,
// so it says nothing about the rest of the row.
func Version(columns []string, row []any) (string, error) {
	content := []any{}
	for i, column := range columns {
		cell := row[i]
		switch value := cell.(type) {
		case result.Binary:
			cell = "\x00" + string(value)
		case string:
			// The two logins of a source may be in different time zones.
			cell = instant(value)
		}
		content = append(content, []any{column, cell})
	}
	text, err := ordered.Canonical(content)
	if err != nil {
		return "", fmt.Errorf("writing: the version of a row: %w", err)
	}
	sum := sha256.Sum256(text)

	return hex.EncodeToString(sum[:16]), nil
}

func instant(text string) string {
	if !zoned.MatchString(text) {
		return text
	}
	for _, layout := range []string{"2006-01-02 15:04:05Z07:00", "2006-01-02 15:04:05Z07", "2006-01-02 15:04:05 Z07:00"} {
		if at, err := time.Parse(strings.ReplaceAll(layout, "Z07", "-07"), text); err == nil {
			return at.UTC().Format(time.RFC3339Nano)
		}
	}

	return text
}
