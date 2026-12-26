// Package modelcode keeps the models of an organization as YAML files, to be reviewed and
// applied to another installation. docs/models-as-code.md describes the format.
//
// It neither reads nor writes the database of the product: the models and connections an
// organization has come in, and what to save goes out.
package modelcode

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v4"

	"app/engine/model"
	"app/engine/ordered"
	"app/engine/sqlgen"
)

// version changes only when an older program could not read the files.
const version = 1

// File is one model.
type File struct {
	Model       string // the slug, its identity in every installation
	Name        string
	Description string
	Source      string // the slug or the name of a connection
	Collection  string // the slug of a folder, or empty
	Status      string
	Definition  model.Definition
	// Materialization is nil when the model is not copied.
	Materialization *Materialization
}

// key is a name in a file. An unknown one is refused, not dropped: a typo would be noticed
// months later.
type key struct {
	name   string
	stored string // its name in a definition, when it is another
	each   []key  // of every mapping in the list
}

func names(names ...string) []key {
	keys := make([]key, len(names))
	for i, name := range names {
		keys[i].name = name
	}

	return keys
}

var (
	indexKeys  = names("version", "models")
	fileKeys   = names("version", "model", "name", "description", "source", "collection", "status", "base", "materialization")
	sqlKeys    = append(names("sql"), key{name: "params", each: names("name", "type", "default", "required", "multiple", "column", "op", "time")})
	tablesKeys = []key{
		{name: "primary"},
		{name: "tables", each: append(names("alias", "schema", "key"), key{name: "table", stored: "name"})},
		{name: "joins", each: append(names("left", "right", "type", "cardinality"), key{name: "on", each: names("left", "right")})},
	}
	fieldKeys = append(names("name", "label", "description", "type", "column", "read", "path", "expression"),
		key{name: "semantic_type", stored: "semanticType"}, key{name: "format", stored: "formatOptions"})
	filterKeys = names("segment", "field", "op", "value")
	metricKeys = append(names("name", "label", "description", "agg", "percentile", "field", "expression"),
		key{name: "semantic_type", stored: "semanticType"}, key{name: "format", stored: "formatOptions"},
		key{name: "filters", stored: "filter", each: filterKeys})
	segmentKeys         = append(names("name", "label", "description"), key{name: "filters", stored: "filter", each: filterKeys})
	materializationKeys = names("mode", "schedule")
	scheduleKeys        = names("kind", "hour", "weekday", "monthday", "timezone")
)

// Read reads one file. The rules of a model wait for Check, which needs the engine of the
// connection.
func Read(path, contents string) (*File, error) {
	document, err := parse(path, contents)
	if err != nil {
		return nil, err
	}
	if err := checkVersion(document); err != nil {
		return nil, err
	}

	keys := append(slices.Clone(fileKeys), key{name: "metrics", each: metricKeys}, key{name: "segments", each: segmentKeys})
	if base, _ := document.Get("base"); base == "sql" {
		keys = append(append(keys, sqlKeys...), key{name: "fields", each: fieldKeys})
	} else {
		keys = append(append(keys, tablesKeys...), key{name: "fields", each: append(names("table"), fieldKeys...)})
	}
	definition, err := rename(document, keys, path)
	if err != nil {
		return nil, err
	}

	file := &File{}
	for _, part := range []struct {
		to       *string
		name     string
		absent   string
		required bool
		check    func(name, value string) error
	}{
		{to: &file.Model, name: "model", required: true, check: checkSlug},
		{to: &file.Name, name: "name", required: true, check: atMost(255)},
		{to: &file.Description, name: "description", check: atMost(2000)},
		{to: &file.Source, name: "source", required: true, check: atMost(255)},
		{to: &file.Collection, name: "collection", check: checkSlug},
		{to: &file.Status, name: "status", absent: "draft", check: checkStatus},
	} {
		value, _ := document.Get(part.name)
		text, isText := value.(string)
		switch {
		case value == nil && !part.required:
			*part.to = part.absent

			continue
		case value == nil || isText && strings.TrimSpace(text) == "":
			return nil, refuse(fmt.Sprintf(`"%s" is required.`, part.name), "field", part.name)
		case !isText:
			return nil, refuse(fmt.Sprintf(`"%s" must be a text.`, part.name), "field", part.name)
		}
		if err := part.check(part.name, text); err != nil {
			return nil, err
		}
		*part.to = text
	}

	if file.Definition, err = model.Parse(definition); err != nil {
		return nil, err
	}
	copied, _ := document.Get("materialization")
	file.Materialization, err = readMaterialization(copied, path)

	return file, err
}

// Check applies the rules of the model builder, whose errors a reader already knows. With
// no engine, a SELECT must be harmless in all of them.
func (f *File) Check(engine string) error {
	m, err := sqlgen.Accept(f.Definition, engine)
	if err != nil {
		return err
	}
	f.Definition = m.Definition()

	return nil
}

const fileHeader = `# mad-dash semantic model — models as code (format version 1).
#
# Edit this file, review it in a pull request and import it.
#
# Reference: docs/models-as-code.md`

// Write gives the text of the file. Reading it back gives the same File.
func (f *File) Write(header string) (string, error) {
	d := f.Definition
	document := mapping(
		"version", version,
		"model", f.Model,
		"name", f.Name,
		"description", f.Description,
		"source", f.Source,
		"collection", f.Collection,
		"status", f.Status,
		"base", d.Base,
		"sql", d.SQL,
		"params", list(d.Params, func(p model.Param) *yaml.Node {
			return mapping("name", p.Name, "type", string(p.Type), "default", exact(p.Default), "required", p.Required,
				"multiple", p.Multiple, "column", p.Column, "op", p.Op, "time", p.Time)
		}),
		"primary", d.Primary,
		"tables", list(d.Tables, func(t model.Table) *yaml.Node {
			return mapping("alias", t.Alias, "table", t.Name, "schema", t.Schema, "key", list(t.Key, text))
		}),
		"joins", list(d.Joins, func(j model.Join) *yaml.Node {
			return mapping("left", j.Left, "right", j.Right, "type", string(j.Type), "cardinality", string(j.Cardinality),
				"on", list(j.On, func(p model.Pair) *yaml.Node { return mapping("left", p.Left, "right", p.Right) }))
		}),
		"fields", list(d.Fields, func(f model.Field) *yaml.Node {
			return mapping("name", f.Name, "label", unless(f.Name, f.Label), "description", f.Description, "type", string(f.Type), "table", f.Table,
				"column", f.Column, "read", string(f.Read), "path", f.Path, "expression", f.Expression, "semantic_type", f.SemanticType, "format", format(f.FormatOptions))
		}),
		"metrics", list(d.Metrics, func(m model.Metric) *yaml.Node {
			return mapping("name", m.Name, "label", unless(m.Name, m.Label), "description", m.Description, "agg", string(m.Agg), "percentile", m.Percentile, "field", m.Field,
				"expression", m.Expression, "semantic_type", m.SemanticType, "format", format(m.FormatOptions),
				"filters", list(m.Filter, condition))
		}),
		"segments", list(d.Segments, func(s model.Segment) *yaml.Node {
			return mapping("name", s.Name, "label", unless(s.Name, s.Label), "description", s.Description, "filters", list(s.Filter, condition))
		}),
		"materialization", f.Materialization.node(),
	)

	return dump(header, document)
}

func condition(f model.Filter) *yaml.Node {
	return mapping("segment", f.Segment, "field", f.Field, "op", f.Op, "value", exact(f.Value))
}

func text(value string) *yaml.Node { return scalar(value) }

// unless is the label of something, or nothing when it is only its name.
func unless(name, label string) string {
	if label == name {
		return ""
	}

	return label
}

func format(options *model.FormatOptions) *yaml.Node {
	if options == nil {
		return nil
	}
	pairs := []any{"currency", options.Currency}
	if options.Decimals != nil {
		pairs = append(pairs, "decimals", *options.Decimals)
	}
	if options.Compact != nil {
		pairs = append(pairs, "compact", exact(*options.Compact))
	}
	pairs = append(pairs, "prefix", options.Prefix, "suffix", options.Suffix)
	if options.Scale != nil {
		pairs = append(pairs, "scale", *options.Scale)
	}
	pairs = append(pairs, "unit", string(options.Unit))

	return mapping(pairs...)
}

// rename gives the object of a file the names a definition has, down to the last list.
func rename(object *ordered.Map, keys []key, at string) (*ordered.Map, error) {
	out := &ordered.Map{}
	var unknown []any
	var written []string
	suggestion := ""
	for name, value := range object.All() {
		i := slices.IndexFunc(keys, func(k key) bool { return k.name == name })
		if i < 0 {
			unknown, written = append(unknown, name), append(written, name)
			if suggestion == "" {
				known := make([]string, len(keys))
				for i, key := range keys {
					known[i] = key.name
				}
				suggestion = model.Suggest(name, known)
			}

			continue
		}
		key := keys[i]
		if key.stored != "" {
			name = key.stored
		}
		if key.each != nil && value != nil {
			inside := key.name
			if in, ok := strings.CutSuffix(at, "]"); ok { // of a list, not of the file
				inside = in + "]." + key.name
			}
			items, ok := value.([]any)
			if !ok {
				return nil, refuse(fmt.Sprintf(`"%s" must be a list.`, inside), "field", inside)
			}
			renamed := make([]any, len(items))
			for i, item := range items {
				at := fmt.Sprintf("%s[%d]", inside, i)
				object, err := asMapping(item, at)
				if err != nil {
					return nil, err
				}
				if renamed[i], err = rename(object, key.each, at); err != nil {
					return nil, err
				}
			}
			value = renamed
		}
		out.Set(name, value)
	}
	if unknown == nil {
		return out, nil
	}

	message := fmt.Sprintf("%s has unknown keys: %s.", at, strings.Join(written, ", "))
	if suggestion != "" {
		message += fmt.Sprintf(` Did you mean "%s"?`, suggestion)
	}

	return nil, refuse(message, "field", at, "unknown", unknown, "suggestion", suggestion)
}

func asMapping(value any, at string) (*ordered.Map, error) {
	object, ok := value.(*ordered.Map)
	if !ok {
		return nil, refuse(at+" must be a mapping.", "field", at)
	}

	return object, nil
}

// checkVersion comes before anything else: a newer file can have keys this program does
// not know.
func checkVersion(document *ordered.Map) error {
	switch written, _ := document.Get("version"); written {
	case int64(version):
		return nil
	case nil:
		return refuse(fmt.Sprintf(`Missing "version". Every mad-dash model file must declare one (currently %d).`, version),
			"field", "version", "reason", "missing_version", "supported", version)
	default:
		return refuse(fmt.Sprintf("Unsupported model format version %v. This build reads version %d only.", written, version),
			"field", "version", "reason", "unsupported_version", "version", written, "supported", version)
	}
}

var (
	slug   = regexp.MustCompile(`\A[a-z0-9]+(?:-[a-z0-9]+)*\z`)
	status = regexp.MustCompile(`\A[a-z_]{1,16}\z`)
)

func checkSlug(name, value string) error {
	if slug.MatchString(value) && len(value) <= 255 {
		return nil
	}

	return refuse(fmt.Sprintf(`"%s" must be a slug (lowercase letters, digits and single dashes).`, name), "field", name, "value", value)
}

func checkStatus(name, value string) error {
	if status.MatchString(value) {
		return nil
	}

	return refuse(`"status" must be a short lowercase word (for example "draft" or "active").`, "field", name, "value", value)
}

func atMost(limit int) func(string, string) error {
	return func(name, value string) error {
		if utf8.RuneCountInString(value) <= limit {
			return nil
		}

		return refuse(fmt.Sprintf(`"%s" is too long (max %d characters).`, name, limit), "field", name)
	}
}
