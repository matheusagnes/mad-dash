// Package input reads and validates what a client sends, with the rules and the
// failures of Laravel in PHP. Clients show a message for each failed rule, so the
// name and the parameters of the rule are part of the API.
package input

import (
	"bytes"
	"io"
	"maps"
	"mime"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"go.laravel.com/web"

	"app/engine/ordered"
)

// Read returns the body and the query string as one map, the body winning. Text is
// trimmed and empty text becomes null, except that passwords keep their spaces.
func Read(r *web.Request) (Data, error) {
	data, err := ReadExact(r)
	if err == nil {
		clean("", data.root)
	}

	return data, err
}

// ReadExact is Read without touching the text, for values that have to be the same as in
// a database.
func ReadExact(r *web.Request) (Data, error) {
	merged := parseQuery(r.URL.RawQuery)

	contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	switch {
	case strings.HasSuffix(contentType, "/json"), strings.HasSuffix(contentType, "+json"):
		body, err := bodyOf(r)
		if err != nil {
			return Data{}, err
		}
		// A body that is not an object says nothing, and the rules will tell.
		if decoded, err := ordered.Decode(body); err == nil {
			merge(merged, decoded)
		}
	case contentType == "application/x-www-form-urlencoded":
		body, err := bodyOf(r)
		if err != nil {
			return Data{}, err
		}
		merge(merged, parseQuery(string(body)))
	case contentType == "multipart/form-data":
		var form map[string]any
		if err := r.BindInto(&form); err != nil {
			return Data{}, err
		}
		merge(merged, tree(form))
	}

	return Data{merged}, nil
}

// bodyOf reads the body and leaves it there, for whoever reads the request after this one.
func bodyOf(r *web.Request) ([]byte, error) {
	body, err := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(body))

	return body, err
}

// tree gives the fields of a form the types of ordered. A file stays a *web.Upload.
func tree(value any) any {
	switch value := value.(type) {
	case map[string]any:
		out := &ordered.Map{}
		for _, key := range slices.Sorted(maps.Keys(value)) {
			out.Set(key, tree(value[key]))
		}

		return out
	case []any:
		for i := range value {
			value[i] = tree(value[i])
		}
	}

	return value
}

func merge(into *ordered.Map, values any) {
	for key, value := range ordered.Entries(values) {
		into.Set(key, value)
	}
}

// clean changes value in place, except for text.
func clean(path string, value any) any {
	switch value := value.(type) {
	case string:
		switch path {
		case "current_password", "currentPassword", "password", "password_confirmation", "sshPassword":
		default:
			value = strings.TrimFunc(value, blank)
		}
		if value == "" {
			return nil
		}

		return value
	case []any:
		for i, item := range value {
			value[i] = clean(join(path, strconv.Itoa(i)), item)
		}
	case *ordered.Map:
		for key, item := range value.All() {
			value.Set(key, clean(join(path, key), item))
		}
	}

	return value
}

// invisible characters count as blanks.
const invisible = "\x00\u00ad\u034f\u061c\u115f\u1160\u17b4\u17b5\u180e\u200b\u200c\u200d\u200e\u200f" +
	"\u2060\u2061\u2062\u2063\u2064\u2065\u206a\u206b\u206c\u206d\u206e\u206f\u2800\u3164\ufeff\uffa0" +
	"\U0001d159\U0001d173\U0001d174\U0001d175\U0001d176\U0001d177\U0001d178\U0001d179\U0001d17a\U000e0020"

func blank(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune(invisible, r) }

// parseQuery reads a[b]=c&a[]=d into nested maps.
func parseQuery(query string) *ordered.Map {
	out := &ordered.Map{}
	for pair := range strings.SplitSeq(query, "&") {
		name, value, _ := strings.Cut(pair, "=")
		name, nameErr := url.QueryUnescape(name)
		value, valueErr := url.QueryUnescape(value)
		name = strings.TrimLeft(name, " ")
		if nameErr != nil || valueErr != nil || name == "" {
			continue
		}

		root, rest, nested := strings.Cut(name, "[")
		root = strings.NewReplacer(".", "_", " ", "_").Replace(root)
		path := []string{root}
		if nested && strings.Contains(rest, "]") {
			path = append(path, strings.Split(rest[:strings.LastIndex(rest, "]")], "][")...)
		}
		assign(out, path, value)
	}
	for key, value := range out.All() {
		out.Set(key, ordered.Simplify(value))
	}

	return out
}

func assign(target *ordered.Map, path []string, value string) {
	for i, key := range path {
		if key == "" && i > 0 {
			key = strconv.Itoa(target.Len())
		}
		if i == len(path)-1 {
			target.Set(key, value)
			return
		}
		next, _ := target.Get(key)
		nested, ok := next.(*ordered.Map)
		if !ok {
			nested = &ordered.Map{}
			target.Set(key, nested)
		}
		target = nested
	}
}
