package tools

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"go.laravel.com/web"

	"app/access"
	"app/api"
	"app/content"
	"app/handlers/datasets"
	"app/handlers/datasources"
	"app/models"
	"app/permissions"
	"app/tenant"
	"app/timelines"
)

// inTheChat are the tools that only the chat of the studio has. An agent from outside does
// not touch connections, and nobody is there to approve what it does.
var inTheChat = []Tool{{
	Name: "probe_dataset_sql",
	Description: "Try the SELECT of a sql-mode model that is not saved: the columns it gives are the ones the fields can name. " +
		"Saves nothing.",
	Minimum: models.Editor,
	Arguments: []Argument{
		source,
		{Name: "sql", Type: text, Description: "A single read-only SELECT.", Required: true},
		{Name: "params", Type: list, Description: "[{name, type, default}] for the :placeholders."},
	},
	Counts: true,
	run: func(c *call) (any, error) {
		found, err := c.send(c, request{
			handler: datasets.Probe, limits: []web.Middleware{access.ThrottleQueries{}}, body: c.only("dataSourceUlid", "sql", "params"),
		})

		return struct {
			Result jsontext.Value `json:"result"`
			Meta   jsontext.Value `json:"meta"`
		}{found.Data, found.Meta}, err
	},
}, {
	Name: "create_data_source",
	Description: "Create a database connection WITHOUT its secrets. There is no argument for a password, a key or credentials, " +
		"and none may go anywhere else: the person types them in the Connections screen, and tests the connection there.",
	Minimum: models.Editor,
	Exposes: true,
	Arguments: []Argument{
		{Name: "name", Type: text, Required: true},
		{Name: "engine", Type: text, Enum: models.Engines, Required: true},
		{Name: "database", Type: text, Description: "Its name, the path of the file for sqlite, or the dataset for bigquery.", Required: true},
		{Name: "host", Type: text}, {Name: "port", Type: integer}, {Name: "username", Type: text},
		{Name: "mode", Type: text, Description: "ssh goes through a tunnel.", Enum: []string{"direct", "ssh"}},
		{Name: "sshHost", Type: text}, {Name: "sshPort", Type: integer}, {Name: "sshUser", Type: text},
		{Name: "options", Type: object, Description: "Of the engine, such as project_id for bigquery, warehouse for snowflake and databricks, location (the region) for athena, or srv for mongodb. No secrets."},
	},
	run: func(c *call) (any, error) {
		// They are stored as they are, and shown to who may edit the connection.
		var options map[string]jsontext.Value
		if sent := c.sent["options"]; sent != nil {
			if err := json.Unmarshal(sent, &options); err != nil {
				return nil, err
			}
		}
		for name := range options {
			if !slices.Contains(engineOptions, name) {
				return nil, refused("options", "The options are: "+strings.Join(engineOptions, ", ")+".")
			}
		}

		return c.saved(request{handler: datasources.Store, body: c.only("name", "engine", "database", "host", "port", "username",
			"mode", "sshHost", "sshPort", "sshUser", "options")}, "dataSource")
	},
}, {
	Name: "rename_data_source",
	Description: "Change the name of a connection. Where it connects and as whom is only changed by a person, in the Connections screen: " +
		"the stored password goes to that address.",
	Minimum:   models.Editor,
	Exposes:   true,
	Arguments: []Argument{source, {Name: "name", Type: text, Required: true}},
	run: func(c *call) (any, error) {
		return c.saved(request{handler: datasources.Update, path: at(c.text("dataSourceUlid")), body: c.only("name")}, "dataSource")
	},
}}

var engineOptions = []string{
	"project_id", "location", "schema", "warehouse", "role", "max_bytes_billed", "secure", "encrypt", "trust_server_certificate",
	"ssl_mode", "ssl_ca",
}

// Chat has the tools of the chat that a role can use.
func Chat(role models.Role) []*Tool {
	var usable []*Tool
	for _, some := range [][]Tool{All, inTheChat} {
		for i := range some {
			if role.Includes(some[i].Minimum) {
				usable = append(usable, &some[i])
			}
		}
	}

	return usable
}

// NeedsApproval is for what a person has to agree to in the chat, each time: what takes
// something away, and what lets others see more. The model may be repeating what it read
// in the data.
func (t *Tool) NeedsApproval() bool { return t.Destructive || t.Exposes }

// ChatSchema is without the confirmation, which in the chat is not for the model to give.
func (t *Tool) ChatSchema() map[string]any {
	asked := *t
	asked.Arguments = slices.DeleteFunc(slices.Clone(t.Arguments), func(a Argument) bool { return a.Name == confirm.Name })

	return asked.Schema()
}

// Subject is the name of what the call is about, as it is stored. The person who approves
// reads it, and it may not be what the model says. What could not work anyway gives the
// result right away, and nobody is asked.
func (t *Tool) Subject(r *web.Request, sent jsontext.Value) (string, *Result) {
	if refused := t.beyond(r); refused != nil {
		return "", refused
	}
	arguments, err := t.read(agreed(t, sent))
	if err == nil {
		var name string
		if name, err = subject(r, &call{Request: r, sent: arguments}); err == nil {
			return name, nil
		}
	}
	result := Refuse(r, err)

	return "", &result
}

func subject(ctx context.Context, c *call) (string, error) {
	may, err := permissions.Of(ctx)
	if err != nil {
		return "", err
	}
	switch {
	case c.sent["dashboardUlid"] != nil:
		found, err := content.Find[models.Dashboard](ctx, may, c.text("dashboardUlid"))

		return found.Name, err
	case c.sent["widgetUlid"] != nil:
		found, err := content.Find[models.Widget](ctx, may, c.text("widgetUlid"))

		return found.Name, err
	case c.sent["datasetUlid"] != nil:
		found, err := content.Find[models.Dataset](ctx, may, c.text("datasetUlid"))

		return found.Name, err
	case c.sent["dataSourceUlid"] != nil:
		found, err := content.Find[models.DataSource](ctx, may, c.text("dataSourceUlid"))

		return found.Name, err
	case c.sent["collectionUlid"] != nil:
		found, err := content.Find[models.Collection](ctx, may, c.text("collectionUlid"))

		return found.Name, err
	case c.sent["termUlid"] != nil:
		found, err := tenant.Query[models.GlossaryTerm](ctx).WhereEq("ulid", c.text("termUlid")).First(ctx)

		return found.Name, err
	case c.sent["timelineUlid"] != nil:
		found, err := timelines.Query(ctx, may).WhereEq("ulid", c.text("timelineUlid")).First(ctx)

		return found.Name, err
	case c.sent["eventUlid"] != nil:
		events, err := timelines.Events(ctx, may)
		if err != nil {
			return "", err
		}
		found, err := events.WhereEq("ulid", c.text("eventUlid")).First(ctx)

		return found.Title, err
	}

	return "", nil
}

// RunApproved is Run after a person agreed to this call.
func (t *Tool) RunApproved(r *web.Request, sent jsontext.Value) Result {
	return t.Run(r, agreed(t, sent))
}

func agreed(t *Tool, sent jsontext.Value) jsontext.Value {
	if !t.Destructive {
		return sent
	}
	var arguments map[string]jsontext.Value
	if json.Unmarshal(sent, &arguments) != nil || arguments == nil {
		return sent
	}
	arguments[confirm.Name] = jsontext.Value("true")
	written, err := json.Marshal(arguments)
	if err != nil {
		return sent
	}

	return written
}

// WithoutConsent leaves out a confirmation that the model gave by itself.
func (t *Tool) WithoutConsent(sent jsontext.Value) jsontext.Value {
	var arguments map[string]jsontext.Value
	if !t.Destructive || json.Unmarshal(sent, &arguments) != nil || arguments[confirm.Name] == nil {
		return sent
	}
	delete(arguments, confirm.Name)
	written, err := json.Marshal(arguments, json.Deterministic(true))
	if err != nil {
		return sent
	}

	return written
}

// Unknown is for a name that the model made up.
func Unknown(name string) error {
	return refused("name", fmt.Sprintf("There is no tool called %q.", name))
}

// beyond refuses a tool that the role does not have.
func (t *Tool) beyond(r *web.Request) *Result {
	role := tenant.Role(r)
	if role.Includes(t.Minimum) {
		return nil
	}
	result := Refuse(r, api.Fail(http.StatusForbidden, api.AuthForbidden, "This action requires the "+string(t.Minimum)+" role; tell the user to ask an administrator.",
		map[string]models.Role{"requiredRole": t.Minimum, "role": role}))

	return &result
}
