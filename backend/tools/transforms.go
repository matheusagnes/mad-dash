package tools

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/url"

	"go.laravel.com/web"

	"app/access"
	"app/api"
	"app/engine/flow"
	"app/handlers/lakes"
	"app/handlers/transforms"
	"app/models"
	"app/webhooks"
)

var transform = Argument{Name: "transformUlid", Type: text, Description: "From list_transforms.", Required: true}

var transformPlan = Argument{Name: "planUlid", Type: text, Description: "From propose_transform.", Required: true}

const shapeOfFlow = `{"blocks": [{"id", "kind", "from", ...}], "result": id of the last one}. "from" has the ids that a block reads, and each block has:
"table": its id is the name of the table, and "from" is empty.
"filter": "conditions": [{"column", "op", "values": [{"type": "text"|"number"|"boolean", "text"}]}], or [{"expression"}] with SQL. "any": true when one is enough.
"columns": "columns": [{"name", "as"}].
"calculate": "calculations": [{"as", "expression"}].
"join": two ids in "from", "join": "left"|"inner", "on": [{"left", "right"}], and "columns" are the ones that the second one adds.
"group": "by": [{"column", "unit": "day"|"week"|"month"|"quarter"|"year", "as"}], "summaries": [{"function": "count"|"count_distinct"|"sum"|"avg"|"min"|"max", "column", "as"}].
"sql": "sql": a SELECT that reads the ids in "from".`

// transformTools plan and run the tables of the lake that are made of a query. A person approves each plan,
// nothing opens one to more people than what it is made of, and deleting one is only for people.
var transformTools = []Tool{{
	Name: "list_transforms",
	Description: "The tables of the lake that are made of a query over others, how many rows each one has and whether the last time went well. " +
		"Only for who has the permission to make them.",
	Minimum: models.Editor,
	run: func(c *call) (any, error) {
		found, err := c.transform(request{handler: transforms.Index})
		if err != nil {
			return nil, err
		}
		all, err := each(found.Data, pick("ulid", "name", "label", "mode", "reads", "rows", "publishedAt", "lastRun"))
		if err != nil {
			return nil, err
		}

		return untrusted(nil, all)
	},
}, {
	Name:        "get_transform",
	Description: "A table that is made of a query: the query, also as the blocks of propose_transform, how it is made and its last times. When the last one failed, `next` says what can be done.",
	Minimum:     models.Editor,
	Arguments:   []Argument{transform},
	run: func(c *call) (any, error) {
		found, err := c.transform(request{handler: transforms.Show, path: at(c.text("transformUlid"))})
		if err != nil {
			return nil, err
		}
		runs, err := c.transform(request{handler: transforms.Runs, path: at(c.text("transformUlid")), query: url.Values{"perPage": {"5"}}})
		if err != nil {
			return nil, err
		}
		answer := map[string]any{}
		var now struct {
			SQL  *string `json:"sql"`
			Last *struct {
				Status string  `json:"status"`
				Error  *string `json:"error"`
			} `json:"lastRun"`
		}
		if err := json.Unmarshal(found.Data, &now); err != nil {
			return nil, err
		}
		if now.SQL != nil {
			answer["sql"], answer["flow"] = *now.SQL, flow.Read(*now.SQL) // whole, for whoever is going to change it
		}
		if now.Last != nil && now.Last.Status == models.TransformFailed && now.Last.Error != nil {
			answer["next"] = nextOfTransform(*now.Last.Error)
		}

		return untrusted(answer, map[string]any{"transform": found.Data, "runs": runs.Data})
	},
}, {
	Name: "inspect_transform",
	Description: "Tells whether a table that is made of a query came out right, without writing SQL: the tables that it is made of beside it, how each column is filled " +
		"(empty, distinct, lowest and highest, most common values) and how it was where it came from, and how many rows of each join found a pair. " +
		"`many` above zero means that a join repeats rows. What cannot be known for certain says so in `unknown`.",
	Minimum:   models.Editor,
	Counts:    true,
	Arguments: []Argument{transform},
	run: func(c *call) (any, error) {
		return c.madeOf(c.transform(request{handler: transforms.Inspect, limits: []web.Middleware{access.ThrottleQueries{}}, path: at(c.text("transformUlid"))}))
	},
}, {
	Name: "propose_transform",
	Description: "Write a plan to make a table of the lake out of a query over its tables, or to change one, and give the person the `link`. Nothing is made: a person reads it and approves it in the studio. " +
		"Try the query with query_lake first. Only who sees everything that the table is made of sees it. For a table with many rows, `mode` \"changed\" reads only the ones from the last change on.",
	Minimum: models.Editor,
	Writes:  true,
	Asked:   true,
	Arguments: []Argument{
		{Name: "transformUlid", Type: text, Description: "The table to change, from list_transforms. What is left out stays as it is. Only a person changes one that is made by Python."},
		{Name: "name", Type: text, Description: "Of a new table: small letters, digits and _."},
		{Name: "label", Type: text, Description: "How people will call it. A new table needs it."},
		{Name: "description", Type: text, Description: "What it has, and for what."},
		{Name: "sql", Type: text, Description: "A single SELECT (or WITH ... SELECT) in DuckDB's SQL, without :parameters, where each column has a name of its own."},
		{Name: "flow", Type: object, Description: "Instead of sql, the blocks that a person sees as a drawing: " + shapeOfFlow},
		{Name: "mode", Type: text, Description: `"whole" makes all of it each time. "changed" needs key and changedColumn. A new table needs it.`, Enum: []string{models.TransformWhole, models.TransformChanged}},
		{Name: "key", Type: list, Description: "The columns of the answer that tell one row from another."},
		{Name: "changedColumn", Type: text, Description: "The column of the answer with the date, or the number, that only grows."},
		{Name: "overlap", Type: integer, Description: "How much is read again before the last change: hours for a date, or how many for a number."},
		{Name: "tags", Type: list, Description: "The labels that the schedules go by: each schedule makes the tables with its labels."},
		{Name: "checks", Type: list, Description: `More checks, besides the ones that there are: [{kind, columns, limit, holds}], where kind is "unique", "filled", "rows" (at least limit) or "drop" (at most limit % fewer rows). With holds, rows that fail it are not published.`},
	},
	run: func(c *call) (any, error) {
		body := c.only("transformUlid", "name", "label", "description", "sql", "flow", "mode", "key", "changedColumn", "overlap", "tags", "checks")
		if c.text("transformUlid") == "" {
			found, err := c.send(c, request{handler: lakes.Show})
			if err != nil {
				return nil, err
			}
			var home struct {
				Source jsontext.Value `json:"dataSourceUlid"`
			}
			if err := json.Unmarshal(found.Data, &home); err != nil {
				return nil, err
			}
			body["dataSourceUlid"] = home.Source
		}

		return c.plannedTransform(c.transform(request{handler: transforms.Propose, limits: []web.Middleware{access.ThrottleQueries{}}, body: body}))
	},
}, {
	Name:        "get_transform_plan",
	Description: "What a person decided about a plan of propose_transform: waiting, approved, refused or expired. An approved one has the transformUlid to follow with get_transform.",
	Minimum:     models.Editor,
	Arguments:   []Argument{transformPlan},
	run: func(c *call) (any, error) {
		return c.plannedTransform(c.transform(request{handler: transforms.ShowPlan, path: at(c.text("planUlid"))}))
	},
}, {
	Name:        "cancel_transform_plan",
	Description: "Take back a plan of propose_transform that nobody decided yet.",
	Minimum:     models.Editor,
	Writes:      true,
	Asked:       true,
	Arguments:   []Argument{transformPlan},
	run: func(c *call) (any, error) {
		return c.plannedTransform(c.transform(request{handler: transforms.Refuse, path: at(c.text("planUlid"))}))
	},
}, {
	Name:        "run_transform",
	Description: "Make a table of a transform again now. It goes on after the answer: call get_transform to see when it ends.",
	Minimum:     models.Editor,
	Writes:      true,
	Asked:       true,
	Arguments:   []Argument{transform, {Name: "whole", Type: boolean, Description: "All of its rows, and not only the ones that changed."}},
	run: func(c *call) (any, error) {
		return c.madeOf(c.transform(request{handler: transforms.Start, path: at(c.text("transformUlid")), body: c.only("whole")}))
	},
}}

// transform sends what only who has the permission may ask for, as its routes do.
func (c *call) transform(asked request) (answer, error) {
	asked.limits = append([]web.Middleware{access.Ability{Of: models.TransformsAbility}}, asked.limits...)

	return c.send(c, asked)
}

func (c *call) madeOf(found answer, err error) (any, error) {
	if err != nil {
		return nil, err
	}

	return untrusted(nil, found.Data)
}

// plannedTransform keeps what the server says of a plan apart from what somebody wrote in it.
func (c *call) plannedTransform(found answer, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	var plan struct {
		ULID          string  `json:"ulid"`
		Status        string  `json:"status"`
		TransformULID *string `json:"transformUlid"`
		ExpiresAt     *string `json:"expiresAt"`
	}
	if err := json.Unmarshal(found.Data, &plan); err != nil {
		return nil, err
	}
	shown, err := pick("changes", "wish", "before", "columns", "proposedBy", "decidedBy", "decidedAt")(found.Data)
	if err != nil {
		return nil, err
	}

	return untrusted(map[string]any{"plan": plan, "link": webhooks.Page(c, "/lake/transform-plans/"+plan.ULID)}, shown)
}

func nextOfTransform(code string) string {
	switch code {
	case api.TransformTooManyRows:
		return "The query gives more rows than one time may have. Make only what changed, group the rows, or let whoever runs the installation raise MD_LAKE_MAX_ROWS."
	case api.QueryTimeout:
		return "The query took longer than one time may. Make only what changed, or read less."
	case api.TransformColumnMissing:
		return "The key or the date of change is not in the answer any more, or two columns have the same name. A person corrects the query in the studio."
	case api.TransformNoSource:
		return "The data source is in the trash, or its rows are not for everybody any more."
	case api.TransformNoSpace:
		return "The organization has no more room in the lake. An administrator removes tables that nobody uses, or the installation gives it more."
	case api.LakeEngineOff:
		return "The engine of the lake does not answer. Whoever runs the installation starts it."
	}

	return "The table is as it was before. Run the query with query_lake to see what is wrong with it."
}
