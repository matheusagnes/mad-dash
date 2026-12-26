// Package dictionary says what an organization wrote in another language: the names of its
// dashboards, cards, columns and filters. It is for who reads outside of the studio.
package dictionary

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"maps"
	"regexp"
	"slices"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/engine/ordered"
	"app/models"
	"app/tenant"
)

const (
	// Most is how many texts there are in one language.
	Most = 5000
	// Longest is how many letters a text may have.
	Longest = 2000
	// chunk is how many go in one question to the database.
	chunk = 500
)

var tag = regexp.MustCompile(`\A[a-z]{2,3}(-[A-Za-z0-9]{2,8}){0,3}\z`)

// IsLocale takes a BCP-47 tag, like es or pt-BR.
func IsLocale(text string) bool { return len(text) <= 20 && tag.MatchString(text) }

// Written are the texts of a language, by what they are in the original.
func Written(ctx context.Context, locale string) (map[string]string, error) {
	rows, err := tenant.Query[models.Translation](ctx).WhereEq("locale", locale).OrderBy("id").Get(ctx)
	texts := map[string]string{}
	for _, row := range rows {
		texts[row.Source] = row.Text
	}

	return texts, err
}

// Write puts these texts in the place of all the ones of the language.
func Write(ctx context.Context, locale string, texts map[string]string) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		if _, err := tenant.Query[models.Translation](ctx).WhereEq("locale", locale).Delete(ctx); err != nil {
			return err
		}
		organization, now := tenant.Organization(ctx).ID, date.Now(ctx)
		for part := range slices.Chunk(slices.Sorted(maps.Keys(texts)), chunk) {
			rows := make([]db.Values, len(part))
			for i, source := range part {
				rows[i] = db.Values{
					"organization_id": organization, "locale": locale, "hash": hash(source), "source": source, "text": texts[source],
					"created_at": now, "updated_at": now,
				}
			}
			if _, err := db.Table("translations").Insert(ctx, rows); err != nil {
				return err
			}
		}

		return nil
	})
}

func hash(text string) string {
	sum := sha256.Sum256([]byte(text))

	return hex.EncodeToString(sum[:])
}

// said are the parts of an answer that people read, whoever wrote them. What a click or a filter
// sends back is in others.
var said = []string{
	"title", "name", "label", "text", "description", "note", "sub", "info", "caption", "emptyText", "centerLabel", "xLabel", "yLabel",
	"categories", "xLabels", "group",
}

// Say writes an answer in another language. Only whole texts are looked for, and what is not in the
// dictionary stays as it is.
func Say(ctx context.Context, locale string, answer []byte) ([]byte, error) {
	value, err := ordered.Decode(answer)
	if err != nil {
		return nil, err
	}
	found := map[string]string{}
	walk(value, func(text string) string {
		found[text] = ""

		return text
	})
	if err := look(ctx, locale, found); err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return answer, nil
	}

	return json.Marshal(walk(value, func(text string) string {
		if other, ok := found[text]; ok {
			return other
		}

		return text
	}))
}

// look leaves in texts the ones that the dictionary has. A language of one country falls back to
// the language.
func look(ctx context.Context, locale string, texts map[string]string) error {
	hashes := make([]string, 0, len(texts))
	for text := range texts {
		hashes = append(hashes, hash(text))
	}
	slices.Sort(hashes)
	clear(texts)
	general, _, _ := strings.Cut(locale, "-")
	for part := range slices.Chunk(hashes, chunk) {
		rows, err := tenant.Query[models.Translation](ctx).WhereIn("locale", []string{locale, general}).WhereIn("hash", part).Get(ctx)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if _, known := texts[row.Source]; !known || row.Locale == locale {
				texts[row.Source] = row.Text
			}
		}
	}

	return nil
}

func walk(value any, say func(text string) string) any {
	switch value := value.(type) {
	case []any:
		for i := range value {
			value[i] = walk(value[i], say)
		}
	case *ordered.Map:
		for name, part := range value.All() {
			switch {
			case name == "rows":
				value.Set(name, cells(part, say))
			case slices.Contains(said, name):
				value.Set(name, words(part, say))
			default:
				value.Set(name, walk(part, say))
			}
		}
	}

	return value
}

// words are a text, or a list of them.
func words(value any, say func(text string) string) any {
	switch value := value.(type) {
	case string:
		if strings.TrimSpace(value) != "" {
			return say(value)
		}
	case []any:
		for i := range value {
			value[i] = words(value[i], say)
		}
	case *ordered.Map:
		return walk(value, say)
	}

	return value
}

// cells are the rows of a table, where every text is for people. The raw values that a click sends
// are next to them, in k.
func cells(rows any, say func(text string) string) any {
	list, _ := rows.([]any)
	for _, row := range list {
		object, ok := row.(*ordered.Map)
		if !ok {
			continue
		}
		for name, value := range ordered.Entries(object) {
			if text, isText := value.(string); isText && text != "" {
				object.Set(name, say(text))
			}
		}
	}

	return rows
}
