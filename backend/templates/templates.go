// Package templates makes the same dashboard for many customers. Each copy reads the connections of
// its customer, and follows the template until somebody changes it.
package templates

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"slices"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/audit"
	"app/boards"
	"app/content"
	"app/customers"
	"app/engine/failure"
	"app/models"
	"app/permissions"
	"app/solutions"
	"app/tenant"
)

// Template is a dashboard with everything that a copy needs.
type Template struct {
	Board    *models.Dashboard
	Document *solutions.Document
	// Sources are the connections that it reads, by the key that a copy maps.
	Sources  map[string]*models.DataSource
	contents string
}

// Open reads a template as it is now, which takes seeing all of it.
func Open(ctx context.Context, may *permissions.Permissions, ulid string) (*Template, error) {
	board, err := content.Query[models.Dashboard](ctx, may).WhereEq("ulid", ulid).WhereEq("template", true).First(ctx)
	if err != nil {
		return nil, err
	}
	document, contents, sources, err := solutions.Take(ctx, may, ulid)

	return &Template{&board, document, sources, contents}, err
}

// Copy is what a customer has of a template.
type Copy struct {
	models.TemplateCopy
	// Board is nil when the dashboard is in the trash, or the member may not see it.
	Board   *models.Dashboard
	Sources map[string]string
}

// Behind tells whether the template changed after the copy.
func (t *Template) Behind(c *Copy) bool { return c.Contents != t.contents }

// Copies are the ones of a template, by the id of the customer.
func Copies(ctx context.Context, may *permissions.Permissions, template *models.Dashboard) (map[int64]*Copy, error) {
	rows, err := tenant.Query[models.TemplateCopy](ctx).WhereEq("template_id", template.ID).Get(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(rows))
	for i, row := range rows {
		ids[i] = row.CopyID
	}
	found, err := content.Query[models.Dashboard](ctx, may).WhereIn("id", ids).Get(ctx)
	if err != nil {
		return nil, err
	}
	copies := map[int64]*Copy{}
	for _, row := range rows {
		one := &Copy{TemplateCopy: row, Sources: map[string]string{}}
		if err := json.Unmarshal([]byte(row.Sources), &one.Sources); err != nil {
			return nil, err
		}
		if at := slices.IndexFunc(found, func(d models.Dashboard) bool { return d.ID == row.CopyID }); at >= 0 {
			one.Board = &found[at]
		}
		copies[row.CustomerID] = one
	}

	return copies, nil
}

// Choice is a connection that a copy may read in place of one of the template.
type Choice struct {
	*models.DataSource
	// Own is false for the connection of the template itself, which others read too.
	Own bool
}

// Choices are the connections for each one of the template: the ones of the customer that speak the
// same SQL, and the one of the template when it is of nobody.
func (t *Template) Choices(ctx context.Context, may *permissions.Permissions, customer int64) (map[string][]Choice, error) {
	theirs, err := content.Query[models.DataSource](ctx, may).WhereEq("customer_id", customer).OrderBy("name").Get(ctx)
	if err != nil {
		return nil, err
	}
	choices := map[string][]Choice{}
	for key, source := range t.Sources {
		choices[key] = []Choice{}
		if source.PerCustomer { // it already is another one for each of them
			choices[key] = append(choices[key], Choice{DataSource: source})
		}
		for i := range theirs {
			if theirs[i].Engine == source.Engine {
				choices[key] = append(choices[key], Choice{&theirs[i], true})
			}
		}
		if source.CustomerID == nil && !source.PerCustomer {
			choices[key] = append(choices[key], Choice{DataSource: source})
		}
	}

	return choices, nil
}

// Suggested is the connection to read when nobody says it: the one that the copy already reads, or
// the only one that is certainly of the customer.
func Suggested(copied *Copy, key string, choices []Choice) *models.DataSource {
	var only *models.DataSource
	for _, choice := range choices {
		if copied != nil && copied.Sources[key] == choice.ULID {
			return choice.DataSource
		}
		if !choice.Own && !choice.PerCustomer {
			continue
		}
		if choice.PerCustomer {
			return choice.DataSource
		}
		if only != nil {
			return nil
		}
		only = choice.DataSource
	}

	return only
}

// Order is what somebody asks for one customer.
type Order struct {
	Customer *models.Customer
	// Sources has the ULID of a connection for some keys. The others get the suggested one.
	Sources map[string]string
	// Collection is where to file a new copy. Nil is the first one of the customer that the member
	// may edit, or a new one.
	Collection *models.Collection
}

type Status string

const (
	Created   Status = "created"
	Updated   Status = "updated"
	Unchanged Status = "unchanged"
	// Kept is a copy that somebody changed, and stays as it is.
	Kept Status = "kept"
	// Refused is one that could not be made. The reason says why.
	Refused Status = "refused"
)

// Outcome is what happened, or would happen, to the copy of a customer.
type Outcome struct {
	Customer *models.Customer
	Status   Status
	Reason   string
	// Changed names what somebody changed, or what the template changes.
	Changed []string
	Board   *solutions.Opened
}

// Maker makes the copies of a template.
type Maker struct {
	*Template
	May     *permissions.Permissions
	Publish bool
	// Dry only tells what would happen.
	Dry bool
}

// errDry undoes what was only tried.
var errDry = errors.New("templates: only a trial")

// Make makes the copy of one customer, or brings it up to date. What refuses one is told in its
// outcome, so that the others are still made.
func (m *Maker) Make(ctx context.Context, order Order) (*Outcome, error) {
	outcome := &Outcome{Customer: order.Customer, Changed: []string{}}
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		if err := m.make(ctx, order, outcome); err != nil {
			return err
		}
		if m.Dry {
			return errDry
		}

		return nil
	})
	if errors.Is(err, errDry) {
		if outcome.Status == Created {
			outcome.Board = nil // it is gone with the trial
		}

		return outcome, nil
	}
	code := ""
	if refused, ok := errors.AsType[*failure.Error](err); ok {
		code = refused.Code
		if reason, ok := refused.Details.Get("reason"); ok {
			code, _ = reason.(string)
		}
	} else if refused, ok := errors.AsType[*api.Error](err); ok && refused.Status < http.StatusInternalServerError {
		code = refused.Code
	}
	if code != "" {
		return &Outcome{Customer: order.Customer, Status: Refused, Reason: code, Changed: []string{}}, nil
	}

	return outcome, err
}

func refuse(reason string) error {
	return failure.New(failure.Invalid, "This copy cannot be made.", failure.Details("reason", reason))
}

func (m *Maker) make(ctx context.Context, order Order, outcome *Outcome) error {
	copies, err := Copies(ctx, m.May, m.Board)
	if err != nil {
		return err
	}
	copied := copies[order.Customer.ID]
	install := solutions.Install{Document: m.Document, Key: strings.ToLower("template-" + m.Board.ULID + "-" + order.Customer.ULID)}
	if copied != nil && copied.Board == nil {
		// Somebody deleted it, and wants another now.
		if err := solutions.Forget(ctx, copied.Key); err != nil {
			return err
		}
		if err := model.Delete(ctx, &copied.TemplateCopy); err != nil {
			return err
		}
		copied = nil
	}
	sources, err := m.connect(ctx, copied, order)
	if err != nil {
		return err
	}
	install.Mapping = map[string]any{}
	for key, ulid := range sources {
		install.Mapping[key] = ulid
	}
	may := m.May
	if copied == nil {
		collection, isNew, err := m.collection(ctx, order)
		if err != nil {
			return err
		}
		install.Collection = &collection.ID
		if isNew { // what they could do was read before it
			if may, err = permissions.Of(ctx); err != nil {
				return err
			}
		}
	}

	plan, err := install.Plan(ctx, may, nil)
	if err != nil {
		return err
	}
	changed := false
	for _, entry := range plan.Entries {
		switch entry.Status {
		case solutions.Conflict:
			if *entry.Reason != "local_changes" && *entry.Reason != "missing_resource" {
				return refuse(*entry.Reason)
			}
			outcome.Status, outcome.Reason = Kept, *entry.Reason
			outcome.Changed = append(outcome.Changed, entry.Name)
		case solutions.Created, solutions.Updated:
			changed = true
		}
	}
	if copied != nil {
		outcome.Board = &solutions.Opened{ULID: copied.Board.ULID, Name: copied.Board.Name}
	}
	if outcome.Status == Kept {
		return nil
	}
	outcome.Status = Unchanged
	if copied == nil {
		outcome.Status = Created
	} else if changed {
		outcome.Status = Updated
		for _, entry := range plan.Entries {
			if entry.Status == solutions.Created || entry.Status == solutions.Updated {
				outcome.Changed = append(outcome.Changed, entry.Name)
			}
		}
	}

	result, err := install.Put(ctx, may)
	if err != nil {
		return err
	}
	root := result.Dashboards[slices.IndexFunc(m.Document.Dashboards, func(b solutions.Board) bool { return b.Key == m.Document.Key })]
	outcome.Board = &root

	return m.finish(ctx, order.Customer, copied, install.Key, sources, result, outcome)
}

// connect gives a connection to each one of the template. It is of the customer, or of nobody.
func (m *Maker) connect(ctx context.Context, copied *Copy, order Order) (map[string]string, error) {
	choices, err := m.Choices(ctx, m.May, order.Customer.ID)
	if err != nil {
		return nil, err
	}
	for key := range order.Sources {
		if m.Sources[key] == nil {
			return nil, refuse("unknown_source")
		}
	}
	sources := map[string]string{}
	for key := range m.Sources {
		chosen := Suggested(copied, key, choices[key])
		if ulid := order.Sources[key]; ulid != "" {
			at := slices.IndexFunc(choices[key], func(c Choice) bool { return c.ULID == ulid })
			if at < 0 {
				return nil, refuse("other_source")
			}
			chosen = choices[key][at].DataSource
		}
		if chosen == nil {
			return nil, refuse("missing_source")
		}
		sources[key] = chosen.ULID
	}

	return sources, nil
}

// collection is where a new copy goes, which has to be of the customer.
func (m *Maker) collection(ctx context.Context, order Order) (collection *models.Collection, isNew bool, err error) {
	if order.Collection != nil {
		if order.Collection.CustomerID == nil || *order.Collection.CustomerID != order.Customer.ID {
			return nil, false, refuse("other_collection")
		}

		return order.Collection, false, m.May.MustEdit(models.CollectionSubject, order.Collection.ID)
	}
	theirs, err := content.Query[models.Collection](ctx, m.May).WhereEq("customer_id", order.Customer.ID).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, false, err
	}
	for i := range theirs {
		if m.May.Edit(models.CollectionSubject, theirs[i].ID) {
			return &theirs[i], false, nil
		}
	}
	made := &models.Collection{Name: order.Customer.Name}

	return made, true, customers.NewCollection(ctx, made, &order.Customer.ID)
}

// finish publishes the copy and remembers what it was made of.
func (m *Maker) finish(ctx context.Context, customer *models.Customer, copied *Copy, key string, sources map[string]string, result *solutions.Result, outcome *Outcome) error {
	written, err := json.Marshal(sources, json.Deterministic(true))
	if err != nil {
		return err
	}
	board, err := tenant.Query[models.Dashboard](ctx).WhereEq("ulid", outcome.Board.ULID).First(ctx)
	if err != nil {
		return err
	}
	if copied == nil {
		err = tenant.Create(ctx, &models.TemplateCopy{
			TemplateID: m.Board.ID, CustomerID: customer.ID, CopyID: board.ID, Key: key, Sources: string(written), Contents: m.contents,
		})
	} else {
		err = model.Update(ctx, &copied.TemplateCopy, db.Values{"sources": string(written), "contents": m.contents})
	}
	if err != nil {
		return err
	}
	if m.Publish && !m.Dry {
		for _, opened := range result.Dashboards {
			one, err := tenant.Query[models.Dashboard](ctx).WhereEq("ulid", opened.ULID).First(ctx)
			if err != nil {
				return err
			}
			if _, _, err := boards.Publish(ctx, &one, nil); err != nil {
				return err
			}
		}
	}
	if outcome.Status == Unchanged {
		return nil
	}

	return audit.Record(ctx, models.TemplateApplied, audit.OfDashboard(&board), audit.Details{
		"template": m.Board.Name, "customer": customer.Name, "status": string(outcome.Status),
	})
}

// Used counts the copies of each template that the member may know of.
func Used(ctx context.Context, templates []models.Dashboard) (map[int64]int, error) {
	ids := make([]int64, len(templates))
	for i, one := range templates {
		ids[i] = one.ID
	}
	rows, err := tenant.Query[models.TemplateCopy](ctx).WhereIn("template_id", ids).
		WhereIn("customer_id", customers.Visible(ctx).WhereNull("archived_at").Select("id")).Get(ctx)
	used := map[int64]int{}
	for _, row := range rows {
		used[row.TemplateID]++
	}

	return used, err
}

// Sorted puts what needs somebody first: what was refused, then what was kept.
func Sorted(outcomes []*Outcome) {
	order := map[Status]int{Refused: 0, Kept: 1, Created: 2, Updated: 2, Unchanged: 3}
	slices.SortStableFunc(outcomes, func(a, b *Outcome) int { return cmp.Compare(order[a.Status], order[b.Status]) })
}
