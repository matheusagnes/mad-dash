package tools

import (
	"encoding/json/jsontext"
	"encoding/json/v2"

	"app/handlers/datasets"
	"app/handlers/metrics"
	"app/models"
)

var (
	dataset     = Argument{Name: "datasetUlid", Type: text, Required: true}
	description = Argument{Name: "description", Type: text}
)

var semantic = []Tool{{
	Name: "list_datasets",
	Description: "List semantic models (datasets) with the names of their fields, metrics and segments. " +
		"A widget of kind=model uses these names instead of raw SQL.",
	Minimum:   models.Viewer,
	Arguments: paged,
	run: func(c *call) (any, error) {
		return c.index("datasets", datasets.Index, nil, briefDataset)
	},
}, {
	Name: "list_metrics",
	Description: "The metrics of every semantic model, with who answers for each one, whether an administrator verified it, and the date " +
		"and the fields that it makes sense by. The ones of the library come first: prefer them, and the verified ones.",
	Minimum: models.Viewer,
	Arguments: []Argument{
		{Name: "search", Type: text, Description: "Part of the name or of the description."},
		{Name: "library", Type: boolean, Description: "Only the ones that the organization chose for its library."},
	},
	run: func(c *call) (any, error) {
		found, err := c.send(c, request{handler: metrics.Index, body: c.trusted(c.only("search", "library"))})

		return map[string]any{"metrics": found.Data, "meta": found.Meta}, err
	},
}, {
	Name:        "get_dataset",
	Description: "One semantic model with its full definition (tables, joins, fields, metrics, segments).",
	Minimum:     models.Viewer,
	Arguments:   []Argument{dataset},
	run: func(c *call) (any, error) {
		found, err := c.send(c, request{handler: datasets.Show, path: at(c.text("datasetUlid"))})

		return found.Data, err
	},
}, {
	Name: "create_dataset",
	Description: "Create a semantic model (dataset) over a connection: tables, joins, named fields and metrics. " +
		"A metric is {name, label, agg, field, filter?} with agg sum, avg, count, countDistinct, min, max, median, stddev, variance " +
		"or percentile (and percentile: 90), or {name, label, expression} to calculate with other metrics: " +
		"\"revenue / orders\", or \"revenue / total(revenue)\" for the share of each group. " +
		"`segments` are conditions with a name, [{name, label, description, filter}], that metrics and widgets use as the filter " +
		"{\"segment\": \"active_customer\"}. Fields, metrics and segments may have a description. " +
		"To see how a definition is written, read one with get_dataset.",
	Minimum: models.Editor,
	Writes:  true,
	Arguments: []Argument{
		{Name: "name", Type: text, Required: true},
		{Name: "dataSourceUlid", Type: text, Description: "The connection the model reads from.", Required: true},
		{Name: "definition", Type: object, Description: "The definition of the model.", Required: true},
		description,
	},
	run: func(c *call) (any, error) {
		return c.saved(request{handler: datasets.Store, body: c.only("name", "dataSourceUlid", "definition", "description")}, "dataset")
	},
}, {
	Name: "update_dataset",
	Description: "Update a semantic model. What is left out stays as it is, but `definition` REPLACES the stored one: " +
		"read it with get_dataset, edit it, and send it whole. Before you take away, rename or redefine a part, " +
		"get_dataset_usage says what it would change.",
	Minimum: models.Editor,
	Writes:  true,
	Arguments: []Argument{
		dataset, {Name: "name", Type: text}, description,
		{Name: "definition", Type: object, Description: "The whole new definition."},
	},
	run: func(c *call) (any, error) {
		return c.saved(request{
			handler: datasets.Update, path: at(c.text("datasetUlid")), body: c.only("name", "description", "definition"),
		}, "dataset")
	},
}, {
	Name: "delete_dataset",
	Description: "Move a semantic model to the trash. Widgets built on it stop working until a person brings it back, " +
		"and after some weeks it is gone.",
	Minimum:     models.Admin,
	Destructive: true,
	Arguments:   []Argument{dataset, confirm},
	run: func(c *call) (any, error) {
		return c.deleted(datasets.Destroy, c.text("datasetUlid"))
	},
}}

// briefDataset leaves the names out of a definition, which can be very long.
func briefDataset(from jsontext.Value) (jsontext.Value, error) {
	var definition struct {
		Definition struct {
			Fields, Metrics, Segments []struct {
				Name string `json:"name"`
			}
		} `json:"definition"`
	}
	if err := json.Unmarshal(from, &definition, json.MatchCaseInsensitiveNames(true)); err != nil {
		return nil, err
	}
	var members map[string]jsontext.Value
	if err := json.Unmarshal(from, &members); err != nil {
		return nil, err
	}
	for name, list := range map[string][]struct {
		Name string `json:"name"`
	}{"fields": definition.Definition.Fields, "metrics": definition.Definition.Metrics, "segments": definition.Definition.Segments} {
		names := make([]string, len(list))
		for i := range list {
			names[i] = list[i].Name
		}
		written, err := json.Marshal(names)
		if err != nil {
			return nil, err
		}
		members[name] = written
	}

	return keep(members, []string{"ulid", "name", "description", "dataSource", "fields", "metrics", "segments", "version", "updatedAt"})
}

// saved answers without the document, which the agent has just written.
func (c *call) saved(asked request, what string) (any, error) {
	given, err := c.send(c, asked)
	if err != nil {
		return nil, err
	}
	brief, err := pick("ulid", "name", "kind", "version", "widgetsCount", "updatedAt")(given.Data)

	return map[string]any{what: brief}, err
}
