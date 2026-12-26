// Package solutions takes dashboards out as a file, with everything they need, and installs
// the file in another organization.
package solutions

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"regexp"
	"slices"

	"app/engine/failure"
	"app/engine/ordered"
	"app/engine/widget"
	"app/input"
)

// MaxKB is the size of a package.
const MaxKB = 8192

// Format and Version say what a file is.
const (
	Format  = "mad-dash.solution"
	Version = 1
)

const (
	maxSources   = 30
	maxModels    = 100
	maxWidgets   = 200
	maxBoards    = 30
	maxTabs      = 10
	maxItems     = 60
	longestName  = 255
	longestAbout = 2000
)

// Kind is a part of a package. It is also what its list is called.
type Kind string

const (
	sourceKind Kind = "sources"
	modelKind  Kind = "models"
	widgetKind Kind = "widgets"
	boardKind  Kind = "dashboards"
)

// Document is a package. What it has inside is known by keys of its own, never by the
// ULIDs of an organization.
type Document struct {
	Format     string   `json:"format"`
	Version    int      `json:"version"`
	Key        string   `json:"key"`
	Name       string   `json:"name"`
	Sources    []Source `json:"sources"`
	Models     []Model  `json:"models"`
	Widgets    []Widget `json:"widgets"`
	Dashboards []Board  `json:"dashboards"`

	// themes are the ones of the dashboards, by key, while the document stays in its organization.
	themes map[string]*int64
}

// Source is a connection that whoever installs the package chooses.
type Source struct {
	Key    string `json:"key"`
	Name   string `json:"name"`
	Engine string `json:"engine"`
}

type Model struct {
	Key         string         `json:"key"`
	Name        string         `json:"name"`
	Description *string        `json:"description"`
	Source      string         `json:"source"`
	Definition  jsontext.Value `json:"definition"`
	Status      string         `json:"status"`
}

type Widget struct {
	Key         string         `json:"key"`
	Name        string         `json:"name"`
	Description *string        `json:"description"`
	Source      string         `json:"source"`
	Model       *string        `json:"model"`
	Kind        string         `json:"kind"`
	Spec        jsontext.Value `json:"spec"` // the dashboard a click goes to is a key
}

type Board struct {
	Key              string         `json:"key"`
	Name             string         `json:"name"`
	Description      *string        `json:"description"`
	Layout           jsontext.Value `json:"layout"`  // the widgets are keys
	Filters          jsontext.Value `json:"filters"` // the models of the options are keys
	RefreshIntervalS *int64         `json:"refreshIntervalS"`
}

var (
	key    = regexp.MustCompile(`\A[a-z0-9][a-z0-9-]{0,79}\z`)
	status = regexp.MustCompile(`\A[a-z_]{1,16}\z`)
)

// IsKey tells what may name something in a package, and an installation.
func IsKey(text string) bool { return key.MatchString(text) }

func refuse(reason, field string) error {
	return failure.New(failure.Invalid, "The solution package cannot be applied. Review its configuration.",
		failure.Details("reason", reason, "field", field))
}

// Read checks a file on its own: what it is, and that nothing it names is missing.
func Read(ctx context.Context, contents []byte) (*Document, error) {
	if len(contents) > MaxKB<<10 {
		return nil, refuse("package_too_large", "")
	}
	tree, err := ordered.Decode(contents)
	if err != nil {
		return nil, refuse("invalid_json", "")
	}
	object, ok := tree.(*ordered.Map)
	if !ok {
		return nil, refuse("invalid_document", "")
	}
	if written, _ := object.Get("version"); written != int64(Version) {
		return nil, refuse("unsupported_version", "")
	}
	parts := []string{"format", "version", "key", "name", string(sourceKind), string(modelKind), string(widgetKind), string(boardKind)}
	for name := range object.All() {
		if !slices.Contains(parts, name) {
			return nil, refuse("unknown_keys", "")
		}
	}
	if _, err := input.NewData(tree).Validate(ctx, fields()...); err != nil {
		return nil, err
	}
	document := &Document{}
	if err := json.Unmarshal(contents, document); err != nil {
		return nil, refuse("invalid_document", "")
	}

	return document, document.checkReferences()
}

func fields() []input.Field {
	isKey := input.Matching(IsKey)
	name := fmt.Sprintf("required|string|max:%d", longestName)
	fields := []input.Field{
		input.F("format", "required", input.In(Format)),
		input.F("key", "required", isKey),
		input.F("name", name),
		input.F("sources.*", "array:key,name,engine"),
		input.F("sources.*.engine", "required|string|max:30"),
		input.F("models.*", "array:key,name,description,source,definition,status"),
		input.F("models.*.definition", "required|array"),
		input.F("models.*.status", "required|string", input.Matching(status.MatchString)),
		input.F("widgets.*", "array:key,name,description,source,model,kind,spec"),
		input.F("widgets.*.kind", "required", input.In(string(widget.SQL), string(widget.Model), string(widget.Pivot))),
		input.F("widgets.*.spec", "required|array"),
		input.F("widgets.*.model", "nullable", isKey),
		input.F("dashboards.*", "array:key,name,description,layout,filters,refreshIntervalS"),
		input.F("dashboards.*.layout", "present|array:tabs,items"),
		input.F("dashboards.*.layout.tabs", fmt.Sprintf("present|array|max:%d", maxTabs)),
		input.F("dashboards.*.layout.tabs.*", "array"),
		input.F("dashboards.*.layout.items", fmt.Sprintf("present|array|max:%d", maxItems)),
		input.F("dashboards.*.layout.items.*", "array"),
		input.F("dashboards.*.filters", "present|array"),
		input.F("dashboards.*.filters.*", "array"),
		input.F("dashboards.*.refreshIntervalS", "nullable|integer", input.In("30", "60", "300", "900", "1800")),
	}
	for kind, most := range map[Kind]int{sourceKind: maxSources, modelKind: maxModels, widgetKind: maxWidgets, boardKind: maxBoards} {
		list := string(kind)
		fields = append(fields,
			input.F(list, fmt.Sprintf("present|array|max:%d", most)),
			input.F(list+".*.key", "required", isKey, "distinct:strict"),
			input.F(list+".*.name", name),
		)
		if kind != sourceKind {
			fields = append(fields, input.F(list+".*.description", fmt.Sprintf("nullable|string|max:%d", longestAbout)))
		}
		if kind == modelKind || kind == widgetKind {
			fields = append(fields, input.F(list+".*.source", "required", isKey))
		}
	}

	return fields
}

// canonical has the same bytes in whatever order the parts were written.
func (d *Document) canonical() ([]byte, error) {
	written, err := json.Marshal(d)
	if err != nil {
		return nil, err
	}
	tree, err := ordered.Decode(written)
	if err != nil {
		return nil, err
	}

	return ordered.Canonical(tree)
}

// checkReferences refuses a package that would lose a card or a filter on the way.
func (d *Document) checkReferences() error {
	keys := references{sources: map[string]string{}, models: map[string]string{}, widgets: map[string]string{}, boards: map[string]string{}}
	for _, source := range d.Sources {
		keys.sources[source.Key] = source.Key
	}
	for _, model := range d.Models {
		keys.models[model.Key] = model.Key
	}
	for _, w := range d.Widgets {
		keys.widgets[w.Key] = w.Key
	}
	for _, board := range d.Dashboards {
		keys.boards[board.Key] = board.Key
	}

	for _, model := range d.Models {
		if keys.sources[model.Source] == "" {
			return refuse("unknown_reference", "source")
		}
	}
	made := map[string]string{} // the ones that are installed before
	for _, w := range d.Widgets {
		if keys.sources[w.Source] == "" {
			return refuse("unknown_reference", "source")
		}
		if w.Model != nil && keys.models[*w.Model] == "" {
			return refuse("unknown_reference", "model")
		}
		if _, err := (references{boards: keys.boards, widgets: made}).spec(w.Spec); err != nil {
			return err
		}
		if !isMixed(w.Spec) {
			made[w.Key] = w.Key
		}
	}
	for _, board := range d.Dashboards {
		if _, err := keys.layout(board.Layout); err != nil {
			return err
		}
		if _, err := keys.filters(board.Filters); err != nil {
			return err
		}
	}

	return nil
}

// references say what each name becomes: a key when a package is written, a ULID when it is
// installed. They change only the places that hold a reference, and never look for one in
// SQL or in a text.
type references struct {
	sources, models, widgets, boards map[string]string
}

func (r references) spec(written jsontext.Value) (any, error) {
	tree, err := ordered.Decode(written)
	if err != nil {
		return nil, err
	}
	for _, target := range targets(tree) {
		if err := change(target, "dashboard", r.boards, "drill"); err != nil {
			return nil, err
		}
	}

	// A number that is made with the ones of other widgets is nothing without them.
	cards := inside(inside(inside(inside(tree, "display"), "style"), "mix"), "cards")
	for _, name := range ordered.Entries(cards) {
		if err := change(cards, name, r.widgets, "mix"); err != nil {
			return nil, err
		}
	}

	return withoutGoals(tree), nil
}

// isMixed tells whether the number of a widget is made with the ones of others. It cannot be in
// the one of another, and is installed after the ones that it reads.
func isMixed(spec jsontext.Value) bool {
	tree, err := ordered.Decode(spec)

	return err == nil && inside(inside(inside(tree, "display"), "style"), "mix") != nil
}

// withoutGoals takes out the goals of the organization, whose numbers are its own business, and
// the ones of other cards, which may not be in the file. A
// gauge that had only one of them to end at shows its number.
func withoutGoals(tree any) any {
	if inside(inside(tree, "goal"), "set") != nil {
		tree = without(tree, "goal")
		if display, ok := inside(tree, "display").(*ordered.Map); ok {
			display.Set("type", string(widget.KPIs))
		}
	}
	style, _ := inside(inside(tree, "display"), "style").(*ordered.Map)
	if lines, ok := inside(style, "goals").([]any); ok {
		style.Set("goals", slices.DeleteFunc(lines, func(line any) bool { return inside(line, "set") != nil || inside(line, "card") != nil }))
	}

	return tree
}

func without(tree any, name string) any {
	object, _ := tree.(*ordered.Map)
	rest := &ordered.Map{}
	for key, value := range object.All() {
		if key != name {
			rest.Set(key, value)
		}
	}

	return rest
}

// targets are where the clicks on a widget go: the one of the chart, and the ones of the
// columns of a table.
func targets(spec any) []any {
	drill := inside(inside(spec, "display"), "drill")
	all := []any{inside(drill, "target")}
	for _, column := range ordered.Entries(inside(drill, "columns")) {
		all = append(all, inside(column, "target"))
	}

	return all
}

func (r references) layout(written jsontext.Value) (any, error) {
	tree, err := ordered.Decode(written)
	if err != nil {
		return nil, err
	}
	items, ok := inside(tree, "items").([]any)
	if _, tabs := inside(tree, "tabs").([]any); !ok || !tabs {
		return nil, refuse("invalid_layout", "")
	}
	for _, item := range items {
		if inside(item, "kind") == "text" {
			if err := change(item, "dashboard", r.boards, "layout"); err != nil {
				return nil, err
			}

			continue
		}
		if inside(item, "widget") == nil {
			return nil, refuse("unknown_reference", "layout")
		}
		if err := change(item, "widget", r.widgets, "layout"); err != nil {
			return nil, err
		}
	}

	return tree, nil
}

func (r references) filters(written jsontext.Value) (any, error) {
	tree, err := ordered.Decode(written)
	if err != nil {
		return nil, err
	}
	filters, ok := tree.([]any)
	if !ok {
		return nil, refuse("invalid_layout", "")
	}
	for _, filter := range filters {
		if err := change(inside(filter, "optionsSource"), "dataset", r.models, "optionsSource"); err != nil {
			return nil, err
		}
	}

	return tree, nil
}

func inside(tree any, name string) any {
	object, _ := tree.(*ordered.Map)
	if object == nil {
		return nil
	}
	value, _ := object.Get(name)

	return value
}

func change(object any, name string, to map[string]string, field string) error {
	value := inside(object, name)
	if value == nil {
		return nil
	}
	from, _ := value.(string)
	if to[from] == "" {
		return refuse("unknown_reference", field)
	}
	object.(*ordered.Map).Set(name, to[from])

	return nil
}

func sorted[V any](named map[string]V) []string { return slices.Sorted(maps.Keys(named)) }
