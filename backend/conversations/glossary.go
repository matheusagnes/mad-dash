package conversations

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"
	"unicode"

	"go.laravel.com/str"

	"app/connectors"
	"app/models"
	"app/permissions"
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

// channels says how to read the numbers of the services that a message speaks of.
func channels(ctx context.Context, message string) (string, error) {
	may, err := permissions.Of(ctx)
	if err != nil {
		return "", err
	}
	said, err := connectors.Said(ctx, may, plainWords(message))
	if err != nil || len(said) == 0 {
		return "", err
	}
	written, err := json.Marshal(said, json.Deterministic(true))

	return "\n\n<channels>" + string(written) + "</channels>", err
}

// plainWords leaves only the words of a text, without case and accents, with a space around
// each one.
func plainWords(text string) string {
	return " " + strings.Join(strings.FieldsFunc(strings.ToLower(str.ASCII(text)), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}), " ") + " "
}
