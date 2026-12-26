package meaning

import (
	"strings"
	"time"

	"app/engine/model"
)

// Written tells that some texts are all dates, or moments, in ISO 8601: what SQLite and a CSV keep,
// that have no type for them. One that is anything else, and they are only texts. So is one with the
// difference of a zone, for which the reading of a field gives nothing.
func Written(values []any) *model.ReadAs {
	kind := model.FieldType("")
	for _, value := range values {
		if value == nil {
			continue
		}
		text, ok := value.(string)
		switch {
		case ok && isWritten(text, time.DateOnly):
			if kind == "" {
				kind = model.Date
			}
		case ok && isMoment(text):
			kind = model.Datetime
		default:
			return nil
		}
	}
	if kind == "" {
		return nil
	}

	return &model.ReadAs{Type: kind, Read: model.ISO}
}

func isMoment(text string) bool {
	text = strings.TrimSuffix(strings.Replace(text, "T", " ", 1), "Z")

	return isWritten(text, time.DateTime) || isWritten(text, "2006-01-02 15:04")
}

// isWritten also takes a fraction of the seconds, as time.Parse does after them.
func isWritten(text, layout string) bool {
	_, err := time.Parse(layout, text)

	return err == nil
}
