package dashboard_test

import (
	"cmp"
	"database/sql"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"app/engine/block"
	"app/engine/dashboard"
	"app/engine/failure"
	"app/engine/model"
	"app/engine/ordered"
	"app/engine/params"
	"app/engine/pivot"
	"app/engine/reference"
	"app/engine/result"
	"app/engine/sqlgen"
	"app/engine/widget"
)

type recorded struct {
	path      string
	Databases map[string]string `json:"databases"`
	Before    struct {
		Dashboards []struct {
			ID        int
			ULID      string
			Layout    string `json:"layout_json"`
			Filters   string `json:"filters_json"`
			Published *int   `json:"published_version_id"`
		}
		Versions []struct {
			ID        int
			Dashboard int `json:"dashboard_id"`
			Version   int
			Snapshot  string
		} `json:"dashboard_versions"`
		Widgets []struct {
			ULID    string
			Kind    string
			Spec    string
			Dataset *int `json:"dataset_id"`
		}
		Datasets []struct {
			ID         int
			ULID       string
			Definition string
		}
		Links []struct {
			Dashboard int `json:"dashboard_id"`
		} `json:"public_links"`
		Users []struct {
			ID int
		}
		Members []struct {
			User int `json:"user_id"`
			Role string
		} `json:"organization_user"`
	} `json:"before"`
	Actor struct {
		ID int
	} `json:"actor"`
	Request struct {
		Method  string
		URI     string
		Headers map[string]any
		Body    body
	} `json:"request"`
	Response struct {
		Status int
		Body   body
	} `json:"response"`
}

type body struct {
	Kind  string
	Value any
}

func (b body) decode(t *testing.T) *ordered.Map {
	text, _ := b.Value.(string)
	object, _ := decode(t, text).(*ordered.Map)

	return object
}

func eachRequest(t *testing.T, tests string, check func(t *testing.T, c recorded)) {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(reference.Dir(t), "cases", "Feature", tests, "*.json"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no recorded requests: %v", err)
	}
	for _, path := range paths {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		c := recorded{path: path}
		if err := json.Unmarshal(content, &c, json.MatchCaseInsensitiveNames(true)); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		t.Run(strings.TrimSuffix(filepath.Base(path), ".json"), func(t *testing.T) { check(t, c) })
	}
}

func decode(t *testing.T, text string) any {
	t.Helper()
	value, err := ordered.Decode([]byte(cmp.Or(text, "null")))
	if err != nil {
		t.Fatalf("%v in %s", err, text)
	}

	return value
}

func at(value any, path ...string) any {
	for _, key := range path {
		object, _ := value.(*ordered.Map)
		if object == nil {
			return nil
		}
		value, _ = object.Get(key)
	}

	return value
}

// document reads a layout in the form of today. The recording also has bare lists of
// items, which nothing writes any more, and names of operators that are no longer taken.
func document(t *testing.T, layout, filters any) dashboard.Board {
	t.Helper()
	if items, ok := layout.([]any); ok {
		object := &ordered.Map{}
		object.Set("items", items)
		layout = object
	}
	items, _ := at(layout, "items").([]any)
	for _, item := range items {
		for _, binding := range ordered.Entries(at(item, "bindings")) {
			if at(binding, "op") == "eq" {
				binding.(*ordered.Map).Set("op", "=")
			}
		}
	}
	var board dashboard.Board
	var err error
	if board.Layout, err = dashboard.ParseLayout(layout); err != nil {
		t.Fatal(err)
	}
	if filters == nil {
		filters = []any{}
	}
	if board.Filters, err = dashboard.ParseFilters(filters); err != nil {
		t.Fatal(err)
	}

	return board
}

// ask is a recorded request to draw one widget, and what it was drawn with.
type ask struct {
	board    dashboard.Board
	widgets  map[string]dashboard.Widget
	specs    map[string]*widget.Spec
	access   dashboard.Access
	sent     dashboard.Sent
	ulid     string
	database string
	outside  bool
}

func prepare(t *testing.T, c recorded) *ask {
	t.Helper()
	uri, err := url.Parse(c.Request.URI)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(uri.Path, "/")
	query := uri.Query()
	a := &ask{widgets: map[string]dashboard.Widget{}, specs: map[string]*widget.Spec{}}
	for _, file := range c.Databases {
		a.database = filepath.Join(reference.Dir(t), file)
	}
	if i := slices.Index(parts, "widgets"); i > 0 {
		a.ulid = parts[i+1]
	}

	version, dashboardID := 0, 0
	useDraft := false
	switch {
	case strings.HasPrefix(uri.Path, "/api/embed/"):
		token, _ := c.Request.Headers["authorization"].(string)
		_, token, _ = strings.Cut(token, ".")
		token, _, _ = strings.Cut(token, ".")
		text, _ := base64.RawURLEncoding.DecodeString(token)
		claims := decode(t, string(text))
		a.outside = true
		for _, d := range c.Before.Dashboards {
			if d.ULID == at(claims, "dash") {
				dashboardID, version = d.ID, *cmp.Or(d.Published, new(0))
			}
		}
		if pinned, ok := at(claims, "ver").(int64); ok {
			version = int(pinned)
		}
		a.access.Locked = map[string]any{}
		for name, value := range ordered.Entries(at(claims, "params")) {
			a.access.Locked[name] = value
		}
		for _, name := range ordered.Entries(at(claims, "allow")) {
			a.access.Allowed = append(a.access.Allowed, name.(string))
		}
	case strings.HasPrefix(uri.Path, "/api/public/"):
		a.outside = true
		dashboardID = c.Before.Links[0].Dashboard
		for _, d := range c.Before.Dashboards {
			if d.ID == dashboardID && d.Published != nil {
				version = *d.Published
			}
		}
	default:
		a.access.Studio = true
		for _, d := range c.Before.Dashboards {
			if d.ULID != query.Get("dash") {
				continue
			}
			editor := false
			for _, member := range c.Before.Members {
				editor = editor || member.User == c.Actor.ID && member.Role != "viewer"
			}
			useDraft, err = dashboard.UsesDraft(editor, query.Get("mode") == "draft", d.Published != nil)
			if err != nil {
				t.Fatal(err)
			}
			dashboardID = d.ID
			if useDraft {
				a.board = document(t, decode(t, d.Layout), decode(t, d.Filters))
			} else {
				version = *d.Published
			}
		}
	}

	if useDraft {
		for _, w := range c.Before.Widgets {
			var definition any
			for _, d := range c.Before.Datasets {
				if w.Dataset != nil && d.ID == *w.Dataset {
					definition = decode(t, d.Definition)
				}
			}
			a.add(t, w.ULID, w.Kind, decode(t, w.Spec), definition)
		}
	} else {
		for _, v := range c.Before.Versions {
			if v.ID != version && !(v.Dashboard == dashboardID && v.Version == version) {
				continue
			}
			snapshot := decode(t, v.Snapshot)
			a.board = document(t, at(snapshot, "layout"), at(snapshot, "filters"))
			for ulid, w := range ordered.Entries(at(snapshot, "widgets")) {
				var definition any
				if dataset, ok := at(w, "dataset").(string); ok {
					definition = at(snapshot, "datasets", dataset, "definition")
				}
				a.add(t, ulid, at(w, "kind").(string), at(w, "spec"), definition)
			}
		}
	}
	if strings.HasPrefix(uri.Path, "/api/public/") {
		for _, filter := range a.board.Filters {
			a.access.Allowed = append(a.access.Allowed, filter.Key)
		}
	}
	if a.sent.Filters, err = dashboard.ParseValues(query.Get("filters")); err == nil {
		a.sent.Params, err = dashboard.ParseValues(query.Get("params"))
	}
	if err != nil {
		var refused *failure.Error
		if errors.As(err, &refused) && refused.Status == c.Response.Status {
			return nil
		}
		t.Fatal(err)
	}

	return a
}

func (a *ask) add(t *testing.T, ulid, kind string, written, definition any) {
	t.Helper()
	spec, err := widget.Parse(widget.Kind(kind), written)
	if err != nil {
		t.Skip("a widget that can no longer be stored: ", err)
	}
	w := dashboard.Widget{Params: map[string]any{}}
	if definition != nil {
		parsed, err := model.Parse(definition)
		if err != nil {
			t.Skip("a model that can no longer be stored: ", err)
		}
		for _, param := range parsed.Params {
			w.Params[param.Name] = param.Default
		}
		if w.Model, err = sqlgen.Prepare(parsed); err != nil {
			t.Skip("a model that can no longer be stored: ", err)
		}
	}
	for _, param := range spec.Params {
		w.Params[param.Name] = param.Default
	}
	a.widgets[ulid], a.specs[ulid] = w, spec
}

// answer asks the recorded database, like the route that draws a widget will do.
func (a *ask) answer(t *testing.T, applied *dashboard.Applied) (columns []string, rows [][]any, err error) {
	t.Helper()
	w, spec := a.widgets[a.ulid], a.specs[a.ulid]
	values := map[string]any{}
	for _, param := range spec.Params {
		sent, ok := applied.Params[param.Name]
		if !ok {
			sent = param.Default
		}
		if _, problem := sqlgen.FillParam(values, param.InSQL(), sent, today); problem != "" {
			return nil, nil, failure.New(failure.InvalidParams, problem, nil)
		}
	}
	filtered := func(filters []model.Filter) []model.Filter {
		var out []model.Filter
		for _, filter := range filters {
			if filter.Param != "" {
				filter.Value = values[filter.Param]
				if filter.Value == nil {
					continue
				}
			}
			out = append(out, filter)
		}

		return append(out, applied.Conditions...)
	}

	options := sqlgen.Options{MaxRows: 1000, Rows: sqlgen.EveryRow}
	if w.Model != nil {
		if options.Params, err = sqlgen.ResolveParams(w.Model, applied.Params, today); err != nil {
			return nil, nil, err
		}
	}
	var text string
	var args []any
	switch spec.Kind {
	case widget.SQL:
		text, args, err = params.Bind(spec.SQL, "sqlite", values)
	case widget.Model:
		question := *spec.Query
		question.Filters = filtered(question.Filters)
		var query *sqlgen.Query
		if query, err = sqlgen.Build(w.Model, question, "sqlite", options); err == nil {
			text, args = query.SQL, query.Args
			for _, column := range query.Columns {
				columns = append(columns, column.Ref)
			}
		}
	case widget.Pivot:
		table := *spec.Pivot
		table.Filters = filtered(table.Filters)
		var plan *pivot.Plan
		if plan, err = pivot.New(w.Model, table, "sqlite", options); err == nil {
			text, args = plan.Query.SQL, plan.Query.Args
		}
	}
	if err != nil {
		return nil, nil, err
	}

	db, err := sql.Open("sqlite", "file:"+a.database+"?mode=ro&immutable=1")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	found, err := db.Query(text, args...)
	if err != nil {
		t.Fatalf("%v in %s", err, text)
	}
	defer found.Close()
	names, _ := found.Columns()
	if columns == nil {
		columns = names
	}
	for found.Next() {
		row := make([]any, len(names))
		into := make([]any, len(names))
		for i := range row {
			into[i] = &row[i]
		}
		if err := found.Scan(into...); err != nil {
			t.Fatal(err)
		}
		rows = append(rows, row)
	}

	return columns, rows, found.Err()
}

// TestRecordedAnswers asks the recorded databases with the filters of each request, in the
// studio, in an embed with its locks and in a public link.
func TestRecordedAnswers(t *testing.T) {
	compared := map[string]int{}
	check := func(t *testing.T, c recorded) {
		uri := c.Request.URI
		path, _, _ := strings.Cut(uri, "?")
		if c.Request.Method != "GET" || !strings.HasSuffix(path, "/render") || c.Response.Status != 200 && c.Response.Status != 422 ||
			!strings.Contains(uri, "dash=") && strings.HasPrefix(uri, "/api/v1/") {
			t.Skip("not a widget of a dashboard")
		}
		wanted := c.Response.Body.decode(t)
		a := prepare(t, c)
		if a == nil {
			return
		}
		w, spec := a.widgets[a.ulid], a.specs[a.ulid]
		if spec == nil {
			t.Skip("not a recorded widget")
		}

		applied, err := a.board.Resolve(a.ulid, w, a.access, a.sent, today)
		var columns []string
		var rows [][]any
		if err == nil {
			columns, rows, err = a.answer(t, applied)
		}
		if err != nil {
			var refused *failure.Error
			if !errors.As(err, &refused) || refused.Status != c.Response.Status || refused.Code != at(wanted, "error", "code") {
				t.Fatalf("got %v, want %d %v", err, c.Response.Status, at(wanted, "error", "code"))
			}
			if want := at(wanted, "error", "details", "reason"); want != nil && at(refused.Details, "reason") != want {
				t.Fatalf("got reason %v, want %v", at(refused.Details, "reason"), want)
			}
			compared["refused"]++

			return
		}
		if c.Response.Status != 200 {
			t.Fatalf("got %d rows, want to be refused with %v", len(rows), at(wanted, "error", "code"))
		}
		if want := at(wanted, "meta", "rowCount"); int64(len(rows)) != want {
			t.Fatalf("got %d rows, want %v", len(rows), want)
		}
		compared[string(spec.Kind)]++

		emit, drill := spec.Emit(), spec.Display.Drill
		if a.outside {
			if drill = dashboard.Outside(drill, emit, a.board.Filters); drill != nil {
				emit = drill.Emit
			}
		}
		click, _, err := dashboard.OnClick(drill, emit, a.board.Filters, func(string) (bool, error) { return true, nil })
		if err != nil {
			t.Fatal(err)
		}
		if got, want := asJSON(t, click), at(wanted, "meta", "drill"); !reflect.DeepEqual(got, want) {
			t.Errorf("got click %v, want %v", got, want)
		}

		if spec.Kind == widget.Pivot || at(wanted, "data", "block", "type") != string(spec.Display.Type) {
			return
		}
		data := block.Data{Rows: rows}
		types := result.Normalize("sqlite", make([]string, len(columns)), rows)
		for i, name := range columns {
			data.Columns = append(data.Columns, block.Column{Name: name, Type: types[i]})
		}
		drawn, err := block.Build(data, block.Spec{Type: spec.Display.Type, Style: spec.Display.Style, Map: spec.Map, Goal: spec.Goal, Emit: emit})
		if err != nil {
			t.Fatal(err)
		}
		if want := at(wanted, "data", "block", "data"); want != nil {
			// A bar without a label used to be hidden, with its value.
			got := slices.DeleteFunc(at(asJSON(t, drawn), "data").([]any), func(item any) bool { return at(item, "label") == "" })
			if a.outside && spec.Display.Drill != nil && spec.Display.Drill.Mode != "filter" {
				// Outside, a chart without a click carries nothing for it.
				for _, item := range want.([]any) {
					item.(*ordered.Map).Set("k", nil)
				}
				for _, item := range got {
					item.(*ordered.Map).Set("k", nil)
				}
			}
			if !reflect.DeepEqual(any(got), want) {
				t.Errorf("got %s, want %s", written(t, got), written(t, want))
			}
			compared["data"]++
		}
	}
	for _, tests := range []string{"DashboardFieldBindingTest", "DashboardPublishTest", "DrillDownTest", "EmbedTest", "PublicLinkTest"} {
		eachRequest(t, tests, check)
	}
	t.Log(compared)
	if compared["model"] < 35 || compared["sql"] < 25 || compared["pivot"] < 8 || compared["refused"] < 6 || compared["data"] < 40 {
		t.Errorf("too few answers were compared: %v", compared)
	}
}

func asJSON(t *testing.T, value any) any {
	t.Helper()
	text, err := json.Marshal(value, json.Deterministic(true))
	if err != nil {
		t.Fatal(err)
	}

	return decode(t, string(text))
}

func written(t *testing.T, value any) string {
	t.Helper()
	out, err := json.Marshal(value, json.Deterministic(true))
	if err != nil {
		t.Fatal(err)
	}

	return string(out)
}

// TestRecordedFilters compares the filters shown in an embed.
func TestRecordedFilters(t *testing.T) {
	compared := 0
	for _, tests := range []string{"DashboardFieldBindingTest", "EmbedTest"} {
		eachRequest(t, tests, func(t *testing.T, c recorded) {
			path, _, _ := strings.Cut(c.Request.URI, "?")
			if !strings.HasPrefix(path, "/api/embed/v1/dashboards/") || strings.HasSuffix(path, "/assistant") || c.Response.Status != 200 {
				t.Skip("not a dashboard in an embed")
			}
			a := prepare(t, c)
			shown, err := a.board.Shown(a.widgets, a.access)
			if err != nil {
				t.Fatal(err)
			}
			want, _ := at(c.Response.Body.decode(t), "data", "filters").([]any)
			if len(shown) != len(want) {
				t.Fatalf("got %d filters, want %d", len(shown), len(want))
			}
			for i, filter := range shown {
				got := asJSON(t, filter)
				for _, key := range []string{"key", "label", "type", "locked", "default", "fixedPerWidget"} {
					if !reflect.DeepEqual(at(got, key), at(want[i], key)) {
						t.Errorf("filter %s: got %s %v, want %v", filter.Key, key, at(got, key), at(want[i], key))
					}
				}
				compared++
			}
		})
	}
	if compared < 15 {
		t.Errorf("only %d filters were compared", compared)
	}
}
