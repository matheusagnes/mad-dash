package tools

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/url"

	"go.laravel.com/web"

	"app/access"
	"app/handlers/customers"
	"app/models"
	"app/overview"
)

var compare = Tool{
	Name: "compare_customers",
	Description: "The customers of this person side by side, with the indicators that the organization chose, in the last days up to yesterday " +
		"and in the same number of days before. `status` says when there is no number: `failed` could not be read, and is not a zero. " +
		"`totals` adds the total of all of them, with how many are missing in it.",
	Minimum: models.Viewer,
	Counts:  true,
	Arguments: []Argument{
		{Name: "days", Type: text, Enum: overview.Days, Description: "30 when it is left out."},
		{Name: "page", Type: integer, Description: "Each page has 20 customers."},
		{Name: "totals", Type: boolean},
	},
	run: func(c *call) (any, error) {
		query, limits := url.Values{}, []web.Middleware{access.ThrottleRenders{}}
		if days := c.text("days"); days != "" {
			query.Set("days", days)
		}
		found, err := c.send(c, request{handler: customers.Overview, limits: limits, query: query, body: c.only("page")})
		if err != nil {
			return nil, err
		}
		answer := map[string]jsontext.Value{"overview": found.Data}
		var withTotals bool
		if sent := c.sent["totals"]; sent != nil {
			_ = json.Unmarshal(sent, &withTotals) // its type was checked
		}
		if withTotals {
			all, err := c.send(c, request{handler: customers.Totals, limits: limits, query: query})
			if err != nil {
				return nil, err
			}
			answer["all"] = all.Data
		}

		return answer, nil
	},
}
