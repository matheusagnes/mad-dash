package openapi_test

import (
	"fmt"
	"go/types"
	"maps"
	"reflect"
	"slices"
	"strings"
	"unicode"
)

type schema = map[string]any

// components are the types that have a name, each one described once.
type components struct {
	schemas map[string]schema
	names   map[string]string // of each type
}

// written are the types that are not written field by field.
var written = map[string]schema{
	"time.Time":                    {"type": "string", "format": "date-time"},
	"encoding/json/jsontext.Value": {},
	"app/engine/ordered.Map":       {"type": "object", "additionalProperties": true},
	"app/engine/result.Binary":     {"type": "string"},
	"app/engine/widget.Annotate":   {},
	"app/engine/modelcode.Plan":    {"type": "object", "additionalProperties": true},
	"app/engine/insight.Freshness": {},
	"app/engine/sqlgen.Order":      {},
	"app/engine/block.TableRows":   {"type": "array", "items": schema{}},
	"app/engine/block.Cell":        {},
	"app/engine/block.Keys":        {},
	"app/engine/block.Block":       {"type": "object", "additionalProperties": true},
	"go.laravel.com/web.Upload":    {"type": "string", "format": "binary"},
}

func (c *components) of(t types.Type) schema {
	switch t := t.(type) {
	case *types.Alias:
		return c.of(types.Unalias(t))
	case *types.Pointer:
		return nullable(c.of(t.Elem()))
	case *types.Named:
		return c.named(t)
	case *types.Basic:
		return basic(t)
	case *types.Slice:
		if b, ok := t.Elem().(*types.Basic); ok && b.Kind() == types.Byte {
			return schema{"type": "string", "contentEncoding": "base64"}
		}

		return schema{"type": "array", "items": c.of(t.Elem())}
	case *types.Array:
		return schema{"type": "array", "items": c.of(t.Elem())}
	case *types.Map:
		return schema{"type": "object", "additionalProperties": c.of(t.Elem())}
	case *types.Struct:
		return c.object(t)
	}

	return schema{}
}

func basic(t *types.Basic) schema {
	switch info := t.Info(); {
	case info&types.IsBoolean != 0:
		return schema{"type": "boolean"}
	case info&types.IsInteger != 0:
		return schema{"type": "integer"}
	case info&types.IsFloat != 0:
		return schema{"type": "number"}
	case info&types.IsString != 0:
		return schema{"type": "string"}
	}

	return schema{}
}

// nullable adds null to a schema.
func nullable(s schema) schema {
	if len(s) == 0 {
		return s
	}
	if kind, ok := s["type"].(string); ok && s["enum"] == nil {
		s = maps.Clone(s)
		s["type"] = []string{kind, "null"}

		return s
	}

	return schema{"anyOf": []any{s, schema{"type": "null"}}}
}

func (c *components) named(t *types.Named) schema {
	object := t.Obj()
	if object.Pkg() == nil {
		return schema{} // error
	}
	full := object.Pkg().Path() + "." + object.Name()
	if known, ok := written[full]; ok {
		return maps.Clone(known)
	}
	if full == "go.laravel.com/db.JSON" {
		return c.of(t.TypeArgs().At(0))
	}
	fields, isStruct := t.Underlying().(*types.Struct)
	if !isStruct {
		return c.of(t.Underlying())
	}
	key := types.TypeString(t, nil)
	name, known := c.names[key]
	if !known {
		name = c.name(t)
		c.names[key] = name
		c.schemas[name] = nil // for a type that has itself
		c.schemas[name] = c.object(fields)
	}

	return schema{"$ref": "#/components/schemas/" + name}
}

// name is the one of the type when the whole API may read it, and has the package when it is
// of one handler or when another type has it already.
func (c *components) name(t *types.Named) string {
	object := t.Obj()
	path := object.Pkg().Path()
	name := capital(object.Name())
	if arguments := t.TypeArgs(); arguments != nil {
		for argument := range arguments.Types() {
			letters := strings.FieldsFunc(types.TypeString(argument, func(*types.Package) string { return "" }), func(r rune) bool { return !unicode.IsLetter(r) })
			name += "Of" + capital(strings.Join(letters, ""))
		}
	}
	if _, taken := c.schemas[name]; taken || strings.HasPrefix(path, "app/handlers/") {
		name = capital(path[strings.LastIndexByte(path, '/')+1:]) + name
	}
	for base, n := name, 2; ; n++ {
		if _, taken := c.schemas[name]; !taken {
			return name
		}
		name = fmt.Sprint(base, n)
	}
}

func capital(s string) string { return strings.ToUpper(s[:1]) + s[1:] }

func (c *components) object(t *types.Struct) schema {
	properties, required := schema{}, []string{}
	c.fields(t, properties, &required, false)
	slices.Sort(required)
	s := schema{"type": "object", "properties": properties}
	if len(required) > 0 {
		s["required"] = required
	}

	return s
}

func (c *components) fields(t *types.Struct, properties schema, required *[]string, optional bool) {
	for i := range t.NumFields() {
		f := t.Field(i)
		tag := reflect.StructTag(t.Tag(i)).Get("json")
		name, options, _ := strings.Cut(tag, ",")
		if name == "-" {
			continue
		}
		inside, isPointer := f.Type(), false
		if pointer, ok := types.Unalias(inside).(*types.Pointer); ok {
			inside, isPointer = pointer.Elem(), true
		}
		if inner, ok := inside.Underlying().(*types.Struct); ok && f.Embedded() && name == "" {
			if _, special := written[types.TypeString(inside, nil)]; !special {
				c.fields(inner, properties, required, optional || isPointer)

				continue
			}
		}
		if !f.Exported() {
			continue
		}
		if name == "" {
			name = f.Name()
		}
		// The nearest one wins, and those are read after the ones inside of them.
		properties[name] = c.of(f.Type())
		*required = slices.DeleteFunc(*required, func(one string) bool { return one == name })
		if !optional && !strings.Contains(options, "omit") {
			*required = append(*required, name)
		}
	}
}

// body describes the fields that a handler reads. The answer of the same route says what is in
// the ones that the rules only call an array.
func body(fields []field, answer schema) schema {
	root := schema{"type": "object", "properties": schema{}}
	for i := range fields {
		f := &fields[i]
		at := root
		parts := strings.Split(f.name, ".")
		for j, part := range parts {
			last := j == len(parts)-1
			if part == "*" {
				delete(at, "additionalProperties")
				at["type"] = replaced(at["type"], "array")
				if at["items"] == nil {
					at["items"] = schema{}
				}
				at = at["items"].(schema)
			} else {
				if at["properties"] == nil {
					at["type"] = replaced(at["type"], "object")
					at["properties"] = schema{}
				}
				inside := at["properties"].(schema)
				if inside[part] == nil {
					inside[part] = schema{}
				}
				if last && f.rule("required") != nil && f.rule("sometimes") == nil {
					names, _ := at["required"].([]string)
					if !slices.Contains(names, part) {
						at["required"] = append(names, part)
					}
				}
				at = inside[part].(schema)
			}
			if last {
				f.describe(at)
				like, _ := answer[part].(schema)
				if f.rule("array") != nil && len(parts) == 1 && len(like) > 0 {
					maps.Copy(at, like)
					delete(at, "x-any")
				}
			}
		}
	}
	finish(root)

	return root
}

func replaced(old any, kind string) any {
	if kinds, ok := old.([]string); ok && slices.Contains(kinds, "null") {
		return []string{kind, "null"}
	}

	return kind
}

// finish is for the arrays without any other rule: they may be lists or objects.
func finish(s schema) {
	if s["x-any"] != nil {
		delete(s, "x-any")
		if s["items"] == nil && s["properties"] == nil {
			delete(s, "type")
		}
	}
	for _, inner := range []string{"items"} {
		if one, ok := s[inner].(schema); ok {
			finish(one)
		}
	}
	if properties, ok := s["properties"].(schema); ok {
		for _, one := range properties {
			if one, ok := one.(schema); ok {
				finish(one)
			}
		}
	}
}

func (f *field) describe(s schema) {
	kind := ""
	for _, r := range f.rules {
		switch r.name {
		case "string", "email", "url", "date", "regex", "ulid", "uuid", "timezone":
			kind = "string"
		case "integer", "boolean":
			kind = r.name
		case "numeric":
			kind = "number"
		case "array", "list":
			kind = "array"
			if s["items"] == nil && s["properties"] == nil {
				s["x-any"] = true
			}
		}
		switch r.name {
		case "email":
			s["format"] = "email"
		case "url":
			s["format"] = "uri"
		case "date":
			s["format"] = "date"
		}
	}
	if kind == "" && f.rule("in") != nil {
		kind = "string"
	}
	if kind != "" && s["type"] == nil {
		s["type"] = kind
		if f.rule("nullable") != nil {
			s["type"] = []string{kind, "null"}
		}
	}
	limits := map[string][2]string{
		"string": {"minLength", "maxLength"}, "array": {"minItems", "maxItems"}, "integer": {"minimum", "maximum"}, "number": {"minimum", "maximum"},
	}[kind]
	for _, r := range f.rules {
		var least, most string
		switch {
		case r.name == "in" && !r.open:
			values := make([]any, len(r.parameters))
			for i, value := range r.parameters {
				values[i] = value
				if n, ok := number(value); ok && (kind == "integer" || kind == "number") {
					values[i] = n
				}
			}
			if f.rule("nullable") != nil {
				values = append(values, nil)
			}
			s["enum"] = values
		case len(r.parameters) == 0 || limits[0] == "":
		case r.name == "min":
			least = r.parameters[0]
		case r.name == "max":
			most = r.parameters[0]
		case r.name == "size":
			least, most = r.parameters[0], r.parameters[0]
		case r.name == "between" && len(r.parameters) == 2:
			least, most = r.parameters[0], r.parameters[1]
		}
		if n, ok := number(least); ok {
			s[limits[0]] = n
		}
		if n, ok := number(most); ok {
			s[limits[1]] = n
		}
	}
}
