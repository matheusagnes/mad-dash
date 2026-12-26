package appearance

import (
	"net/http"
	"strings"
	"unicode"

	"app/api"
	"app/engine/look"
)

// OneLine refuses what would end the line of a name: it goes in the subject of emails.
func OneLine(text string) bool {
	return !strings.ContainsFunc(text, func(r rune) bool { return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' })
}

// Missing is about a file or a theme that is not there.
func Missing(field string) error {
	return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "There is no such one.", map[string][]string{field: {"exists"}})
}

func Unreadable(problems []look.Problem) error {
	return api.Fail(http.StatusUnprocessableEntity, api.ThemeUnreadable, "People could not read what is written with these colors.",
		map[string]any{"problems": problems})
}
