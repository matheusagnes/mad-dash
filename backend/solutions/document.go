// Package solutions takes dashboards out as a file, with everything they need, and installs
// the file in another organization.
package solutions

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"

	"app/engine/dashboard"
	"app/engine/failure"
	"app/engine/ordered"
	"app/engine/places"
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
	maxItems     = dashboard.MaxParts
	maxMaps      = 50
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
	mapKind    Kind = "maps"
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
	Maps       []Map    `json:"maps,omitzero"`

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

// Map is one that the organization drew. It goes along, because its cards are nothing without it.
type Map struct {
	Key     string         `json:"key"`
	Name    string         `json:"name"`
	Drawing jsontext.Value `json:"drawing"` // as places.Region has it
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
	parts := []string{"format", "version", "key", "name", string(sourceKind), string(modelKind), string(widgetKind), string(boardKind), string(mapKind)}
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
		input.F("dashboards.*.layout", "present|array:tabs,items,manualFilters,width,filterBar,scenarios,form,figures"),
		input.F("dashboards.*.layout.tabs", fmt.Sprintf("present|array|max:%d", maxTabs)),
		input.F("dashboards.*.layout.tabs.*", "array"),
		input.F("dashboards.*.layout.items", fmt.Sprintf("present|array|max:%d", maxItems)),
		input.F("dashboards.*.layout.items.*", "array"),
		input.F("dashboards.*.layout.figures", fmt.Sprintf("sometimes|array|max:%d", dashboard.MaxFigures)),
		input.F("dashboards.*.layout.figures.*", "array"),
		input.F("dashboards.*.filters", "present|array"),
		input.F("dashboards.*.filters.*", "array"),
		input.F("dashboards.*.refreshIntervalS", "nullable|integer", input.In("30", "60", "300", "900", "1800")),
	}
	fields = append(fields,
		input.F("maps", fmt.Sprintf("sometimes|array|max:%d", maxMaps)),
		input.F("maps.*", "array:key,name,drawing"),
		input.F("maps.*.key", "required", isKey, "distinct:strict"),
		input.F("maps.*.name", "required|string|max:80", "distinct:strict"),
		input.F("maps.*.drawing", "required|array"),
	)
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
	keys := References{Sources: map[string]string{}, Models: map[string]string{}, Widgets: map[string]string{}, Boards: map[string]string{}, Maps: map[string]string{}}
	for _, drawn := range d.Maps {
		keys.Maps[drawn.Key] = drawn.Key
	}
	for _, source := range d.Sources {
		keys.Sources[source.Key] = source.Key
	}
	for _, model := range d.Models {
		keys.Models[model.Key] = model.Key
	}
	for _, w := range d.Widgets {
		keys.Widgets[w.Key] = w.Key
	}
	for _, board := range d.Dashboards {
		keys.Boards[board.Key] = board.Key
	}

	for _, model := range d.Models {
		if keys.Sources[model.Source] == "" {
			return refuse("unknown_reference", "source")
		}
	}
	made := map[string]bool{} // the ones that are installed before
	for _, w := range d.Widgets {
		if keys.Sources[w.Source] == "" {
			return refuse("unknown_reference", "source")
		}
		if w.Model != nil && keys.Models[*w.Model] == "" {
			return refuse("unknown_reference", "model")
		}
		if _, err := keys.Spec(w.Spec); err != nil {
			return err
		}
		if slices.ContainsFunc(mixed(w.Spec), func(key string) bool { return !made[key] }) {
			return refuse("unknown_reference", "mix")
		}
		made[w.Key] = true
	}
	for _, board := range d.Dashboards {
		if _, err := keys.Layout(board.Layout); err != nil {
			return err
		}
		if _, err := keys.Filters(board.Filters); err != nil {
			return err
		}
	}

	return nil
}

// References say what each name becomes: a key when a package is written, a ULID when it is
// installed. They change only the places that hold a reference, and never look for one in
// SQL or in a text.
type References struct {
	Sources, Models, Widgets, Boards map[string]string
	// Maps are the ones that the organization drew. The others have the same name everywhere.
	Maps map[string]string
	// Goals are the ones of the organization. A nil one leaves them out: their numbers are its
	// own business.
	Goals map[string]string
}

func (r References) Spec(written jsontext.Value) (any, error) {
	tree, err := ordered.Decode(written)
	if err != nil {
		return nil, err
	}
	for _, target := range targets(tree) {
		if err := change(target, "dashboard", r.Boards, "drill"); err != nil {
			return nil, err
		}
	}
	for _, source := range slices.Concat(sources(inside(tree, "query")), sources(inside(tree, "pivot"))) {
		if err := errors.Join(change(source, "model", r.Models, "source"), change(source, "widget", r.Widgets, "source")); err != nil {
			return nil, err
		}
	}
	// A number that is made with the ones of other widgets is nothing without them.
	cards := mix(tree)
	for name := range ordered.Entries(cards) {
		if err := change(cards, name, r.Widgets, "mix"); err != nil {
			return nil, err
		}
	}
	style := inside(inside(tree, "display"), "style")
	if region, _ := inside(style, "region").(string); places.IsOwn(region) {
		if err := change(style, "region", r.Maps, "region"); err != nil {
			return nil, err
		}
	}
	if r.Goals == nil {
		return withoutGoals(tree), nil
	}
	for _, limit := range limits(tree) {
		if err := errors.Join(change(limit, "set", r.Goals, "goal"), change(limit, "card", r.Widgets, "goal")); err != nil {
			return nil, err
		}
	}

	return tree, change(inside(tree, "goal"), "set", r.Goals, "goal")
}

// mix has the widgets whose numbers make the one of this one, by their names in its formula.
func mix(spec any) any {
	return inside(inside(inside(inside(spec, "display"), "style"), "mix"), "cards")
}

// mixed are the ones of mix. They are installed before the widget that reads them.
func mixed(written jsontext.Value) []string {
	spec, err := ordered.Decode(written)
	if err != nil {
		return nil
	}
	var all []string
	for _, card := range ordered.Entries(mix(spec)) {
		if name, _ := card.(string); name != "" {
			all = append(all, name)
		}
	}

	return all
}

// limits are what the numbers of a widget are read against: its goals, the bands of a gauge and the
// rules of color. Each of them may name another widget.
func limits(spec any) []any {
	style := inside(inside(spec, "display"), "style")
	var all []any
	for _, name := range []string{"goals", "zones", "conditions"} {
		for _, limit := range ordered.Entries(inside(style, name)) {
			all = append(all, limit)
		}
	}

	return all
}

// withoutGoals takes out the goals of the organization, and what comes from other cards, which may
// not be in the file. A gauge that had only one of them to end at shows its number.
func withoutGoals(tree any) any {
	display, _ := inside(tree, "display").(*ordered.Map)
	isGauge := inside(display, "type") == string(widget.Gauge)
	isElsewhere := func(limit any) bool { return inside(limit, "set") != nil || inside(limit, "card") != nil }
	if inside(inside(tree, "goal"), "set") != nil && display != nil {
		tree = without(tree, "goal")
		display.Set("type", string(widget.KPIs))
	}
	style, _ := inside(display, "style").(*ordered.Map)
	if goals, ok := inside(style, "goals").([]any); ok {
		left := slices.DeleteFunc(slices.Clone(goals), isElsewhere)
		style.Set("goals", left)
		hasEnd := inside(style, "max") != nil || inside(inside(tree, "map"), "maxCol") != nil || inside(tree, "goal") != nil
		if isGauge && len(goals) > 0 && len(left) == 0 && !hasEnd {
			display.Set("type", string(widget.KPIs))
			if value, _ := inside(inside(tree, "map"), "valueCol").(string); value != "" {
				item, shown := &ordered.Map{}, &ordered.Map{}
				item.Set("col", value)
				shown.Set("items", []any{item})
				tree.(*ordered.Map).Set("map", shown)
			}
		}
	}
	// Without one of them, the next band and the next rule would take its place.
	if zones, ok := inside(style, "zones").([]any); ok && slices.ContainsFunc(zones, isElsewhere) {
		style.Set("zones", []any{})
	}
	if rules, ok := inside(style, "conditions").([]any); ok {
		var gone []any
		for _, rule := range rules {
			if isElsewhere(rule) {
				gone = append(gone, inside(rule, "col"))
			}
		}
		style.Set("conditions", slices.DeleteFunc(slices.Clone(rules), func(rule any) bool { return slices.Contains(gone, inside(rule, "col")) }))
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

// sources are what a question reads besides its model, in all of its steps.
func sources(question any) []any {
	all := []any{inside(question, "source")}
	for _, join := range ordered.Entries(inside(question, "joins")) {
		all = append(all, inside(join, "source"))
	}
	for _, step := range ordered.Entries(inside(question, "steps")) {
		all = append(all, sources(step)...)
	}

	return all
}

// CardsRead are the ones that a spec leads to by the names of a file: Answers, which its
// questions and its formula read, and Goals, whose numbers its own are read against.
func CardsRead(spec any) (answers, goals []string) {
	for _, source := range slices.Concat(sources(inside(spec, "query")), sources(inside(spec, "pivot"))) {
		if name, _ := inside(source, "widget").(string); name != "" {
			answers = append(answers, name)
		}
	}
	for _, card := range ordered.Entries(mix(spec)) {
		if name, _ := card.(string); name != "" {
			answers = append(answers, name)
		}
	}
	for _, limit := range limits(spec) {
		if name, _ := inside(limit, "card").(string); name != "" {
			goals = append(goals, name)
		}
	}

	return answers, goals
}

// ownMap is the ULID of the map of the organization that a spec draws, or empty.
func ownMap(spec any) string {
	if region, _ := inside(inside(inside(spec, "display"), "style"), "region").(string); places.IsOwn(region) {
		return region
	}

	return ""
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

func (r References) Layout(written jsontext.Value) (any, error) {
	tree, err := ordered.Decode(written)
	if err != nil {
		return nil, err
	}
	items, ok := inside(tree, "items").([]any)
	if _, tabs := inside(tree, "tabs").([]any); !ok || !tabs {
		return nil, refuse("invalid_layout", "")
	}
	figures, _ := inside(tree, "figures").([]any)
	for _, figure := range figures {
		if err := change(figure, "widget", r.Widgets, "layout"); err != nil {
			return nil, err
		}
	}
	for _, item := range items {
		if inside(item, "kind") == "text" {
			if err := errors.Join(change(item, "dashboard", r.Boards, "layout"), r.widgets(inside(item, "spots"))); err != nil {
				return nil, err
			}
			cards := inside(item, "cards")
			for name := range ordered.Entries(cards) {
				if err := change(cards, name, r.Widgets, "layout"); err != nil {
					return nil, err
				}
			}

			continue
		}
		if err := errors.Join(r.widgets([]any{item}), r.widgets(inside(item, "with"))); err != nil {
			return nil, err
		}
	}

	return tree, nil
}

// widgets are the ones of a list of cards, or of numbers over a picture.
func (r References) widgets(list any) error {
	for _, one := range ordered.Entries(list) {
		if inside(one, "widget") == nil {
			return refuse("unknown_reference", "layout")
		}
		if err := change(one, "widget", r.Widgets, "layout"); err != nil {
			return err
		}
	}

	return nil
}

func (r References) Filters(written jsontext.Value) (any, error) {
	tree, err := ordered.Decode(written)
	if err != nil {
		return nil, err
	}
	filters, ok := tree.([]any)
	if !ok {
		return nil, refuse("invalid_layout", "")
	}
	for _, filter := range filters {
		if err := change(inside(filter, "optionsSource"), "dataset", r.Models, "optionsSource"); err != nil {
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
