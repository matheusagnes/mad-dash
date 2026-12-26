package tools

import (
	"go.laravel.com/web"

	"app/access"
	"app/engine/target"
	"app/handlers/goals"
	"app/models"
)

var goalUlid = Argument{Name: "goalUlid", Type: text, Required: true}

// aims has the tools about what the organization wants of its metrics.
var aims = []Tool{{
	Name: "list_goals",
	Description: "What the organization wants of its metrics: each goal with its model and metric. A widget of that model draws it with " +
		"{set: ulid} in style.goals, or follows it with goal: {set, unit} in a gauge. Prefer them to a number that you would write yourself. " +
		"One with by has a number for each part, such as each region or each customer: a widget draws the ones of the parts that it is about, " +
		"and nothing for whoever does not read a whole part.",
	Minimum: models.Viewer,
	run: func(c *call) (any, error) {
		found, err := c.send(c, request{handler: goals.Index})

		return map[string]any{"goals": found.Data}, err
	},
}, {
	Name:        "get_goal",
	Description: "One goal with the number of each of its periods.",
	Minimum:     models.Viewer,
	Arguments:   []Argument{goalUlid},
	run: func(c *call) (any, error) {
		return c.given("goal", request{handler: goals.Show, path: c.goalPath()})
	},
}, {
	Name: "get_goal_progress",
	Description: "How one goal of the organization is doing now: the value, the goal of this month (or year, or day), what is expected by today, " +
		"the projection and the state. Null when nothing is wanted now.",
	Minimum:   models.Viewer,
	Counts:    true,
	Arguments: []Argument{goalUlid},
	run: func(c *call) (any, error) {
		return c.given("now", request{handler: goals.Now, limits: []web.Middleware{access.ThrottleRenders{}}, path: c.goalPath()})
	},
}, {
	Name:        "create_goal",
	Description: "Create a goal for a metric of a model. It has no numbers until you call set_goal_values.",
	Minimum:     models.Editor,
	Writes:      true,
	Arguments:   append([]Argument{{Name: "datasetUlid", Type: text, Required: true}}, aiming(true)...),
	run: func(c *call) (any, error) {
		body := c.goalFields()
		body["dataset"] = c.sent["datasetUlid"]

		return c.given("goal", request{handler: goals.Store, body: body})
	},
}, {
	Name:        "update_goal",
	Description: "Change what a goal is about. What is left out stays as it is, and so do its numbers.",
	Minimum:     models.Editor,
	Writes:      true,
	Arguments:   append([]Argument{goalUlid}, aiming(false)...),
	run: func(c *call) (any, error) {
		return c.given("goal", request{handler: goals.Update, path: c.goalPath(), body: c.goalFields()})
	},
}, {
	Name: "set_goal_values",
	Description: "Write the numbers of a goal, one for each period. The periods that you do not send stay as they are. " +
		"The numbers are what the person said: never make one up, nor take it from what was sold.",
	Minimum: models.Editor,
	Writes:  true,
	Arguments: []Argument{goalUlid, {Name: "values", Type: list, Required: true, Description: `Up to 400, as {"unit": "month", "startsOn": "2027-01-01", "value": 1000}. ` +
		"The unit is year, month or day, startsOn is the first day of the period, and a null value erases the number."}},
	run: func(c *call) (any, error) {
		return c.given("goal", request{handler: goals.UpdateValues, path: c.goalPath(), body: c.only("values")})
	},
}, {
	Name:        "delete_goal",
	Description: "Move a goal to the trash. The charts stop showing it, and a person can bring it back for some weeks.",
	Minimum:     models.Editor,
	Destructive: true,
	Arguments:   []Argument{goalUlid, confirm},
	run: func(c *call) (any, error) {
		_, err := c.send(c, request{handler: goals.Destroy, path: c.goalPath()})

		return map[string]string{"deleted": c.text("goalUlid")}, err
	},
}}

var goalFields = []string{"name", "metric", "field", "kind"}

func (c *call) goalFields() arguments {
	body := c.only(goalFields...)
	if place := c.sent["timelineUlid"]; place != nil {
		body["timeline"] = place
	}

	return body
}

func aiming(required bool) []Argument {
	return []Argument{
		{Name: "name", Type: text, Required: required},
		{Name: "metric", Type: text, Description: "The name of a metric of the model.", Required: required},
		{Name: "field", Type: text, Description: "The date of the model that says which period a row is in.", Required: required},
		{Name: "kind", Type: text, Description: "reach is a number to get to, limit one not to pass, minimum one not to fall below. reach by default.", Enum: names(target.Kinds)},
		{Name: "timelineUlid", Type: text, Description: "Where to write an event at the end of each month and year of the goal, met or missed, with the number. Empty for nowhere."},
	}
}

func (c *call) goalPath() map[string]string { return map[string]string{"goal": c.text("goalUlid")} }
