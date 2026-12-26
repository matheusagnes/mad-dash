package modelcode

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"
	"go.yaml.in/yaml/v4/plugin/loaderlimits"

	"app/engine/failure"
	"app/engine/ordered"
)

const (
	maxFile  = 512 << 10
	maxDepth = 20
	// An alias counts as much as what it stands for: a few lines of aliases of aliases
	// would fill the memory.
	maxValues = 100_000
)

// parse reads a file into the values ordered.Decode gives, which is what model.Parse
// takes. Only an empty mapping stays a mapping.
func parse(path, contents string) (*ordered.Map, error) {
	if len(contents) > maxFile {
		return nil, tooLarge(path)
	}
	var documents []yaml.Node
	err := yaml.Load([]byte(contents), &documents, yaml.WithAllDocuments(),
		yaml.WithPlugin(loaderlimits.New(loaderlimits.DepthValue(maxDepth))))
	if err != nil {
		var problem *yaml.LoadError
		if errors.As(err, &problem) {
			return nil, malformed(path, problem.Mark.Line, problem.Message)
		}

		return nil, malformed(path, 0, err.Error())
	}
	if len(documents) == 0 {
		return nil, refuse(fmt.Sprintf("%s is empty.", path), "file", path, "reason", "empty_document")
	}
	if len(documents) > 1 {
		return nil, malformed(path, documents[1].Line, "it must be one document")
	}

	r := reader{path: path, left: maxValues}
	value, err := r.value(&documents[0], 0)
	if err != nil {
		return nil, err
	}
	object, ok := value.(*ordered.Map)
	if !ok {
		return nil, malformed(path, 0, "it must contain a mapping at the top level")
	}

	return object, nil
}

type reader struct {
	path string
	left int
}

func (r *reader) value(node *yaml.Node, depth int) (any, error) {
	if r.left--; r.left < 0 {
		return nil, malformed(r.path, node.Line, "it has too many values")
	}
	if depth > maxDepth { // an alias can hold itself
		return nil, malformed(r.path, node.Line, "it is nested too deeply")
	}

	switch node.Kind {
	case yaml.DocumentNode:
		return r.value(node.Content[0], depth)
	case yaml.AliasNode:
		return r.value(node.Alias, depth+1)
	case yaml.SequenceNode:
		list := make([]any, len(node.Content))
		for i, item := range node.Content {
			var err error
			if list[i], err = r.value(item, depth+1); err != nil {
				return nil, err
			}
		}

		return list, nil
	case yaml.MappingNode:
		object := &ordered.Map{}
		for i := 0; i+1 < len(node.Content); i += 2 {
			key := node.Content[i]
			if key.Kind != yaml.ScalarNode {
				return nil, malformed(r.path, key.Line, "a key must be a text")
			}
			if _, twice := object.Get(key.Value); twice {
				return nil, malformed(r.path, key.Line, fmt.Sprintf("the key %q is there twice", key.Value))
			}
			value, err := r.value(node.Content[i+1], depth+1)
			if err != nil {
				return nil, err
			}
			object.Set(key.Value, value)
		}

		return object, nil
	}

	return r.scalar(node)
}

func (r *reader) scalar(node *yaml.Node) (any, error) {
	switch node.ShortTag() {
	case "!!str", "!!timestamp": // a date is a text everywhere else too
		return node.Value, nil
	case "!!null":
		return nil, nil
	case "!!bool", "!!int", "!!float":
		var value any
		if err := node.Decode(&value); err != nil {
			return nil, malformed(r.path, node.Line, fmt.Sprintf("%q is not valid", node.Value))
		}
		switch value := value.(type) {
		case bool, int64:
			return value, nil
		case int:
			return int64(value), nil
		case uint64:
			return float64(value), nil
		case float64:
			if value-value == 0 { // neither infinite nor NaN, which JSON does not have
				return value, nil
			}
		}
	}

	return nil, malformed(r.path, node.Line, fmt.Sprintf("a value cannot be %s %q", node.ShortTag(), node.Value))
}

// dump writes the same bytes for the same values, one value on each line.
func dump(header string, document *yaml.Node) (string, error) {
	body, err := yaml.Dump(document, yaml.WithV4Defaults(), yaml.WithLineWidth(-1), yaml.WithCompactSeqIndent(false))
	if err != nil {
		return "", fmt.Errorf("modelcode: %w", err)
	}
	if header != "" {
		header += "\n"
	}

	return header + string(body), nil
}

// mapping takes names and values in turn. A value that is what an absent key means is
// left out: it would be noise in every diff.
func mapping(pairs ...any) *yaml.Node {
	node := &yaml.Node{Kind: yaml.MappingNode}
	for i := 0; i < len(pairs); i += 2 {
		switch value := pairs[i+1].(type) {
		case *yaml.Node:
			if value == nil {
				continue
			}
		case string:
			if value == "" {
				continue
			}
		case bool:
			if !value {
				continue
			}
		case float64:
			if value == 0 {
				continue
			}
		}
		node.Content = append(node.Content, scalar(pairs[i]), scalar(pairs[i+1]))
	}

	return node
}

// list is nil for no items.
func list[T any](items []T, write func(T) *yaml.Node) *yaml.Node {
	if len(items) == 0 {
		return nil
	}
	node := &yaml.Node{Kind: yaml.SequenceNode}
	for _, item := range items {
		node.Content = append(node.Content, write(item))
	}

	return node
}

// exact keeps "", 0 and false, which mean something in the value of a filter.
func exact(value any) *yaml.Node {
	if value == nil {
		return nil
	}

	return scalar(value)
}

func scalar(value any) *yaml.Node {
	node := &yaml.Node{Kind: yaml.ScalarNode}
	switch value := value.(type) {
	case *yaml.Node:
		return value
	case nil:
		node.Tag, node.Value = "!!null", "null"
	case bool:
		node.Tag, node.Value = "!!bool", strconv.FormatBool(value)
	case int, int64:
		node.Tag, node.Value = "!!int", fmt.Sprint(value)
	case float64:
		node.Tag, node.Value = "!!float", ordered.FormatFloat(value)
		if !strings.ContainsAny(node.Value, ".e") {
			node.Value += ".0"
		}
	case []any:
		node.Kind = yaml.SequenceNode
		for _, item := range value {
			node.Content = append(node.Content, scalar(item))
		}
	case *ordered.Map:
		node.Kind = yaml.MappingNode
		for key, item := range value.All() {
			node.Content = append(node.Content, scalar(key), scalar(item))
		}
	default:
		node.Tag, node.Value = "!!str", fmt.Sprint(value)
		if strings.Contains(node.Value, "\n") {
			node.Style = yaml.LiteralStyle // a SELECT can be reviewed line by line
		}
		switch strings.ToLower(node.Value) {
		case "on", "off", "yes", "no", "y", "n", "=":
			node.Style = yaml.SingleQuotedStyle // other tools still read YAML 1.1
		}
	}

	return node
}

func malformed(path string, line int, problem string) error {
	message := fmt.Sprintf("%s is not valid YAML: %s.", path, strings.TrimRight(problem, "."))
	if line > 0 {
		message = fmt.Sprintf("%s is not valid YAML: %s (line %d).", path, strings.TrimRight(problem, "."), line)

		return refuse(message, "file", path, "reason", "malformed_yaml", "line", line)
	}

	return refuse(message, "file", path, "reason", "malformed_yaml")
}

func tooLarge(path string) error {
	return refuse(fmt.Sprintf("'%s' is larger than %d KB.", path, maxFile>>10), "reason", "entry_too_large", "file", path)
}

func refuse(message string, details ...any) error {
	return failure.New(failure.Invalid, message, failure.Details(details...))
}
