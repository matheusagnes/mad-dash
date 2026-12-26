package tools

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http"
	"net/url"
	"strconv"

	"go.laravel.com/web"

	"app/api"
	"app/content"
	"app/engine/widget"
	"app/models"
	"app/permissions"
	"app/tenant"
)

// call is one use of a tool.
type call struct {
	*web.Request
	sent    arguments
	drawing jsontext.Value
}

func (c *call) text(name string) string {
	var value string
	if sent := c.sent[name]; sent != nil {
		_ = json.Unmarshal(sent, &value) // its type was checked
	}

	return value
}

func (c *call) number(name string) (value float64, sent bool) {
	if sent := c.sent[name]; sent == nil || json.Unmarshal(sent, &value) != nil {
		return 0, false
	}

	return value, true
}

// only are the arguments a handler reads from the body, of the ones that were sent.
func (c *call) only(names ...string) arguments {
	body := arguments{}
	for _, name := range names {
		if value := c.sent[name]; value != nil {
			body[name] = value
		}
	}

	return body
}

// request is what the studio would send.
type request struct {
	handler web.Handler
	limits  []web.Middleware // the ones of its route
	path    map[string]string
	query   url.Values
	body    arguments
}

type answer struct {
	Data jsontext.Value `json:"data"`
	Meta jsontext.Value `json:"meta,omitzero"`
}

func (c *call) send(ctx context.Context, asked request) (answer, error) {
	body, err := json.Marshal(asked.body)
	if err != nil {
		return answer{}, err
	}
	sent, err := http.NewRequestWithContext(ctx, http.MethodPost, "/api/agent?"+asked.query.Encode(), bytes.NewReader(body))
	if err != nil {
		return answer{}, err
	}
	sent.RemoteAddr = c.RemoteAddr
	sent.Header.Set("Content-Type", "application/json")
	for name, value := range asked.path {
		sent.SetPathValue(name, value)
	}

	next := web.Next(asked.handler)
	for _, limit := range asked.limits {
		inner := next
		next = func(r *web.Request) *web.Response { return limit.Handle(r, inner) }
	}
	// A new request has a context without the application.
	response := next(web.NewRequest(sent).WithContext(ctx))
	if err := response.Cause(); err != nil {
		return answer{}, err
	}
	if response.Status >= http.StatusBadRequest {
		return answer{}, api.Fail(response.Status, api.RequestMalformed, http.StatusText(response.Status))
	}
	var given answer
	if len(response.Body) > 0 {
		err = json.Unmarshal(response.Body, &given)
	}

	return given, err
}

// at is the path of a route about one thing.
func at(ulid string) map[string]string { return map[string]string{"ulid": ulid} }

// page asks for a part of a list, by name.
func (c *call) page(query url.Values) url.Values {
	if query == nil {
		query = url.Values{}
	}
	if search := c.text("search"); search != "" {
		query.Set("search", search)
	}
	limit, sent := c.number("limit")
	if !sent {
		limit = 50
	}
	query.Set("perPage", strconv.Itoa(int(min(max(limit, 1), 100))))
	if page, sent := c.number("page"); sent {
		query.Set("page", strconv.Itoa(int(max(page, 1))))
	}

	return query
}

var paged = []Argument{
	{Name: "search", Type: text, Description: "Part of the name."},
	{Name: "limit", Type: integer, Description: "How many at a time. 50 by default, 100 at most."},
	{Name: "page", Type: integer, Description: "The first is 1. `meta` says how many there are."},
}

// trusted narrows a list to what the organization lets the assistant use.
func (c *call) trusted(asked arguments) arguments {
	if tenant.Organization(c).Assistant().OnlyVerified {
		asked["verified"] = jsontext.Value("true")
	}

	return asked
}

// mustBeTrusted looks at the model that the numbers come from. SQL that somebody typed has none.
func (c *call) mustBeTrusted() error {
	if !tenant.Organization(c).Assistant().OnlyVerified {
		return nil
	}
	may, err := permissions.Of(c)
	if err != nil {
		return err
	}
	var badge models.Verification
	if ulid := c.text("widgetUlid"); ulid != "" {
		found, err := content.Find[models.Widget](c, may, ulid)
		if err != nil {
			return err
		}
		if found.DatasetID != nil {
			dataset, err := content.Query[models.Dataset](c, may).WhereEq("id", *found.DatasetID).Get(c)
			if err != nil {
				return err
			}
			for i := range dataset {
				badge = dataset[i].Verification
			}
		}
	} else if ulid := c.text("datasetUlid"); ulid != "" && c.text("kind") != string(widget.SQL) {
		found, err := content.Find[models.Dataset](c, may, ulid)
		if err != nil {
			return err
		}
		badge = found.Verification
	} else if ulid := c.text("goalUlid"); ulid != "" {
		goal, err := tenant.Query[models.Goal](c).WhereEq("ulid", ulid).
			WhereIn("dataset_id", content.Query[models.Dataset](c, may).Select("id")).With("dataset").First(c)
		if err != nil {
			return err
		}
		badge = goal.Dataset.Verification
	}

	return content.MustBeTrusted(c, badge)
}

// index is a list with only what helps to choose from it.
func (c *call) index(name string, handler web.Handler, query url.Values, shown func(jsontext.Value) (jsontext.Value, error)) (any, error) {
	found, err := c.send(c, request{handler: handler, query: c.page(query), body: c.trusted(arguments{})})
	if err != nil {
		return nil, err
	}
	items, err := each(found.Data, shown)

	return map[string]any{name: items, "meta": found.Meta}, err
}

func each(all jsontext.Value, shown func(jsontext.Value) (jsontext.Value, error)) ([]jsontext.Value, error) {
	items := []jsontext.Value{}
	err := json.Unmarshal(all, &items)
	for i := 0; i < len(items) && err == nil; i++ {
		items[i], err = shown(items[i])
	}

	return items, err
}

// pick keeps some members of an object, in the order given.
func pick(names ...string) func(jsontext.Value) (jsontext.Value, error) {
	return func(from jsontext.Value) (jsontext.Value, error) {
		var members map[string]jsontext.Value
		if err := json.Unmarshal(from, &members); err != nil {
			return nil, err
		}

		return keep(members, names)
	}
}

func keep(members map[string]jsontext.Value, names []string) (jsontext.Value, error) {
	var out bytes.Buffer
	encoder := jsontext.NewEncoder(&out)
	if err := encoder.WriteToken(jsontext.BeginObject); err != nil {
		return nil, err
	}
	for _, name := range names {
		if value, ok := members[name]; ok {
			if err := encoder.WriteToken(jsontext.String(name)); err != nil {
				return nil, err
			}
			if err := encoder.WriteValue(value); err != nil {
				return nil, err
			}
		}
	}
	if err := encoder.WriteToken(jsontext.EndObject); err != nil {
		return nil, err
	}

	return bytes.TrimSpace(out.Bytes()), nil
}
