// Package dictionary answers the routes of what an organization says in other languages.
package dictionary

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/dictionary"
	"app/engine/ordered"
	"app/input"
	"app/models"
	"app/tenant"
)

type entry struct {
	Source string `json:"source"`
	Text   string `json:"text"`
}

// Index lists the languages that have something written.
func Index(r *web.Request) *web.Response {
	locales, err := tenant.Query[models.Translation](r).Pluck[string](r, "locale")
	if err != nil {
		return web.Fail(err)
	}
	counts := map[string]int{}
	for _, locale := range locales {
		counts[locale]++
	}
	type language struct {
		Locale string `json:"locale"`
		Texts  int    `json:"texts"`
	}
	shown := []language{}
	for _, locale := range slices.Sorted(maps.Keys(counts)) {
		shown = append(shown, language{locale, counts[locale]})
	}

	return api.OK(shown)
}

func Show(r *web.Request) *web.Response {
	locale := r.PathValue("locale")
	if !dictionary.IsLocale(locale) {
		return web.Fail(api.NotFound())
	}
	texts, err := dictionary.Written(r, locale)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown(texts))
}

func shown(texts map[string]string) []entry {
	entries := []entry{}
	for _, source := range slices.Sorted(maps.Keys(texts)) {
		entries = append(entries, entry{source, texts[source]})
	}

	return entries
}

// Update writes all the texts of a language at once. An empty list takes the language out.
func Update(r *web.Request) *web.Response {
	locale := r.PathValue("locale")
	if !dictionary.IsLocale(locale) {
		return web.Fail(api.NotFound())
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("texts", "present|array|list|max:"+strconv.Itoa(dictionary.Most))); err != nil {
		return web.Fail(err)
	}
	written, _ := data.Get("texts")
	items, _ := written.([]any)
	texts := map[string]string{}
	for i, item := range items {
		object, _ := item.(*ordered.Map)
		source, text := said(object, "source"), said(object, "text")
		if source == "" || text == "" {
			return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "Each text has a source and a translation, not longer than "+
				strconv.Itoa(dictionary.Longest)+" letters.", map[string][]string{"texts." + strconv.Itoa(i): {"text"}}))
		}
		texts[source] = text
	}
	err = audit.Change(r, models.TranslationsChanged, audit.OfOrganization(r), audit.Details{"locale": locale, "texts": len(texts)}, func(ctx context.Context) error {
		return dictionary.Write(ctx, locale, texts)
	})
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown(texts))
}

func said(object *ordered.Map, name string) string {
	if object == nil {
		return ""
	}
	value, _ := object.Get(name)
	text, _ := value.(string)
	if len([]rune(text)) > dictionary.Longest {
		return ""
	}

	return strings.TrimSpace(text)
}
