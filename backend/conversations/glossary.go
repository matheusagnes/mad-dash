package conversations

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"
	"unicode"

	"go.laravel.com/str"

	"app/models"
	"app/tenant"
)

// maxMeanings is how many words of the glossary go with a message. A tool has the others.
const maxMeanings = 20

type meaning struct {
	Name       string `json:"name"`
	Definition string `json:"definition"`
}

// meanings explains the words of the glossary that a message has. As the page, they go with
// the message and not with the instructions: anybody who edits can write them.
func meanings(ctx context.Context, message string) (string, error) {
	terms, err := tenant.Query[models.GlossaryTerm](ctx).OrderBy("name").Get(ctx)
	if err != nil {
		return "", err
	}
	said := plainWords(message)
	var found []meaning
	for i := range terms {
		if words := plainWords(terms[i].Name); words != "  " && strings.Contains(said, words) && len(found) < maxMeanings {
			found = append(found, meaning{terms[i].Name, terms[i].Definition})
		}
	}
	if found == nil {
		return "", nil
	}
	written, err := json.Marshal(found, jsontext.EscapeForHTML(true))

	return "\n\n<glossary>" + string(written) + "</glossary>", err
}

// plainWords leaves only the words of a text, without case and accents, with a space around
// each one.
func plainWords(text string) string {
	return " " + strings.Join(strings.FieldsFunc(strings.ToLower(str.ASCII(text)), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}), " ") + " "
}
