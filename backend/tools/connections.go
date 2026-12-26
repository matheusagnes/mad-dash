package tools

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/url"
	"strings"

	"go.laravel.com/web"

	"app/access"
	"app/engine/connector"
	"app/handlers/connectors"
	"app/handlers/customers"
	"app/handlers/datasets"
	"app/handlers/datasources"
	"app/handlers/search"
	"app/models"
	"app/tenant"
)

var orientation = []Tool{{
	Name: "whoami",
	Description: "Who this connection acts as: user, organization and role. Call this FIRST: the role decides which tools will work. " +
		"A viewer reads, an editor builds and publishes, an admin deletes, and an owner is an admin plus ownership. " +
		"A token ALSO carries its own list of allowed tools, which can refuse a tool your role allows.",
	Minimum: models.Viewer,
	run: func(c *call) (any, error) {
		type person struct {
			Name  string `json:"name"`
			Email string `json:"email"`
		}
		type organization struct {
			ULID     string  `json:"ulid"`
			Name     string  `json:"name"`
			Timezone *string `json:"timezone"`
		}
		user, home := c.User[models.User](), tenant.Organization(c)

		return struct {
			User         person       `json:"user"`
			Organization organization `json:"organization"`
			Role         models.Role  `json:"role"`
		}{person{user.Name, user.Email}, organization{home.ULID, home.Name, home.Timezone}, tenant.Role(c)}, nil
	},
}, {
	Name: "search",
	Description: "Search dashboards, widgets, datasets, connections and collections by name and description. " +
		`Use it to turn a human's "the sales dashboard" into a ulid.`,
	Minimum:   models.Viewer,
	Arguments: []Argument{{Name: "q", Type: text, Description: "At least 2 characters.", Required: true}},
	run: func(c *call) (any, error) {
		found, err := c.send(c, request{handler: search.Index, limits: []web.Middleware{access.ThrottleSearches{}}, body: c.trusted(c.only("q"))})

		return found.Data, err
	},
}, {
	Name: "search_records",
	Description: "Find the rows of the business by a name or a code: the customer \"Ana\", the invoice \"2041\". It looks in the models that " +
		"somebody opened to the search, and gives the values with the model and the field to filter by.",
	Minimum:   models.Viewer,
	Counts:    true,
	Arguments: []Argument{{Name: "q", Type: text, Description: "At least 3 characters.", Required: true}},
	run: func(c *call) (any, error) {
		found, err := c.send(c, request{handler: datasets.Records, limits: []web.Middleware{access.ThrottleQueries{}}, body: c.trusted(c.only("q"))})

		return map[string]any{"records": found.Data, "meta": found.Meta}, err
	},
}}

var clients = []Tool{{
	Name: "list_customers",
	Description: "The customers of this organization that you may see: clients, branches or projects, each with its own connections, " +
		"collections and dashboards that the others never see. To file something with one, use a collection of it.",
	Minimum:   models.Viewer,
	Arguments: paged,
	run: func(c *call) (any, error) {
		return c.index("customers", customers.Index, nil, pick("ulid", "name", "archivedAt", "counts"))
	},
}, compare}

var source = Argument{Name: "dataSourceUlid", Type: text, Description: "The connection.", Required: true}

var connections = []Tool{{
	Name:        "list_data_sources",
	Description: "List the database connections of this organization. Start here to find the dataSourceUlid the other tools need.",
	Minimum:     models.Viewer,
	Arguments:   paged,
	run: func(c *call) (any, error) {
		return c.index("dataSources", datasources.Index, nil, pick("ulid", "name", "engine", "mode", "database", "status", "readOnly", "updatedAt"))
	},
}, {
	Name: "get_data_source_schema",
	Description: "Tables and columns of a connection. Use `tableFilter` to narrow a large database: " +
		"the result is capped, and an answer that was cut says so.",
	Minimum: models.Viewer,
	Arguments: []Argument{
		source,
		{Name: "tableFilter", Type: text, Description: "Part of the name of the table, in any case."},
		{Name: "refresh", Type: boolean, Description: "Read the database again instead of what is remembered. Limited: use it only after the database changed."},
	},
	run: schema,
}, {
	Name: "run_sql",
	Description: "Run a READ-ONLY SELECT against a connection and get {columns, rows}. Use it to understand the data before designing a widget. " +
		"A single statement only; anything that writes is rejected.",
	Minimum: models.Editor,
	Arguments: []Argument{
		source,
		{Name: "sql", Type: text, Description: "A single read-only SELECT (or WITH ... SELECT).", Required: true},
		{Name: "params", Type: object, Description: "Values for the :named placeholders in the SQL."},
		{Name: "reads", Type: list, Description: "[{name, model}] or [{name, widget}], with ulids: a :name that stands for a model or for the answer of a saved widget, in place of a table."},
	},
	Counts: true,
	run: func(c *call) (any, error) {
		if lake, err := c.isLake(c.text("dataSourceUlid")); err != nil {
			return nil, err
		} else if lake {
			return c.askLake(c.text("dataSourceUlid"))
		}
		found, err := c.send(c, request{
			handler: datasources.Query, limits: []web.Middleware{access.ThrottleQueries{}},
			path: at(c.text("dataSourceUlid")), body: c.only("sql", "params", "reads"),
		})

		return found.Data, err
	},
}, {
	Name:        "test_data_source",
	Description: "Check that a database connection works, and tell which step fails when it does not.",
	Minimum:     models.Editor,
	Arguments:   []Argument{source},
	run: func(c *call) (any, error) {
		found, err := c.send(c, request{
			handler: datasources.Test, limits: []web.Middleware{access.ThrottleConnectionTests{}}, path: at(c.text("dataSourceUlid")),
		})

		return found.Data, err
	},
}}

var account = Argument{Name: "accountUlid", Type: text, Description: "The connected account.", Required: true}

// Connecting needs somebody's credential, so there is no tool for it.
var connectedAccounts = []Tool{{
	Name: "list_connected_accounts",
	Description: "List the accounts of other services (ads, shops, spreadsheets, APIs) whose tables are kept up to date here: the tables of each one, " +
		"until when they were read, what failed, and the dataSourceUlid to query them. Check it before saying that a number is wrong or missing. `guides` says how the numbers of each service are counted.",
	Minimum: models.Viewer,
	run: func(c *call) (any, error) {
		guides := map[string]string{}
		shown := pick("ulid", "connector", "name", "currency", "timezone", "everyHours", "enabled", "nextAt", "dataSource", "customer", "dashboard", "tables")
		found, err := c.index("accounts", connectors.IndexAccounts, nil, func(from jsontext.Value) (jsontext.Value, error) {
			var account struct{ Connector string }
			if err := json.Unmarshal(from, &account, json.MatchCaseInsensitiveNames(true)); err != nil {
				return nil, err
			}
			if guide := connector.Guide(account.Connector); guide != "" {
				guides[account.Connector] = guide
			}

			return shown(from)
		})
		if answer, ok := found.(map[string]any); ok {
			answer["guides"] = guides
		}

		return found, err
	},
}, {
	Name: "check_ad_account",
	Description: "The health of a connected ad account: a score from 0 to 100 that fixed rules give, and what they found in the last 28 days, each thing with its numbers and what to do. " +
		"Explain it with these numbers and never give a score of your own. A score that is null means that there is too little to judge, and is not a zero. `checks` says which rules could not look, and why.",
	Minimum:   models.Editor,
	Arguments: []Argument{account},
	run: func(c *call) (any, error) {
		found, err := c.send(c, request{handler: connectors.ShowHealth, path: map[string]string{"account": c.text("accountUlid")}})

		return found.Data, err
	},
}, {
	Name:        "sync_connected_account",
	Description: "Read a connected account again now, instead of waiting for its time. It goes on after the answer: call list_connected_accounts to see when it ends.",
	Minimum:     models.Editor,
	Writes:      true,
	Arguments:   []Argument{account},
	run: func(c *call) (any, error) {
		found, err := c.send(c, request{handler: connectors.Sync, path: map[string]string{"account": c.text("accountUlid")}})

		return found.Data, err
	},
}}

// What fits in the answer about a schema.
const maxTables, maxColumns = 60, 60

func schema(c *call) (any, error) {
	query := url.Values{}
	if string(c.sent["refresh"]) == "true" {
		query.Set("refresh", "true")
	}
	found, err := c.send(c, request{
		handler: datasources.Schema, limits: []web.Middleware{access.ThrottleSchemas{}},
		path: at(c.text("dataSourceUlid")), query: query,
	})
	if err != nil {
		return nil, err
	}
	var all struct {
		Tables []struct {
			Name    string           `json:"name"`
			Columns []jsontext.Value `json:"columns"`
		} `json:"tables"`
	}
	if err := json.Unmarshal(found.Data, &all); err != nil {
		return nil, err
	}

	type table struct {
		Name    string           `json:"name"`
		Columns []jsontext.Value `json:"columns"`
	}
	filter, brief := strings.ToLower(strings.TrimSpace(c.text("tableFilter"))), pick("name", "type")
	tables, truncated := []table{}, false
	for _, from := range all.Tables {
		if !strings.Contains(strings.ToLower(from.Name), filter) {
			continue
		}
		if len(tables) == maxTables {
			truncated = true

			break
		}
		to := table{from.Name, from.Columns}
		if len(to.Columns) > maxColumns {
			to.Columns, truncated = to.Columns[:maxColumns], true
		}
		for i := range to.Columns {
			if to.Columns[i], err = brief(to.Columns[i]); err != nil {
				return nil, err
			}
		}
		tables = append(tables, to)
	}

	return struct {
		Tables    []table        `json:"tables"`
		Truncated bool           `json:"truncated"`
		Meta      jsontext.Value `json:"meta"`
	}{tables, truncated, found.Meta}, nil
}
