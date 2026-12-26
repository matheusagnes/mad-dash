package widget

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"

	"app/engine/failure"
	"app/engine/ordered"
)

const (
	maxText    = 2000
	maxEntries = 200
	// maxBorrowed is how many goals may be the numbers of other cards: each is one more question.
	maxBorrowed = 5
)

// reader keeps the first thing that is wrong in a spec.
type reader struct{ err error }

func (r *reader) keep(err error) {
	if r.err == nil {
		r.err = err
	}
}

// node is a place in the JSON of a spec. Reading what is not there gives nothing, and
// reading what is of the wrong kind refuses the spec.
type node struct {
	r     *reader
	path  string // as in display.drill.emit.0.from: the studio marks the field with it
	value any
}

var positions = regexp.MustCompile(`\.(\d+)`)

func (n node) refuse(problem string, more ...any) {
	message := fmt.Sprintf("spec.%s %s", positions.ReplaceAllString(n.path, "[$1]"), problem)
	n.fail(strings.Replace(message, "spec. ", "spec ", 1), more...)
}

func (n node) fail(message string, more ...any) {
	n.r.keep(failure.New(failure.InvalidWidget, message, failure.Details(append([]any{"field", n.path}, more...)...)))
}

func (n node) given() bool { return n.value != nil }

func (n node) at(key string) node {
	path := key
	if n.path != "" {
		path = n.path + "." + key
	}
	var value any
	if object, ok := n.value.(*ordered.Map); ok {
		value, _ = object.Get(key)
	}

	return node{n.r, path, value}
}

// isObject takes an empty list for an empty object, which is what ordered.Decode makes of it.
func (n node) isObject() bool {
	if _, ok := n.value.(*ordered.Map); ok {
		return true
	}
	items, ok := n.value.([]any)

	return ok && len(items) == 0
}

// object is false when there is nothing to read.
func (n node) object(problem string) bool {
	if n.given() && !n.isObject() {
		n.refuse(problem)
	}

	return n.given() && n.isObject()
}

func (n node) entries() []string {
	object, ok := n.value.(*ordered.Map)
	if !ok {
		return nil
	}
	if object.Len() > maxEntries {
		n.refuse(fmt.Sprintf("has too many entries (max %d).", maxEntries))

		return nil
	}
	var keys []string
	for key := range object.All() {
		keys = append(keys, key)
	}

	return keys
}

func (n node) items(problem string) []node {
	values, ok := n.value.([]any)
	if n.given() && !ok {
		n.refuse(problem)
	}
	if len(values) > maxEntries {
		n.refuse(fmt.Sprintf("has too many entries (max %d).", maxEntries))

		return nil
	}
	items := make([]node, len(values))
	for i, value := range values {
		items[i] = node{n.r, fmt.Sprintf("%s.%d", n.path, i), value}
	}

	return items
}

// words is a text to be read by people. A number is as good as its text.
func (n node) words() string {
	switch value := n.value.(type) {
	case int64:
		return fmt.Sprint(value)
	case float64:
		return ordered.FormatFloat(value)
	}

	return n.text("must be a text.")
}

func (n node) text(problem string) string {
	value, ok := n.value.(string)
	if n.given() && !ok {
		n.refuse(problem)
	}
	if len(value) > maxText && len([]rune(value)) > maxText {
		n.refuse(fmt.Sprintf("must have at most %d characters.", maxText))
	}

	return value
}

// code is a text that is not for people, which has a limit of its own.
func (n node) code() string {
	value, ok := n.value.(string)
	if n.given() && !ok {
		n.refuse("must be a text.")
	}

	return value
}

func (n node) column() string { return strings.TrimSpace(n.text("must be a column name.")) }

func (n node) flag() bool {
	value, ok := n.value.(bool)
	if n.given() && !ok {
		n.refuse("must be a boolean.")
	}

	return value
}

func (n node) number() *float64 {
	switch value := n.value.(type) {
	case nil:
		return nil
	case int64:
		f := float64(value)

		return &f
	case float64:
		return &value
	}
	n.refuse("must be a number.")

	return nil
}

// color is written in the style of a page, so it can be nothing but a color.
func (n node) color() string {
	written, ok := n.value.(string)
	color := SafeColor(written)
	if n.given() && (!ok || strings.TrimSpace(written) != "" && color == "") {
		n.refuse("must be a color, such as var(--c-1) or #0a0a0a.")
	}

	return color
}

// SafeColor is the color in a text, or nothing: url(), a semicolon or a comment would
// let whoever wrote it reach the rest of the page.
func SafeColor(text string) string {
	if color := strings.TrimSpace(text); colors.MatchString(color) {
		return color
	}

	return ""
}

var colors = regexp.MustCompile(`(?i)\A(#[0-9a-f]{3,8}|var\(--[a-z0-9-]+\)|(rgb|hsl)a?\([0-9.,%/\sdegar]+\)|[a-z]{3,20})\z`)

func choice[T ~string](n node, problem string, allowed ...T) T {
	written, ok := n.value.(string)
	if !n.given() || ok && slices.Contains(allowed, T(written)) {
		return T(written)
	}
	if problem == "" {
		problem = "must be one of: " + join(allowed) + "."
	}
	n.refuse(problem)

	return ""
}

func join[T ~string](names []T) string {
	texts := make([]string, len(names))
	for i, name := range names {
		texts[i] = string(name)
	}

	return strings.Join(texts, ", ")
}

// numberIn is nil for what is not a number of the range.
func (n node) numberIn(low, high float64) (*float64, bool) {
	inner := node{&reader{}, n.path, n.value}
	number := inner.number()
	if number == nil || *number < low || *number > high {
		return nil, false
	}

	return number, *number == math.Trunc(*number)
}

func (n node) whole(low, high int, problem string) int {
	if !n.given() {
		return 0
	}
	number, whole := n.numberIn(float64(low), float64(high))
	if !whole {
		n.refuse(problem)

		return 0
	}

	return int(*number)
}
