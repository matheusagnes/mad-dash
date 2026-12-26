package tools

import (
	"encoding/json/v2"
	"maps"
	"slices"
	"strings"

	"app/access"
	"app/engine/modelcode"
	"app/handlers/contentcode"
	"app/models"

	"go.laravel.com/web"
)

var contentFiles = Argument{
	Name: "files", Type: object, Required: true,
	Description: `The text of each file by its path, {"cards/revenue.yaml": "version: 1\n…"}. What is not here stays as it is.`,
}

// asFiles are for who works with the content as text. They read and change everything, so they
// are for administrators, as the page of the studio is.
var asFiles = []Tool{{
	Name: "read_content_files",
	Description: "The content of the organization as YAML files: collections, themes, models, snippets, glossary, timelines, cards and dashboards. " +
		"Without `paths`, the names of the files. Read mad-dash://reference/content-files before you write one.",
	Minimum:   models.Admin,
	Arguments: []Argument{{Name: "paths", Type: list, Description: `The files to read, as ["dashboards/sales.yaml"], or a whole folder, as ["cards/"].`}},
	run: func(c *call) (any, error) {
		found, err := c.send(c, request{handler: contentcode.Files})
		if err != nil {
			return nil, err
		}
		var content struct {
			Files      modelcode.Files `json:"files"`
			Unreadable []string        `json:"unreadable"`
		}
		if err := json.Unmarshal(found.Data, &content); err != nil {
			return nil, err
		}
		var wanted []string
		if sent := c.sent["paths"]; sent != nil {
			if err := json.Unmarshal(sent, &wanted); err != nil {
				return nil, refused("paths", "Each path is a text.")
			}
		}
		if wanted == nil {
			return map[string]any{"paths": slices.Sorted(maps.Keys(content.Files)), "unreadable": content.Unreadable}, nil
		}
		maps.DeleteFunc(content.Files, func(name, _ string) bool {
			return !slices.ContainsFunc(wanted, func(path string) bool {
				return name == path || strings.HasSuffix(path, "/") && strings.HasPrefix(name, path)
			})
		})

		return map[string]any{"files": content.Files}, nil
	},
}, {
	Name: "plan_content_files",
	Description: "What applying some files would create and change, and what is wrong in them. Nothing is written. " +
		"The `review` of the answer goes to apply_content_files.",
	Minimum:   models.Admin,
	Arguments: []Argument{contentFiles},
	run: func(c *call) (any, error) {
		found, err := c.send(c, request{handler: contentcode.Plan, body: c.only("files")})

		return found.Data, err
	},
}, {
	Name: "apply_content_files",
	Description: "Apply the files of a plan, all of them or none. Dashboards change in their drafts: publish_dashboard shows them to people. " +
		"Models and cards change at once. Nothing is taken away.",
	Minimum: models.Admin,
	Exposes: true,
	Arguments: []Argument{
		contentFiles, {Name: "review", Type: text, Description: "The one that plan_content_files gave for these files.", Required: true},
	},
	run: func(c *call) (any, error) {
		found, err := c.send(c, request{handler: contentcode.Import, body: c.only("files", "review")})

		return found.Data, err
	},
}, {
	Name: "propose_content_changes",
	Description: "Write the content as it is here to a new branch of the git repository of the organization, for a person to review. " +
		"The branch that is read does not change.",
	Minimum: models.Admin,
	Exposes: true,
	Arguments: []Argument{
		{Name: "message", Type: text, Description: "The message of the commit: what changed and why.", Required: true},
		{Name: "branch", Type: text, Description: "The name of the new branch. One is made without it."},
	},
	run: func(c *call) (any, error) {
		found, err := c.send(c, request{
			handler: contentcode.Propose, limits: []web.Middleware{access.ThrottleConnectionTests{}}, body: c.only("message", "branch"),
		})

		return found.Data, err
	},
}}
