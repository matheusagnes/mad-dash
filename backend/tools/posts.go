package tools

import (
	"encoding/json/jsontext"
	"net/url"

	"app/access"
	"app/customers"
	"app/engine/social"
	"app/handlers/posts"
	"app/models"

	"go.laravel.com/web"
)

var postUlid = Argument{Name: "postUlid", Type: text, Required: true}

// writing has the tools about the posts of the social networks. They end in a draft: there is none that
// publishes, schedules or says what became of a post, and there must never be one.
var writing = []Tool{{
	Name: "list_post_profiles",
	Description: "Where the organization may publish in social networks: each profile with its network and customer, and what each network takes in a post " +
		"(kinds, letters, files and options). Read it before you write a post.",
	Minimum: models.Editor,
	run: func(c *call) (any, error) {
		profiles, err := c.send(c, request{handler: posts.IndexProfiles})
		if err != nil {
			return nil, err
		}
		networks, err := c.send(c, request{handler: posts.Networks})

		return map[string]any{"profiles": profiles.Data, "networks": networks.Data}, err
	},
}, {
	Name:        "list_posts",
	Description: "The posts for social networks, with their time, customer, places and status. Without a period, the newest first.",
	Minimum:     models.Editor,
	Arguments: append([]Argument{
		{Name: "from", Type: text, Description: "A moment with its zone, as 2027-01-31T00:00:00-03:00."}, {Name: "to", Type: text, Description: "As from, and not in the list."},
		{Name: "status", Type: text, Enum: names(models.PostStatuses)}, {Name: "customerUlid", Type: text},
	}, paged...),
	run: func(c *call) (any, error) {
		query := url.Values{}
		for _, name := range []string{"from", "to", "status", customers.Field} {
			if value := c.text(name); value != "" {
				query.Set(name, value)
			}
		}

		return c.index("posts", posts.Index, query, pick("ulid", "title", "customer", "status", "review", "publishAt", "places"))
	},
}, {
	Name:        "get_post",
	Description: "One post with its text in each place, what is wrong with it, and what people said of it.",
	Minimum:     models.Editor,
	Arguments:   []Argument{postUlid},
	run:         func(c *call) (any, error) { return c.given("post", request{handler: posts.Show, path: c.postPath()}) },
}, {
	Name: "create_post",
	Description: "Write a draft of a post for social networks. It is not published: a person looks at it in the studio and confirms it there, and you cannot do that for them. " +
		"Say so when you finish. Never make up a price, a date or a promise.",
	Minimum:   models.Editor,
	Writes:    true,
	Arguments: postFields,
	run: func(c *call) (any, error) {
		return c.given("post", request{handler: posts.Store, body: c.only(postNames()...)})
	},
}, {
	Name: "update_post",
	Description: "Change a draft of a post. What is left out stays as it is. If a person had confirmed it, they have to confirm it again. " +
		"The lists that you send take the place of the ones that it had.",
	Minimum:   models.Editor,
	Writes:    true,
	Arguments: append([]Argument{postUlid}, postFields...),
	run: func(c *call) (any, error) {
		return c.given("post", request{handler: posts.Update, path: c.postPath(), body: c.only(postNames()...)})
	},
}, {
	Name:        "comment_on_post",
	Description: "Say something about a post, or ask for its review. To approve it is of a person.",
	Minimum:     models.Editor,
	Writes:      true,
	Arguments:   []Argument{postUlid, {Name: "kind", Type: text, Required: true, Enum: []string{models.ReviewAsked, models.ReviewComment}}, {Name: "text", Type: text}},
	run: func(c *call) (any, error) {
		return c.given("post", request{handler: posts.StoreNote, path: c.postPath(), body: c.only("kind", "text")})
	},
}, {
	Name:        "delete_post",
	Description: "Delete a post that is not out anywhere. It cannot be brought back.",
	Minimum:     models.Editor,
	Destructive: true,
	Arguments:   []Argument{postUlid, confirm},
	run: func(c *call) (any, error) {
		_, err := c.send(c, request{handler: posts.Destroy, path: c.postPath()})

		return map[string]string{"deleted": c.text("postUlid")}, err
	},
}, {
	Name:        "list_post_snippets",
	Description: "The hashtags, signatures and variables of the posts. A variable is written as {{name}} in a text, and becomes its value for each customer.",
	Minimum:     models.Editor,
	run: func(c *call) (any, error) {
		found, err := c.send(c, request{handler: posts.IndexSnippets})

		return map[string]jsontext.Value{"snippets": found.Data}, err
	},
}, {
	Name:        "list_post_choices",
	Description: "What the network lets a profile choose now, as the boards of Pinterest or who may see a video in TikTok.",
	Minimum:     models.Editor,
	Arguments:   []Argument{{Name: "profileUlid", Type: text, Required: true}},
	run: func(c *call) (any, error) {
		return c.given("choices", request{handler: posts.Choices, limits: []web.Middleware{access.ThrottleConnectionTests{}}, path: map[string]string{"profile": c.text("profileUlid")}})
	},
}}

var postFields = []Argument{
	{Name: "title", Type: text, Description: "Only for the calendar."},
	{Name: "text", Type: text, Description: "What it says in every place that has no text of its own."},
	{Name: "customerUlid", Type: text, Description: "Whose post it is. Leave it out for one of the organization itself."},
	{Name: "publishAt", Type: text, Description: "When it should go out, with its zone, as 2027-01-31T09:00:00-03:00. It only does if a person confirms it."},
	{Name: "places", Type: list, Description: `Where it goes, as {"profileUlid": "...", "kind": "` + string(social.Feed) + `", "text": null, "options": {}}. The profiles are of the customer of the post.`},
	{Name: "files", Type: list, Description: `Pictures and videos that are in the library, as {"file": ulid, "alt": "what it shows"}.`},
}

func postNames() []string {
	all := make([]string, len(postFields))
	for i, field := range postFields {
		all[i] = field.Name
	}

	return all
}

func (c *call) postPath() map[string]string { return map[string]string{"post": c.text("postUlid")} }
