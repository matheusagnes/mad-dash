// Package templates answers about the dashboards that are copied for the customers.
package templates

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/content"
	"app/customers"
	"app/engine/ordered"
	"app/input"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/solutions"
	"app/templates"
	"app/tenant"
)

type summary struct {
	ULID        string              `json:"ulid"`
	Name        string              `json:"name"`
	Description *string             `json:"description"`
	Collection  *content.Collection `json:"collection"`
	Permissions models.Abilities    `json:"permissions"`
	// Copies is how many of the customers of the member have one.
	Copies    int     `json:"copies"`
	UpdatedAt *string `json:"updatedAt"`
}

func Index(r *web.Request) *web.Response {
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	found, err := content.Query[models.Dashboard](r, may).WhereEq("template", true).OrderBy("name").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	used, err := templates.Used(r, found)
	if err != nil {
		return web.Fail(err)
	}
	shown, err := summaries(r, may, found...)
	if err != nil {
		return web.Fail(err)
	}
	for i := range found {
		shown[i].Copies = used[found[i].ID]
	}

	return api.OK(shown)
}

func summaries(ctx context.Context, may *permissions.Permissions, found ...models.Dashboard) ([]summary, error) {
	items := make([]content.Item, len(found))
	for i, board := range found {
		items[i] = content.Item{ID: board.ID, Place: permissions.Place{Collection: board.CollectionID}}
	}
	details, err := content.Describe(ctx, may, models.DashboardKind, items...)
	if err != nil {
		return nil, err
	}
	shown := make([]summary, len(found))
	for i, board := range found {
		shown[i] = summary{
			ULID: board.ULID, Name: board.Name, Description: board.Description, Collection: details[i].Collection,
			Permissions: details[i].Permissions, UpdatedAt: api.Time(&board.UpdatedAt),
		}
	}

	return shown, nil
}

type source struct {
	Key    string `json:"key"`
	Name   string `json:"name"`
	Engine string `json:"engine"`
}

type choice struct {
	ULID string `json:"ulid"`
	Name string `json:"name"`
	// Own is false for a connection that others read too.
	Own bool `json:"own"`
}

type copied struct {
	ULID string `json:"ulid"`
	Name string `json:"name"`
	// Behind: the template changed after it.
	Behind    bool    `json:"behind"`
	UpdatedAt *string `json:"updatedAt"`
}

type reader struct {
	Customer customers.Name `json:"customer"`
	Copy     *copied        `json:"copy"`
	// Sources has, for each one of the template, the connection that will be read. It is null when
	// somebody has to choose.
	Sources     map[string]*string  `json:"sources"`
	Choices     map[string][]choice `json:"choices"`
	Collections []customers.Name    `json:"collections"`
}

// Show tells which customers have a copy, and what each one can read.
func Show(r *web.Request) *web.Response {
	template, may, err := open(r)
	if err != nil {
		return web.Fail(err)
	}
	shown := struct {
		summary
		Sources   []source `json:"sources"`
		Customers []reader `json:"customers"`
	}{Sources: []source{}, Customers: []reader{}}
	about, err := summaries(r, may, *template.Board)
	if err != nil {
		return web.Fail(err)
	}
	shown.summary = about[0]
	for _, one := range template.Document.Sources {
		shown.Sources = append(shown.Sources, source{one.Key, one.Name, one.Engine})
	}
	copies, err := templates.Copies(r, may, template.Board)
	if err != nil {
		return web.Fail(err)
	}
	collections, err := content.Query[models.Collection](r, may).WhereNotNull("customer_id").OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	theirs, err := customers.Visible(r).WhereNull("archived_at").OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	for _, customer := range theirs {
		one := reader{
			Customer: customers.Name{ULID: customer.ULID, Name: customer.Name},
			Sources:  map[string]*string{}, Choices: map[string][]choice{}, Collections: []customers.Name{},
		}
		found := copies[customer.ID]
		if found != nil && found.Board == nil {
			found = nil
		}
		if found != nil {
			one.Copy = &copied{found.Board.ULID, found.Board.Name, template.Behind(found), api.Time(&found.UpdatedAt)}
			shown.Copies++
		}
		choices, err := template.Choices(r, may, customer.ID)
		if err != nil {
			return web.Fail(err)
		}
		for key, may := range choices {
			one.Choices[key] = make([]choice, len(may))
			for i, c := range may {
				one.Choices[key][i] = choice{c.ULID, c.Name, c.Own}
			}
			if chosen := templates.Suggested(found, key, may); chosen != nil {
				one.Sources[key] = &chosen.ULID
			} else {
				one.Sources[key] = nil
			}
		}
		for _, c := range collections {
			if *c.CustomerID == customer.ID && may.Edit(models.CollectionSubject, c.ID) {
				one.Collections = append(one.Collections, customers.Name{ULID: c.ULID, Name: c.Name})
			}
		}
		shown.Customers = append(shown.Customers, one)
	}

	return api.OK(shown)
}

// open is for who may read how the template is written.
func open(r *web.Request) (*templates.Template, *permissions.Permissions, error) {
	if err := rowaccess.MustNotBeLimited(r); err != nil {
		return nil, nil, err
	}
	may, err := permissions.Of(r)
	if err != nil {
		return nil, nil, err
	}
	template, err := templates.Open(r, may, r.PathValue("ulid"))

	return template, may, err
}

// Update makes a template of a dashboard, or an ordinary one again. The copies stay.
func Update(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("template", "required|boolean")); err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	board, err := content.Find[models.Dashboard](r, may, r.PathValue("ulid"))
	if err != nil {
		return web.Fail(err)
	}
	if err := may.MustEditContent(permissions.Place{Collection: board.CollectionID}); err != nil {
		return web.Fail(err)
	}
	if chosen := data.Bool("template"); chosen != board.Template {
		if chosen { // one that cannot be copied is no template, and this says why
			if err := rowaccess.MustNotBeLimited(r); err != nil {
				return web.Fail(err)
			}
			if _, _, _, err := solutions.Take(r, may, board.ULID); err != nil {
				return web.Fail(err)
			}
		}
		err = audit.Change(r, models.TemplateChosen, audit.OfDashboard(board), audit.Details{"template": chosen}, func(ctx context.Context) error {
			return model.Update(ctx, board, db.Values{"template": chosen})
		})
		if err != nil {
			return web.Fail(err)
		}
	}

	return api.OK(map[string]bool{"template": board.Template})
}

type outcome struct {
	Customer  customers.Name    `json:"customer"`
	Status    templates.Status  `json:"status"`
	Reason    string            `json:"reason,omitzero"`
	Changed   []string          `json:"changed"`
	Dashboard *solutions.Opened `json:"dashboard"`
}

// Plan tells what Apply would do. It writes nothing.
func Plan(r *web.Request) *web.Response { return apply(r, true) }

// Apply makes the copies, or brings them up to date. A copy that somebody changed stays as it is.
func Apply(r *web.Request) *web.Response { return apply(r, false) }

func apply(r *web.Request, dry bool) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("customers", "required|array|list|min:1|max:100"),
		input.F("customers.*", "required|array:customerUlid,sources,collectionUlid"),
		input.F("customers.*.customerUlid", "required|string|size:26|distinct"),
		input.F("customers.*.sources", "sometimes|nullable|array|max:50"),
		input.F("customers.*.sources.*", "string|size:26"),
		input.F("customers.*.collectionUlid", "sometimes|nullable|string|size:26"),
		input.F("publish", "sometimes|boolean"),
	)
	if err != nil {
		return web.Fail(err)
	}
	template, may, err := open(r)
	if err != nil {
		return web.Fail(err)
	}
	sent, _ := data.Get("customers")
	list, _ := ordered.Simplify(sent).([]any)
	orders := make([]templates.Order, len(list))
	for i, one := range list { // all of them, before the first is made
		if orders[i], err = order(r, may, input.NewData(one)); err != nil {
			return web.Fail(err)
		}
	}
	maker := templates.Maker{Template: template, May: may, Publish: data.Bool("publish"), Dry: dry}
	made := make([]*templates.Outcome, len(orders))
	for i, order := range orders {
		if made[i], err = maker.Make(r, order); err != nil {
			return web.Fail(err)
		}
	}
	templates.Sorted(made)
	shown := make([]outcome, len(made))
	for i, one := range made {
		shown[i] = outcome{customers.Name{ULID: one.Customer.ULID, Name: one.Customer.Name}, one.Status, one.Reason, one.Changed, one.Board}
	}

	return api.OK(shown)
}

func order(ctx context.Context, may *permissions.Permissions, data input.Data) (templates.Order, error) {
	order := templates.Order{Sources: map[string]string{}}
	customer, err := customers.Visible(ctx).WhereEq("ulid", data.String("customerUlid")).WhereNull("archived_at").First(ctx)
	if err != nil {
		return order, err
	}
	order.Customer = &customer
	chosen, _ := data.Get("sources")
	for key, ulid := range ordered.Entries(chosen) {
		order.Sources[key], _ = ulid.(string)
	}
	if ulid := data.String("collectionUlid"); ulid != "" {
		order.Collection, err = content.Find[models.Collection](ctx, may, ulid)
	}

	return order, err
}
