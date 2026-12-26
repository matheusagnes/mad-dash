package tools

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/url"
	"unicode/utf8"

	"go.laravel.com/web"

	"app/access"
	"app/handlers/widgets"
	"app/models"
)

var (
	drawing = Argument{Name: "widgetUlid", Type: text, Required: true}
	kind    = Argument{Name: "kind", Type: text, Enum: []string{"sql", "model", "pivot"}, Required: true}
	spec    = Argument{Name: "spec", Type: object, Description: "See mad-dash://reference/widget-spec.", Required: true}
	about   = []Argument{
		{Name: "dataSourceUlid", Type: text, Description: "Required for kind=sql. A model already knows its connection."},
		{Name: "datasetUlid", Type: text, Description: "Required for kind=model and kind=pivot."},
	}
	values = Argument{Name: "params", Type: object, Description: `Values for the params the spec declares, such as {"country": "BR"}.`}
)

var drawings = []Tool{{
	Name:        "list_widgets",
	Description: "List widgets, without their specs to keep the answer small: call get_widget for one.",
	Minimum:     models.Viewer,
	Arguments:   append([]Argument{{Name: "kind", Type: text, Enum: kind.Enum}}, paged...),
	run: func(c *call) (any, error) {
		query := url.Values{}
		if kind := c.text("kind"); kind != "" {
			query.Set("kind", kind)
		}

		return c.index("widgets", widgets.Index, query, pick("ulid", "name", "description", "kind", "dataSource", "dataset", "updatedAt"))
	},
}, {
	Name:        "get_widget",
	Description: "One widget with its whole spec. Read this before update_widget, so that you edit the real document.",
	Minimum:     models.Viewer,
	Arguments:   []Argument{drawing},
	run: func(c *call) (any, error) {
		found, err := c.send(c, request{handler: widgets.Show, path: at(c.text("widgetUlid"))})

		return found.Data, err
	},
}, {
	Name: "preview_widget",
	Description: "Check and draw a widget that is NOT saved. ALWAYS call this before create_widget or update_widget: " +
		"a refusal says which field is wrong, so you can fix the spec and try again. " +
		"Whoever only reads asks a model with it, and cannot use kind=sql.",
	Minimum:   models.Viewer,
	Draws:     true,
	Arguments: append([]Argument{kind, spec, values}, about...),
	Counts:    true,
	run: func(c *call) (any, error) {
		return c.drawn(request{
			handler: widgets.Preview, limits: []web.Middleware{access.ThrottleQueries{}},
			body: c.only("kind", "spec", "params", "dataSourceUlid", "datasetUlid"),
		})
	},
}, {
	Name: "create_widget",
	Description: "Create a widget from a spec that preview_widget already accepted. " +
		"Returns its ulid, which update_dashboard needs to place it.",
	Minimum:   models.Editor,
	Writes:    true,
	Arguments: append([]Argument{{Name: "name", Type: text, Required: true}, kind, spec, description}, about...),
	run: func(c *call) (any, error) {
		return c.saved(request{handler: widgets.Store, body: c.only("name", "kind", "spec", "description", "dataSourceUlid", "datasetUlid")}, "widget")
	},
}, {
	Name: "update_widget",
	Description: "Update a widget. What is left out stays as it is, but `spec` REPLACES the stored one: " +
		"get_widget first, edit it, preview_widget, and send it whole.",
	Minimum: models.Editor,
	Writes:  true,
	Arguments: []Argument{
		drawing, {Name: "name", Type: text}, description,
		{Name: "spec", Type: object, Description: "The whole new spec."},
	},
	run: func(c *call) (any, error) {
		return c.saved(request{handler: widgets.Update, path: at(c.text("widgetUlid")), body: c.only("name", "description", "spec")}, "widget")
	},
}, {
	Name:        "render_widget",
	Description: "Draw a saved widget. Use it to check the numbers after building, and to show a chart to the person.",
	Minimum:     models.Viewer,
	Draws:       true,
	Arguments: []Argument{drawing, values, {Name: "reading", Type: object, Description: "How to read a table, over all its rows: " +
		`{"page": 1, "size": 100, "sort": {"column": "revenue", "dir": "desc"}, "where": [{"column": "state", "op": "=", "value": "SP"}]}. ` +
		`To open a point of a card: {"path": [{"at": {"@0": "SP"}, "by": {"field": "city"}}]}, where "@0" is the value of its first group; ` +
		`"records": "revenue" in place of "by" lists the rows behind that metric.`}},
	Counts: true,
	run: func(c *call) (any, error) {
		return c.drawn(request{
			handler: widgets.Render, limits: []web.Middleware{access.ThrottleRenders{}},
			path: at(c.text("widgetUlid")), body: c.only("params", "reading"),
		})
	},
}, {
	Name: "list_figures",
	Description: "The numbers of a saved widget that a text of a dashboard or of a document can tell, with the name of each one: the total, the largest, " +
		"the change. A text names them, and never has the number typed in it. See mad-dash://reference/dashboard-layout.",
	Minimum:   models.Viewer,
	Arguments: []Argument{drawing, values},
	Counts:    true,
	run: func(c *call) (any, error) {
		found, err := c.send(c, request{
			handler: widgets.Figures, limits: []web.Middleware{access.ThrottleRenders{}},
			path: at(c.text("widgetUlid")), body: c.only("params"),
		})

		return map[string]any{"series": found.Data}, err
	},
}, {
	Name: "delete_widget",
	Description: "Move a widget to the trash and take it off the drafts that use it. A person can bring it back for some weeks, " +
		"but not to its places.",
	Minimum:     models.Editor,
	Destructive: true,
	Arguments:   []Argument{drawing, confirm},
	run: func(c *call) (any, error) {
		return c.deleted(widgets.Destroy, c.text("widgetUlid"))
	},
}}

// What fits of a drawing in an answer. A model does not need every row to see that the
// numbers make sense.
const maxDrawing = 4000

func (c *call) drawn(asked request) (any, error) {
	given, err := c.send(c, asked)
	if err != nil {
		return nil, err
	}
	var shown struct {
		Block   jsontext.Value `json:"block"`
		Columns jsontext.Value `json:"columns"`
	}
	if err := json.Unmarshal(given.Data, &shown); err != nil {
		return nil, err
	}
	c.drawing = shown.Block
	block := string(shown.Block)
	cut := len(block) > maxDrawing
	if cut {
		end := maxDrawing
		for !utf8.RuneStart(block[end]) {
			end--
		}
		block = block[:end]
	}

	return struct {
		Block     string         `json:"block"`
		Truncated bool           `json:"truncated"`
		Columns   jsontext.Value `json:"columns"`
		Meta      jsontext.Value `json:"meta"`
	}{block, cut, shown.Columns, given.Meta}, nil
}

func (c *call) deleted(handler web.Handler, ulid string) (any, error) {
	if _, err := c.send(c, request{handler: handler, path: at(ulid)}); err != nil {
		return nil, err
	}

	return map[string]string{"deleted": ulid}, nil
}
