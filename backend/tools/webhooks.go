package tools

import (
	"strings"

	"go.laravel.com/web"

	"app/access"
	"app/handlers/webhooks"
	"app/models"
	events "app/webhooks"
)

var (
	webhookUlid = Argument{Name: "webhookUlid", Type: text, Required: true}
	webhookName = Argument{Name: "name", Type: text}
	webhookURL  = Argument{Name: "url", Type: text, Description: "The address of the other system that gets the messages."}
	heard       = Argument{Name: "events", Type: list, Description: "Any of: " + strings.Join(events.Events, ", ") + ". This list REPLACES the stored one."}
)

// webhookTools are for other systems to be told of what happens. The secret that signs the messages
// does not travel through an agent.
var webhookTools = []Tool{{
	Name:        "list_webhooks",
	Description: "The other systems that are told of what happens here: which events each one gets, and whether the last message arrived.",
	Minimum:     models.Admin,
	run: func(c *call) (any, error) {
		found, err := c.send(c, request{handler: webhooks.Index})

		return found.Data, err
	},
}, {
	Name: "create_webhook",
	Description: "Tell another system when something happens here. What it sends leaves the organization, and has names but no numbers: " +
		"ask the person for the address. You do not get the secret that signs the messages: an administrator makes one in the studio, " +
		"in Settings, Webhooks.",
	Minimum:   models.Admin,
	Exposes:   true,
	Arguments: []Argument{required(webhookName), required(webhookURL), required(heard)},
	run: func(c *call) (any, error) {
		return c.webhook(request{handler: webhooks.Store, body: c.only("name", "url", "events")})
	},
}, {
	Name:        "update_webhook",
	Description: "Change a webhook, or turn it on and off. What is left out stays as it is.",
	Minimum:     models.Admin,
	Exposes:     true,
	Arguments:   []Argument{webhookUlid, webhookName, webhookURL, heard, enabled},
	run: func(c *call) (any, error) {
		return c.webhook(request{handler: webhooks.Update, path: at(c.text("webhookUlid")), body: c.only("name", "url", "events", "enabled")})
	},
}, {
	Name:        "test_webhook",
	Description: "Send a message without content to a webhook now, and say how it went.",
	Minimum:     models.Admin,
	Writes:      true,
	Arguments:   []Argument{webhookUlid},
	run: func(c *call) (any, error) {
		return c.given("delivery", request{
			handler: webhooks.Test, limits: []web.Middleware{access.ThrottleConnectionTests{}}, path: at(c.text("webhookUlid")),
		})
	},
}, {
	Name:        "delete_webhook",
	Description: "Delete a webhook for good. It does not go to the trash, and the other system hears of nothing more.",
	Minimum:     models.Admin,
	Destructive: true,
	Arguments:   []Argument{webhookUlid, confirm},
	run: func(c *call) (any, error) {
		return c.deleted(webhooks.Destroy, c.text("webhookUlid"))
	},
}}

// webhook is what was stored, without the secret.
func (c *call) webhook(asked request) (any, error) {
	stored, err := c.send(c, asked)
	if err != nil {
		return nil, err
	}
	shown, err := pick("ulid", "name", "host", "events", "enabled", "stoppedFor", "lastError")(stored.Data)

	return map[string]any{"webhook": shown}, err
}
