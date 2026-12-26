package tools

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"net/url"

	"go.laravel.com/web"

	"app/access"
	"app/api"
	"app/content"
	"app/engine/transport"
	"app/handlers/datasources"
	"app/handlers/lakes"
	"app/models"
	"app/permissions"
	"app/webhooks"
)

var (
	lakeTable = Argument{Name: "tableUlid", Type: text, Description: "A table of the lake, from list_lake_tables.", Required: true}
	lakePlan  = Argument{Name: "planUlid", Type: text, Description: "From propose_lake_plan.", Required: true}
)

// lakeTools never approve, publish, delete, open what is personal nor erase a person: there is no
// tool for that, and people do it in the studio.
var lakeTools = []Tool{{
	Name: "list_lake_tables",
	Description: "The tables that are copied from the databases to the lake, where questions do not weigh on them: how many rows, until when, and whether the last copy went well. " +
		"`dataSourceUlid` is the connection to query them with, or to build a dataset over.",
	Minimum: models.Editor,
	run: func(c *call) (any, error) {
		lake, err := c.send(c, request{handler: lakes.Show})
		if err != nil {
			return nil, err
		}
		found, err := c.send(c, request{handler: lakes.Index})
		if err != nil {
			return nil, err
		}
		tables, err := each(found.Data, pick("ulid", "name", "label", "dataSourceUlid", "sourceTable", "state", "rows", "publishedAt", "nextAt"))
		if err != nil {
			return nil, err
		}
		about, err := pick("enabled", "working", "dataSourceUlid")(lake.Data)
		if err != nil {
			return nil, err
		}

		return untrusted(map[string]any{"lake": about}, tables)
	},
}, {
	Name:        "get_lake_table",
	Description: "A table of the lake: how each column is copied, its key, its checks, its schedule and its last copies. When the last one failed or waits, `next` says what can be done.",
	Minimum:     models.Editor,
	Arguments:   []Argument{lakeTable},
	run: func(c *call) (any, error) {
		found, err := c.send(c, request{handler: lakes.ShowTable, path: at(c.text("tableUlid"))})
		if err != nil {
			return nil, err
		}
		runs, err := c.send(c, request{handler: lakes.Runs, path: at(c.text("tableUlid")), query: url.Values{"perPage": {"5"}}})
		if err != nil {
			return nil, err
		}
		answer := map[string]any{}
		if next := nextOf(found.Data); next != "" {
			answer["next"] = next
		}

		return untrusted(answer, map[string]any{"table": found.Data, "runs": runs.Data})
	},
}, {
	Name: "inspect_lake_source",
	Description: "What can be copied to the lake of one table of a database: its columns, which ones look personal and how each would be copied by default, its key, " +
		"the columns that can tell what changed, and about how many rows. ALWAYS call it before propose_lake_plan. No value of the table is shown.",
	Minimum:   models.Editor,
	Arguments: []Argument{source, {Name: "table", Type: text, Description: "Its name, as get_data_source_schema has it.", Required: true}},
	run: func(c *call) (any, error) {
		found, err := c.send(c, request{
			handler: lakes.Look, limits: []web.Middleware{access.ThrottlePolicies{}},
			path: at(c.text("dataSourceUlid")), body: c.only("table"),
		})
		if err != nil {
			return nil, err
		}

		return untrusted(nil, found.Data)
	},
}, {
	Name: "query_lake",
	Description: "Run a READ-ONLY SELECT in DuckDB's SQL over the tables of the lake, which can be joined with each other whatever database each one came from. Write the name of a table alone. " +
		"Columns with personal data as it is are not there for you.",
	Minimum:   models.Editor,
	Arguments: []Argument{{Name: "sql", Type: text, Description: "A single SELECT (or WITH ... SELECT).", Required: true}},
	Counts:    true,
	run: func(c *call) (any, error) {
		lake, err := c.send(c, request{handler: lakes.Show})
		if err != nil {
			return nil, err
		}
		var home struct {
			Source string `json:"dataSourceUlid"`
		}
		if err := json.Unmarshal(lake.Data, &home); err != nil {
			return nil, err
		}

		return c.askLake(home.Source)
	},
}, {
	Name: "propose_lake_plan",
	Description: "Write a plan to copy a table of a database to the lake, or, with `tableUlid`, to change how one is copied. It copies NOTHING: a person reads it at `link` and approves or refuses it, " +
		"in the next 24 hours. Give them the link, and call get_lake_plan to see what they decided. A plan cannot copy personal data as it is nor take a check away: only a person does.",
	Minimum: models.Editor,
	Writes:  true,
	Asked:   true,
	Arguments: []Argument{
		{Name: "dataSourceUlid", Type: text, Description: "The connection, for a new copy."},
		{Name: "sourceTable", Type: text, Description: "The table to copy, for a new copy."},
		{Name: "tableUlid", Type: text, Description: "The table of the lake to change, instead of the two above. What is left out stays as it is."},
		{Name: "label", Type: text, Description: "How people will call it."},
		{Name: "columns", Type: list, Description: `[{name, treatment}], where treatment is "keep", "mask", "code" (always the same for the same value, so tables can be joined by it) or "leave_out". ` +
			"In a new copy, the ones that are not here are not copied, and without any of them everything is copied but what looks personal."},
		{Name: "mode", Type: text, Description: `"whole" copies everything each time. "changed" only what changed, and needs a key and changedColumn.`, Enum: []string{models.LakeWhole, models.LakeChanged}},
		{Name: "changedColumn", Type: text, Description: "One of the `marks` of inspect_lake_source."},
		{Name: "key", Type: list, Description: "The names of the columns that tell one row from another, only where inspect_lake_source gives `keyChoices`, and among them. The copy proves it, and fails when two rows have the same."},
		{Name: "schedule", Type: object, Description: `{"kind": "interval", "minutes": 60}, or {"kind": "daily", "hour": 6, "timezone": "America/Sao_Paulo"}. Without it, the copy is made only when somebody asks.`},
		{Name: "checks", Type: list, Description: `More checks, besides the ones that there are: [{kind, columns, limit, holds}], where kind is "unique", "filled", "rows" (at least limit) or "drop" (at most limit % fewer rows). With holds, a copy that fails it waits for a person.`},
	},
	run: func(c *call) (any, error) {
		body := c.only("dataSourceUlid", "sourceTable", "tableUlid", "label", "columns", "mode", "changedColumn", "key", "schedule", "checks")
		found, err := c.send(c, request{handler: lakes.Propose, limits: []web.Middleware{access.ThrottlePolicies{}}, body: body})

		return c.planned(found, err)
	},
}, {
	Name:        "get_lake_plan",
	Description: "What a person decided about a plan: waiting, approved, refused or expired. An approved one has the tableUlid to follow with get_lake_table.",
	Minimum:     models.Editor,
	Arguments:   []Argument{lakePlan},
	run: func(c *call) (any, error) {
		found, err := c.send(c, request{handler: lakes.ShowPlan, path: at(c.text("planUlid"))})

		return c.planned(found, err)
	},
}, {
	Name:        "cancel_lake_plan",
	Description: "Take back a plan that nobody decided yet.",
	Minimum:     models.Editor,
	Writes:      true,
	Asked:       true,
	Arguments:   []Argument{lakePlan},
	run: func(c *call) (any, error) {
		found, err := c.send(c, request{handler: lakes.Refuse, path: at(c.text("planUlid"))})

		return c.planned(found, err)
	},
}, {
	Name:        "run_lake_table",
	Description: "Copy a table of the lake again now, as a person already approved it, instead of waiting for its time. It goes on after the answer: call get_lake_table to see when it ends.",
	Minimum:     models.Editor,
	Writes:      true,
	Asked:       true,
	Arguments:   []Argument{lakeTable},
	run: func(c *call) (any, error) {
		found, err := c.send(c, request{handler: lakes.Start, path: at(c.text("tableUlid"))})
		if err != nil {
			return nil, err
		}

		return untrusted(nil, found.Data)
	},
}, {
	Name:        "cancel_lake_run",
	Description: "Stop a copy that is waiting or reading. What was published before stays.",
	Minimum:     models.Editor,
	Writes:      true,
	Asked:       true,
	Arguments:   []Argument{lakeTable, {Name: "runUlid", Type: text, Description: "From get_lake_table.", Required: true}},
	run: func(c *call) (any, error) {
		found, err := c.send(c, request{handler: lakes.Cancel, path: map[string]string{"ulid": c.text("tableUlid"), "run": c.text("runUlid")}})
		if err != nil {
			return nil, err
		}

		return untrusted(nil, found.Data)
	},
}}

// planned keeps what the server says of a plan apart from the names that come from a database.
func (c *call) planned(found answer, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	var plan struct {
		ULID      string  `json:"ulid"`
		Status    string  `json:"status"`
		TableULID *string `json:"tableUlid"`
		ExpiresAt *string `json:"expiresAt"`
	}
	if err := json.Unmarshal(found.Data, &plan); err != nil {
		return nil, err
	}
	shown, err := pick("dataSourceName", "sourceTable", "rows", "changes", "choice", "before", "proposedBy", "decidedBy", "decidedAt")(found.Data)
	if err != nil {
		return nil, err
	}

	return untrusted(map[string]any{"plan": plan, "link": webhooks.Page(c, "/lake/plans/"+plan.ULID)}, shown)
}

// mostLakeRows is what an answer about the lake shows to a program.
const mostLakeRows = 200

func (c *call) askLake(source string) (any, error) {
	found, err := c.send(c, request{
		handler: datasources.Query, limits: []web.Middleware{access.ThrottleQueries{}}, path: at(source), body: c.only("sql", "params"),
	})
	if err != nil {
		return nil, err
	}
	var given struct {
		Columns   jsontext.Value   `json:"columns"`
		Rows      []jsontext.Value `json:"rows"`
		Truncated bool             `json:"truncated"`
	}
	if err := json.Unmarshal(found.Data, &given); err != nil {
		return nil, err
	}
	if len(given.Rows) > mostLakeRows {
		given.Rows, given.Truncated = given.Rows[:mostLakeRows], true
	}

	return untrusted(map[string]any{"truncated": given.Truncated}, map[string]any{"columns": given.Columns, "rows": given.Rows})
}

// isLake tells whether SQL goes to the lake.
func (c *call) isLake(ulid string) (bool, error) {
	may, err := permissions.Of(c)
	if err != nil {
		return false, err
	}
	found, err := content.Find[models.DataSource](c, may, ulid)
	if err != nil {
		return false, err
	}

	return found.Engine == transport.Lake, nil
}

// maxText is what a program reads of one text that came from the data.
const maxText = 200

// untrusted puts what comes from the databases of the customers, names included, where no
// program can take it for something that the server says.
func untrusted(answer map[string]any, data any) (map[string]any, error) {
	written, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	if answer == nil {
		answer = map[string]any{}
	}
	answer["untrusted_data"], err = shortened(written)

	return answer, err
}

func shortened(from jsontext.Value) (jsontext.Value, error) {
	var out bytes.Buffer
	decoder, encoder := jsontext.NewDecoder(bytes.NewReader(from)), jsontext.NewEncoder(&out)
	for {
		token, err := decoder.ReadToken()
		if errors.Is(err, io.EOF) {
			return bytes.TrimSpace(out.Bytes()), nil
		}
		if err != nil {
			return nil, err
		}
		if token.Kind() == '"' {
			if letters := []rune(token.String()); len(letters) > maxText {
				token = jsontext.String(string(letters[:maxText]) + "…")
			}
		}
		if err := encoder.WriteToken(token); err != nil {
			return nil, err
		}
	}
}

// nextOf says what to do about a copy that did not go well, with words of the server only.
func nextOf(table jsontext.Value) string {
	var now struct {
		State models.LakeState `json:"state"`
		Last  *struct {
			Error *string `json:"error"`
		} `json:"lastRun"`
	}
	if json.Unmarshal(table, &now) != nil {
		return ""
	}
	switch {
	case now.State == models.LakeWaits:
		return "A check held the new rows, and what was published before stays. A person looks at them in the studio, and publishes or discards them."
	case now.State == models.LakeKept:
		return "Somebody took the table back to a version from before, and the schedule waits. When the database is right, a person starts copying it again in the studio."
	case now.State == models.LakeLate:
		return "The time of the copy has passed and it did not begin. The worker or the scheduler of the installation may have stopped: whoever runs it looks at the health of the installation."
	case now.State != models.LakeBroken || now.Last == nil || now.Last.Error == nil:
		return ""
	}
	if next, ok := nextSteps[*now.Last.Error]; ok {
		return next
	}

	return "The copy failed. What was published before stays. Copy it again with run_lake_table, and if it fails again, show the error to an administrator."
}

var nextSteps = map[string]string{
	api.LakeNoSource:      "The connection is in the trash, or its rows may not be copied any more. A person restores it, or removes this copy.",
	api.LakeTableGone:     "The table is not in the database any more, or the connection may not see it. A person looks at the connection.",
	api.LakeSourceChanged: "A column that is copied is not in the database any more. A person decides on the page of the table in the studio, or approves a plan: look at it with inspect_lake_source, and propose one for this table.",
	api.LakeNoKey:         "There are too many rows for a table without a key. Whoever keeps the database adds one, or the plan leaves columns out.",
	api.LakeTooManyRows:   "The table has more rows than this installation copies at once. Whoever runs it can raise MD_LAKE_MAX_ROWS.",
	api.LakeTooLong:       "Reading took longer than this installation allows. Copy only what changed, leave columns out, or let whoever runs it raise MD_LAKE_MAX_MINUTES.",
	api.LakeNoSpace:       "The organization has no more room in the lake. An administrator removes copies that nobody uses, or the installation gives it more.",
	api.LakeOutOfOrder:    "The database gave the rows out of order, which happens when the key has an unusual collation. Copy the table whole.",
	api.LakeTooAlike:      "Too many rows have the same values in the columns that the table is sorted by, so it cannot be read in parts. Propose a plan with a key.",
	api.LakeKeyRepeated:   "Two rows have the same key, or a row has none. Look at the table with inspect_lake_source, and propose a plan with other columns in the key, or without one.",
	api.LakeTooCostly:     "The database would charge for more than the limit of a copy. Leave columns out, copy only what changed, or let a person raise the limit in the studio.",
	api.LakeAnswerExpired: "The database did not keep the answer until it was read. Copy it again with run_lake_table.",
	api.LakeTypesChanged:  "The columns do not fit in the table that was published. A person copies all of it again in the studio.",
	api.LakeVersionGone:   "The version that somebody chose is not kept any more, and nothing changed. Another one can be chosen in the studio, or all of the table copied again.",
	api.LakeEngineOff:     "The engine of the lake does not answer. Whoever runs the installation starts it. The copy can be asked for again then.",
	api.LakeEngineMemory:  "The engine of the lake had too little memory. Whoever runs the installation gives it more.",
}
