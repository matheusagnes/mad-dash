package tools

import (
	"net/url"

	"go.laravel.com/web"

	"app/handlers/collections"
	"app/handlers/dashboards"
	"app/handlers/datasets"
	"app/handlers/timelines"
	"app/handlers/widgets"
	"app/models"
)

var (
	folder   = Argument{Name: "collectionUlid", Type: text, Required: true}
	timeline = Argument{Name: "timelineUlid", Type: text, Required: true}
	event    = Argument{Name: "eventUlid", Type: text, Required: true}
	when     = Argument{Name: "at", Type: text, Description: "The day, as 2026-12-26, or the moment, as 2026-12-26T14:30, on the clock of the organization."}
)

// places has the tools about where things are kept.
var places = []Tool{{
	Name:        "list_collections",
	Description: "The collections (folders) of this organization, and how many things each one has.",
	Minimum:     models.Viewer,
	run: func(c *call) (any, error) {
		return c.whole("collections", request{handler: collections.Index}, "ulid", "name", "description", "restricted", "counts")
	},
}, {
	Name:        "create_collection",
	Description: "Create a collection (folder). Everybody in the organization sees it, until a person restricts it in the studio.",
	Minimum:     models.Editor,
	Writes:      true,
	Arguments:   []Argument{{Name: "name", Type: text, Required: true}, description},
	run: func(c *call) (any, error) {
		return c.saved(request{handler: collections.Store, body: c.only("name", "description")}, "collection")
	},
}, {
	Name:        "update_collection",
	Description: "Change the name or the description of a collection.",
	Minimum:     models.Editor,
	Writes:      true,
	Arguments:   []Argument{folder, {Name: "name", Type: text}, description},
	run: func(c *call) (any, error) {
		return c.saved(request{handler: collections.Update, path: at(c.text("collectionUlid")), body: c.only("name", "description")}, "collection")
	},
}, {
	Name: "move_to_collection",
	Description: "Put a dashboard, a widget or a semantic model in a collection. Send only one of the three. " +
		"Who may see the collection is who will see it: moving something changes that.",
	Minimum: models.Editor,
	Exposes: true,
	Arguments: []Argument{
		{Name: "collectionUlid", Type: text, Description: "Empty takes it out of any collection.", Required: true},
		{Name: "dashboardUlid", Type: text}, {Name: "widgetUlid", Type: text}, {Name: "datasetUlid", Type: text},
	},
	run: func(c *call) (any, error) {
		var kind string
		var moves web.Handler
		for name, handler := range map[string]web.Handler{
			"dashboardUlid": dashboards.Update, "widgetUlid": widgets.Update, "datasetUlid": datasets.Update,
		} {
			if c.text(name) == "" {
				continue
			}
			if kind != "" {
				return nil, refused(name, "Send only one of dashboardUlid, widgetUlid and datasetUlid.")
			}
			kind, moves = name, handler
		}
		if kind == "" {
			return nil, refused("dashboardUlid", "Send dashboardUlid, widgetUlid or datasetUlid.")
		}

		return c.saved(request{handler: moves, path: at(c.text(kind)), body: c.only("collectionUlid")}, "moved")
	},
}, {
	Name: "delete_collection",
	Description: "Move a collection to the trash. What is in it stays, out of any collection. A person can bring it back " +
		"for some weeks, empty.",
	Minimum:     models.Admin,
	Destructive: true,
	Arguments:   []Argument{folder, confirm},
	run: func(c *call) (any, error) {
		return c.deleted(collections.Destroy, c.text("collectionUlid"))
	},
}}

// happenings has the tools about the events that explain a chart.
var happenings = []Tool{{
	Name:        "list_timelines",
	Description: "The timelines: sets of events that charts with dates show, of the whole organization or of one dashboard or model.",
	Minimum:     models.Viewer,
	Arguments:   paged,
	run: func(c *call) (any, error) {
		return c.index("timelines", timelines.Index, nil, pick("ulid", "name", "description", "scope", "dashboard", "dataset", "eventsCount"))
	},
}, {
	Name:        "list_events",
	Description: "What happened, newest first: campaigns, releases, holidays. Read it before you explain why a number changed.",
	Minimum:     models.Viewer,
	Arguments:   append([]Argument{{Name: "timelineUlid", Type: text, Description: "Only the ones of this timeline."}}, paged...),
	run: func(c *call) (any, error) {
		return c.index("events", timelines.IndexEvents, url.Values{"timeline": {c.text("timelineUlid")}}, pick("ulid", "title", "description", "at", "allDay", "timeline"))
	},
}, {
	Name:        "create_timeline",
	Description: "Create a timeline. With dashboardUlid or datasetUlid, only the charts of that one show it.",
	Minimum:     models.Editor,
	Writes:      true,
	Arguments:   []Argument{{Name: "name", Type: text, Required: true}, description, {Name: "dashboardUlid", Type: text}, {Name: "datasetUlid", Type: text}},
	run: func(c *call) (any, error) {
		body := c.only("name", "description")
		body["dashboard"], body["dataset"] = c.sent["dashboardUlid"], c.sent["datasetUlid"]

		return c.saved(request{handler: timelines.Store, body: body.sent()}, "timeline")
	},
}, {
	Name:        "create_event",
	Description: "Mark something that happened in a timeline, for the charts to show it.",
	Minimum:     models.Editor,
	Writes:      true,
	Arguments:   []Argument{timeline, {Name: "title", Type: text, Required: true}, required(when), description},
	run: func(c *call) (any, error) {
		return c.given("event", request{handler: timelines.StoreEvent, path: at(c.text("timelineUlid")), body: c.only("title", "at", "description")})
	},
}, {
	Name:        "update_event",
	Description: "Change an event. What is left out stays as it is.",
	Minimum:     models.Editor,
	Writes:      true,
	Arguments:   []Argument{event, {Name: "title", Type: text}, when, description},
	run: func(c *call) (any, error) {
		return c.given("event", request{handler: timelines.UpdateEvent, path: at(c.text("eventUlid")), body: c.only("title", "at", "description")})
	},
}, {
	Name:        "delete_event",
	Description: "Move an event to the trash. A person can bring it back for some weeks.",
	Minimum:     models.Editor,
	Destructive: true,
	Arguments:   []Argument{event, confirm},
	run: func(c *call) (any, error) {
		return c.deleted(timelines.DestroyEvent, c.text("eventUlid"))
	},
}}

func required(a Argument) Argument {
	a.Required = true

	return a
}

// sent leaves out what the agent did not send.
func (a arguments) sent() arguments {
	for name, value := range a {
		if value == nil {
			delete(a, name)
		}
	}

	return a
}
