package input

import (
	"maps"
	"strconv"
	"strings"

	"go.laravel.com/web"

	"app/engine/phpjson"
)

// Data is a tree of what phpjson.Decode returns. Paths have dots: "query.filters.0".
type Data struct{ root any }

// NewData wraps a decoded value.
func NewData(value any) Data { return Data{value} }

func (d Data) All() any { return d.root }

func (d Data) Get(path string) (any, bool) {
	value := d.root
	for key := range strings.SplitSeq(path, ".") {
		next, ok := step(value, key)
		if !ok {
			return nil, false
		}
		value = next
	}

	return value, true
}

// Has tells whether the client sent the field, even as null.
func (d Data) Has(path string) bool {
	_, ok := d.Get(path)

	return ok
}

// String returns "" when the field is missing or not text.
func (d Data) String(path string) string {
	value, _ := d.Get(path)
	text, _ := value.(string)

	return text
}

// StringOrNil returns nil when the field is missing, null or not text.
func (d Data) StringOrNil(path string) *string {
	value, _ := d.Get(path)
	if text, ok := value.(string); ok {
		return &text
	}

	return nil
}

// IntOrNil returns nil when the field is missing or null. The integer rule accepts text.
func (d Data) IntOrNil(path string) *int64 {
	value, _ := d.Get(path)
	if n, err := strconv.ParseInt(Text(value), 10, 64); err == nil && value != nil {
		return &n
	}

	return nil
}

// Bool reads what the boolean rule accepts.
func (d Data) Bool(path string) bool {
	value, _ := d.Get(path)

	return value == true || value == int64(1) || value == "1"
}

// File returns nil when no file was sent in the field.
func (d Data) File(path string) *web.Upload {
	value, _ := d.Get(path)
	file, _ := value.(*web.Upload)

	return file
}

// Strings returns the texts of a list.
func (d Data) Strings(path string) []string {
	value, _ := d.Get(path)
	var out []string
	for _, item := range phpjson.Entries(value) {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}

	return out
}

// Map returns the values of an object by their names.
func (d Data) Map(path string) map[string]any {
	value, _ := d.Get(path)

	return maps.Collect(phpjson.Entries(value))
}

func step(value any, key string) (any, bool) {
	switch value := value.(type) {
	case *phpjson.Map:
		return value.Get(key)
	case []any:
		if i, err := strconv.Atoi(key); err == nil && i >= 0 && i < len(value) && strconv.Itoa(i) == key {
			return value[i], true
		}
	}

	return nil, false
}

func join(path, key string) string {
	if path == "" {
		return key
	}

	return path + "." + key
}
