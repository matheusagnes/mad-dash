package tools

import (
	"encoding/json/jsontext"

	"go.laravel.com/web"

	"app/access"
	"app/engine/insight"
	"app/engine/schedule"
	"app/handlers/notifications"
	"app/models"
)

var (
	alertUlid        = Argument{Name: "alertUlid", Type: text, Required: true}
	subscriptionUlid = Argument{Name: "subscriptionUlid", Type: text, Required: true}
	enabled          = Argument{Name: "enabled", Type: boolean, Description: "Off keeps it and sends nothing."}
	recipients       = Argument{Name: "recipients", Type: list, Description: "Addresses of email. This list REPLACES the stored one."}
	attached         = Argument{Name: "attachments", Type: list, Description: `Files: "csv" and "xlsx" with the tables, "pdf" with the whole dashboard.`}
	groups           = Argument{Name: "groups", Type: list, Description: "ulids from list_recipient_groups: whoever is in them when it is sent gets it by email. This list REPLACES the stored one."}
	whose            = Argument{Name: "customerUlid", Type: text, Description: "Whose numbers it has, when `perCustomer` says that each customer has its own database. Without it they are the ones of the connection itself."}
	summary          = Argument{Name: "summary", Type: text, Description: "A text that opens the message, the same in every channel. {{name}} becomes a number: the names are in the `tokens` of the preview."}
	channels         = Argument{Name: "channels", Type: list, Description: "ulids from list_notification_channels. This list REPLACES the stored one."}
)

// notices has the tools about who is told of what. What they send leaves the organization, and
// goes on being drawn with the access of whoever saved it.
var notices = []Tool{{
	Name: "list_notification_channels",
	Description: "The Slack channels, webhooks and lists of email that alerts and subscriptions can be sent to. " +
		"Only a person makes one, in the studio: they have secrets.",
	Minimum: models.Editor,
	run: func(c *call) (any, error) {
		return c.whole("channels", request{handler: notifications.IndexChannels}, "ulid", "type", "name", "enabled", "summary", "lastError")
	},
}, {
	Name:        "list_recipient_groups",
	Description: "The groups of people that alerts and subscriptions can be sent to, with how many people each one has.",
	Minimum:     models.Editor,
	run: func(c *call) (any, error) {
		return c.whole("groups", request{handler: notifications.IndexGroups}, "ulid", "name", "people")
	},
}, {
	Name:        "list_alerts",
	Description: "The alerts of a widget: what each one waits for, whom it tells, and what it read last.",
	Minimum:     models.Viewer,
	Arguments:   []Argument{drawing},
	run: func(c *call) (any, error) {
		found, err := c.send(c, request{handler: notifications.IndexAlerts, path: c.widgetPath()})

		return map[string]any{"alerts": found.Data}, err
	},
}, {
	Name: "preview_alert",
	Description: "What a widget has that an alert can wait for (`metrics`), or, with a whole condition, what it reads now and " +
		"whether it would tell somebody. Saves and sends nothing. ALWAYS call it before create_alert.",
	Minimum:   models.Editor,
	Arguments: append(append([]Argument{drawing}, waitsFor(false)...), summary, whose),
	Counts:    true,
	run: func(c *call) (any, error) {
		found, err := c.send(c, request{
			handler: notifications.PreviewAlert, limits: []web.Middleware{access.ThrottleRenders{}},
			path: c.widgetPath(), body: c.only("metricPath", "operator", "threshold", "aggregation", "summary", "customerUlid"),
		})

		return found.Data, err
	},
}, {
	Name: "create_alert",
	Description: "Tell people when a number of a widget crosses a limit. It is looked at from time to time, with the access of this " +
		"person, and what it sends leaves the organization: ask the person who should get it.",
	Minimum:   models.Editor,
	Exposes:   true,
	Arguments: append(append([]Argument{drawing}, waitsFor(true)...), told...),
	run: func(c *call) (any, error) {
		return c.given("alert", request{handler: notifications.StoreAlert, path: c.widgetPath(), body: c.only(alertFields...)})
	},
}, {
	Name: "update_alert",
	Description: "Change an alert. What is left out stays as it is. From then on it is sent with the access of this person, " +
		"whoever made it.",
	Minimum:   models.Editor,
	Exposes:   true,
	Arguments: append(append([]Argument{drawing, alertUlid}, waitsFor(false)...), append(told[:len(told):len(told)], enabled)...),
	run: func(c *call) (any, error) {
		return c.given("alert", request{handler: notifications.UpdateAlert, path: c.widgetPath(), body: c.only(append(alertFields, "enabled")...)})
	},
}, {
	Name:        "delete_alert",
	Description: "Move an alert to the trash. It sends nothing more, and a person can bring it back for some weeks.",
	Minimum:     models.Editor,
	Destructive: true,
	Arguments:   []Argument{drawing, alertUlid, confirm},
	run: func(c *call) (any, error) {
		_, err := c.send(c, request{handler: notifications.DestroyAlert, path: c.widgetPath()})

		return map[string]string{"deleted": c.text("alertUlid")}, err
	},
}, {
	Name:        "list_subscriptions",
	Description: "Who gets a dashboard from time to time: when, in which formats, and how the last one went.",
	Minimum:     models.Viewer,
	Arguments:   []Argument{board},
	run: func(c *call) (any, error) {
		found, err := c.send(c, request{handler: notifications.IndexSubscriptions, path: c.boardPath()})

		return map[string]any{"subscriptions": found.Data}, err
	},
}, {
	Name: "preview_subscription_summary",
	Description: "What the summary of a subscription would say now, and all the `tokens` that it may have, as this person sees the " +
		"dashboard. Saves and sends nothing.",
	Minimum:   models.Editor,
	Arguments: []Argument{board, summary, boardFilters, whose},
	Counts:    true,
	run: func(c *call) (any, error) {
		found, err := c.send(c, request{
			handler: notifications.PreviewSummary, limits: []web.Middleware{access.ThrottleRenders{}},
			path: c.boardPath(), body: c.only("summary", "filters", "customerUlid"),
		})

		return found.Data, err
	},
}, {
	Name: "create_subscription",
	Description: "Send a dashboard to people every hour, day, week or month. It is drawn with the access of this person, " +
		"and what it sends leaves the organization: ask the person who should get it.",
	Minimum:   models.Editor,
	Exposes:   true,
	Arguments: append([]Argument{board}, sends(true)...),
	run: func(c *call) (any, error) {
		return c.given("subscription", request{handler: notifications.StoreSubscription, path: c.boardPath(), body: c.only(subscriptionFields...)})
	},
}, {
	Name: "update_subscription",
	Description: "Change when a dashboard is sent, or to whom. What is left out stays as it is. From then on it is drawn with the " +
		"access of this person, whoever made it.",
	Minimum:   models.Editor,
	Exposes:   true,
	Arguments: append(append([]Argument{board, subscriptionUlid}, sends(false)...), enabled),
	run: func(c *call) (any, error) {
		return c.given("subscription", request{
			handler: notifications.UpdateSubscription, path: c.boardPath(), body: c.only(append(subscriptionFields, "enabled")...),
		})
	},
}, {
	Name:        "delete_subscription",
	Description: "Move a subscription to the trash. It sends nothing more, and a person can bring it back for some weeks.",
	Minimum:     models.Editor,
	Destructive: true,
	Arguments:   []Argument{board, subscriptionUlid, confirm},
	run: func(c *call) (any, error) {
		_, err := c.send(c, request{handler: notifications.DestroySubscription, path: c.boardPath()})

		return map[string]string{"deleted": c.text("subscriptionUlid")}, err
	},
}}

var (
	alertFields = []string{"metricPath", "operator", "threshold", "aggregation", "recipients", "groups", "channels", "schedule",
		"cooldownMinutes", "once", "attachments", "summary", "customerUlid"}
	subscriptionFields = []string{"scheduleKind", "hour", "weekday", "monthday", "timezone", "recipients", "groups", "channels", "attachments", "mode",
		"filters", "charts", "onlyWithRows", "subject", "replyTo", "summary", "customerUlid"}
	cooldown = Argument{Name: "cooldownMinutes", Type: integer, Description: "How long it says nothing after telling. 60 by default."}
	often    = Argument{Name: "schedule", Type: object, Description: `When the number is looked at. {"kind":"minutes","every":15} is the default, with 1, 2, 5, 10, 15, 20 or 30. ` +
		`Also {"kind":"hourly"}, and daily, weekly or monthly with "hour", "weekday" (0 is Sunday) and "monthday", and {"kind":"cron","cron":"0 9 * * 1-5"}. ` +
		`"timezone" is as America/Sao_Paulo: use the one that whoami says.`}
	told = []Argument{recipients, groups, channels, often, cooldown,
		{Name: "once", Type: boolean, Description: "Whether it turns itself off after it tells somebody."},
		{Name: "attachments", Type: list, Description: `Files with the rows of the widget: "csv" and "xlsx".`}, summary, whose}
	boardFilters = Argument{Name: "filters", Type: object, Description: "The filters of the dashboard with other values, as a map of texts."}
)

func waitsFor(required bool) []Argument {
	return []Argument{
		{Name: "metricPath", Type: text, Description: "One of the `metrics` that preview_alert lists.", Required: required},
		{Name: "operator", Type: text, Enum: names(insight.Operators), Required: required},
		{Name: "threshold", Type: number, Required: required},
		{Name: "aggregation", Type: text, Description: "Which number of the column. first by default.", Enum: names(insight.Aggregations)},
	}
}

func sends(required bool) []Argument {
	return []Argument{
		{Name: "scheduleKind", Type: text, Enum: names([]schedule.Kind{schedule.Hourly, schedule.Daily, schedule.Weekly, schedule.Monthly}), Required: required},
		{Name: "hour", Type: integer, Description: "0 to 23, in `timezone`. All but hourly need it."},
		{Name: "weekday", Type: integer, Description: "0 is Sunday. For weekly."},
		{Name: "monthday", Type: integer, Description: "1 to 31. For monthly."},
		{Name: "timezone", Type: text, Description: "As America/Sao_Paulo. UTC when it is left out: use the one that whoami says."},
		recipients, groups, channels, attached, summary, whose,
		{Name: "mode", Type: text, Description: "digest has the numbers. insight tells what changed.", Enum: []string{"digest", "insight"}},
		boardFilters,
		{Name: "charts", Type: boolean, Description: "Whether the email shows the charts as pictures."},
		{Name: "onlyWithRows", Type: boolean, Description: "Whether nothing is sent when the dashboard has no rows."},
		{Name: "subject", Type: text, Description: "Of the email."},
		{Name: "replyTo", Type: text, Description: "The address that gets the answers."},
	}
}

func names[T ~string](values []T) []string {
	all := make([]string, len(values))
	for i, value := range values {
		all[i] = string(value)
	}

	return all
}

func (c *call) widgetPath() map[string]string {
	return map[string]string{"widget": c.text("widgetUlid"), "alert": c.text("alertUlid")}
}

func (c *call) boardPath() map[string]string {
	return map[string]string{"dashboard": c.text("dashboardUlid"), "subscription": c.text("subscriptionUlid")}
}

// given is what was stored, whole.
func (c *call) given(what string, asked request) (any, error) {
	stored, err := c.send(c, asked)

	return map[string]jsontext.Value{what: stored.Data}, err
}

// whole is a list that comes in one piece.
func (c *call) whole(name string, asked request, shown ...string) (any, error) {
	found, err := c.send(c, asked)
	if err != nil {
		return nil, err
	}
	items, err := each(found.Data, pick(shown...))

	return map[string]any{name: items}, err
}
