package tools

import (
	"strconv"

	"go.laravel.com/web"

	"app/access"
	"app/handlers/glossary"
	"app/handlers/goals"
	"app/handlers/lineage"
	"app/handlers/versions"
	"app/models"
)

var term = Argument{Name: "termUlid", Type: text, Required: true}

// meaning has the tools about what the words mean, who uses what, and how it was before.
var meaning = []Tool{{
	Name: "get_glossary",
	Description: "What the words of this organization mean, as its people wrote it. Read it before you choose a metric or a filter " +
		"for a word of the business, as in \"active customers\" or \"churn\".",
	Minimum:   models.Viewer,
	Arguments: []Argument{{Name: "search", Type: text, Description: "Part of the word or of its meaning."}},
	run: func(c *call) (any, error) {
		found, err := c.send(c, request{handler: glossary.Index, body: c.only("search")})

		return map[string]any{"terms": found.Data}, err
	},
}, {
	Name: "list_goals",
	Description: "What the organization wants of its metrics: each goal with its model and metric. A widget of that model draws it with " +
		"{set: ulid} in style.goals, or follows it with goal: {set, unit} in a gauge. Prefer them to a number that you would write yourself.",
	Minimum: models.Viewer,
	run: func(c *call) (any, error) {
		found, err := c.send(c, request{handler: goals.Index})

		return map[string]any{"goals": found.Data}, err
	},
}, {
	Name: "get_goal_progress",
	Description: "How one goal of the organization is doing now: the value, the goal of this month (or year, or day), what is expected by today, " +
		"the projection and the state. Null when nothing is wanted now.",
	Minimum:   models.Viewer,
	Counts:    true,
	Arguments: []Argument{{Name: "goalUlid", Type: text, Required: true}},
	run: func(c *call) (any, error) {
		found, err := c.send(c, request{
			handler: goals.Now, limits: []web.Middleware{access.ThrottleRenders{}}, path: map[string]string{"goal": c.text("goalUlid")},
		})

		return map[string]any{"now": found.Data}, err
	},
}, {
	Name: "create_term",
	Description: "Add a word to the glossary with what it means here. Everybody reads it, and so does every assistant: " +
		"write what the person said, and do not make a meaning up.",
	Minimum:   models.Editor,
	Writes:    true,
	Arguments: []Argument{{Name: "name", Type: text, Required: true}, {Name: "definition", Type: text, Required: true}},
	run: func(c *call) (any, error) {
		return c.given("term", request{handler: glossary.Store, body: c.only("name", "definition")})
	},
}, {
	Name:        "update_term",
	Description: "Change a word of the glossary or its meaning. get_glossary has the ulids.",
	Minimum:     models.Editor,
	Writes:      true,
	Arguments:   []Argument{term, {Name: "name", Type: text}, {Name: "definition", Type: text}},
	run: func(c *call) (any, error) {
		return c.given("term", request{handler: glossary.Update, path: at(c.text("termUlid")), body: c.only("name", "definition")})
	},
}, {
	Name:        "delete_term",
	Description: "Move a word of the glossary to the trash. A person can bring it back for some weeks.",
	Minimum:     models.Editor,
	Destructive: true,
	Arguments:   []Argument{term, confirm},
	run: func(c *call) (any, error) {
		return c.deleted(glossary.Destroy, c.text("termUlid"))
	},
}, {
	Name: "get_dataset_usage",
	Description: "Which widgets use each field, metric and segment of a semantic model. ALWAYS call this before update_dataset removes, " +
		"renames or redefines one, and tell the person what will change.",
	Minimum:   models.Viewer,
	Arguments: []Argument{dataset},
	run: func(c *call) (any, error) {
		found, err := c.send(c, request{handler: lineage.Usage, path: at(c.text("datasetUlid"))})

		return map[string]any{"usedBy": found.Data}, err
	},
}, {
	Name: "list_versions",
	Description: "What a semantic model or a widget was each time somebody saved it, newest first: who, when, and which parts changed. " +
		"Send datasetUlid or widgetUlid. restore_version takes the numbers.",
	Minimum: models.Editor,
	Arguments: []Argument{
		{Name: "datasetUlid", Type: text}, {Name: "widgetUlid", Type: text},
		{Name: "name", Type: text, Description: "Only the versions that changed this metric, field or segment of the model."},
	},
	run: func(c *call) (any, error) {
		kind, ulid, err := c.versioned()
		if err != nil {
			return nil, err
		}
		found, err := c.send(c, request{handler: versions.Index(kind), path: at(ulid), body: c.only("name")})

		return map[string]any{"versions": found.Data}, err
	},
}, {
	Name: "restore_version",
	Description: "Bring back what a semantic model or a widget was in a version. It is saved as a new version, and nothing is lost. " +
		"It is refused when widgets would lose something or have other numbers: only a person can go on then, in the studio.",
	Minimum: models.Editor,
	Writes:  true,
	Arguments: []Argument{
		{Name: "datasetUlid", Type: text}, {Name: "widgetUlid", Type: text},
		{Name: "version", Type: integer, Description: "A number from list_versions.", Required: true},
		{Name: "name", Type: text, Description: "Bring back only this metric, field or segment of the model."},
	},
	run: func(c *call) (any, error) {
		kind, ulid, err := c.versioned()
		if err != nil {
			return nil, err
		}
		path := at(ulid)
		number, _ := c.number("version")
		path["version"] = strconv.FormatFloat(number, 'f', -1, 64)
		found, err := c.send(c, request{handler: versions.Restore(kind), path: path, body: c.only("name")})

		return map[string]any{"version": found.Data}, err
	},
}}

// versioned is the model or the widget that a call is about.
func (c *call) versioned() (kind models.Kind, ulid string, err error) {
	model, widget := c.text("datasetUlid"), c.text("widgetUlid")
	if (model == "") == (widget == "") {
		return "", "", refused("datasetUlid", "Send either datasetUlid or widgetUlid.")
	}
	if widget != "" {
		return models.WidgetKind, widget, nil
	}

	return models.DatasetKind, model, nil
}
