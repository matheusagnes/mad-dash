package modelcode

import (
	"errors"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"

	"app/engine/failure"
	"app/engine/phpjson"
)

// Notice is something untidy that stops nothing.
type Notice struct {
	Code    string       `json:"code"`
	Message string       `json:"message"`
	Details *phpjson.Map `json:"details"`
}

// item is a file of a set, read or refused.
type item struct {
	path  string
	model string // even of a refused one, as far as one can tell
	file  *File
	err   error
}

func notice(code, message string, details ...any) Notice {
	return Notice{code, message, failure.Details(details...)}
}

// read reads every model of a set, in the order of the paths.
func read(files Files) (items []item, notices []Notice) {
	seen := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if !isModelFile(name) || path.Base(name) == indexFile {
			continue
		}
		base := strings.TrimSuffix(path.Base(name), path.Ext(name))
		it := item{path: name, model: base}
		it.file, it.err = Read(name, files[name])
		if it.err == nil {
			it.model = it.file.Model
		} else if found := declared.FindStringSubmatch(files[name]); found != nil {
			it.model = found[1]
		}

		if first := seen[it.model]; first == "" {
			seen[it.model] = name
		} else if it.err == nil {
			it.err = refuse("Model '"+it.model+"' is declared twice ("+first+" and "+name+").",
				"model", it.model, "reason", "duplicate_model", "files", []any{first, name})
		}
		if it.err == nil && base != it.model {
			notices = append(notices, notice("file_name_mismatch",
				name+" declares model '"+it.model+"'; exports name the file after the model.", "file", name, "model", it.model))
		}
		items = append(items, it)
	}
	if items == nil {
		notices = append(notices, notice("no_models", "No model files found. Expected models/*.yaml (or *.yaml at the root).",
			"files", len(files)))
	}

	return items, append(notices, checkIndex(files, slices.Sorted(maps.Keys(seen)))...)
}

var declared = regexp.MustCompile(`(?m)^model:[ \t]*["']?([a-z0-9-]+)["']?[ \t]*\r?$`)

func writeIndex(header string, models []*File) (string, error) {
	return dump(header, mapping("version", version, "models", list(models, func(f *File) *yaml.Node {
		return mapping("model", f.Model, "name", f.Name, "source", f.Source, "file", folder+"/"+f.Model+".yaml")
	})))
}

// checkIndex compares the index with the files, which are what counts.
func checkIndex(files Files, found []string) []Notice {
	contents, ok := files[indexFile]
	if !ok {
		return nil
	}
	index, err := parse(indexFile, contents)
	if err == nil {
		err = checkVersion(index)
	}
	if err == nil {
		index, err = rename(index, indexKeys, indexFile)
	}
	if err != nil {
		var refused *failure.Error // reading a text gives no other error
		errors.As(err, &refused)

		return []Notice{{"index_unreadable", refused.Message, refused.Details}}
	}

	listed := []string{}
	models, _ := index.Get("models")
	entries, _ := models.([]any)
	for _, entry := range entries {
		if entry, ok := entry.(*phpjson.Map); ok {
			if name, _ := entry.Get("model"); name != nil {
				if name, ok := name.(string); ok {
					listed = append(listed, name)
				}
			}
		}
	}
	slices.Sort(listed)
	if slices.Equal(listed, found) {
		return nil
	}

	return []Notice{notice("index_drift", "index.yaml lists a different set of models than the directory holds. Regenerate it with mad-dash:export.",
		"listed", anys(listed), "found", anys(found))}
}

func anys(names []string) []any {
	out := make([]any, len(names))
	for i, name := range names {
		out[i] = name
	}

	return out
}
