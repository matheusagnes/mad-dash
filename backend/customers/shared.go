package customers

import (
	"context"
	"net/http"
	"slices"

	"go.laravel.com/db"

	"app/api"
	"app/models"
	"app/rowaccess"
	"app/tenant"
)

// Whole is what the people of a customer would read every row of, in a connection that is not
// only theirs.
type Whole struct {
	DataSource Name `json:"dataSource"`
	Customer   Name `json:"customer"`
	// Tables are the ones that no rule narrows for them. Without rules it is left out, and is all
	// of them.
	Tables []string `json:"tables,omitzero"`
}

// Rows are how a connection is read, now or after a change.
type Rows struct {
	Source  *models.DataSource
	ByRules bool
	Rules   []rowaccess.Rule
	// PerCustomer: nobody of a customer reads these rows, but the ones of their own database.
	PerCustomer bool
}

// RowsOf is how a connection is read now.
func RowsOf(ctx context.Context, source *models.DataSource) (Rows, error) {
	rules, err := rowaccess.Rules(ctx, source, nil)

	return Rows{source, source.RowSecurityEnabled, rules, source.PerCustomer}, err
}

// Opened is what these rows open to the groups of people that the others, which may be none,
// did not.
func (now Rows) Opened(before *Rows, groups []Reading) []Whole {
	var opened []Whole
	for _, group := range groups {
		tables := now.whole(&group)
		if before != nil {
			had := before.whole(&group)
			if had == nil {
				continue // it was all open
			}
			if tables != nil {
				tables = slices.DeleteFunc(tables, func(table string) bool { return slices.Contains(had, table) })
			}
		}
		if tables == nil || len(tables) > 0 {
			opened = append(opened, Whole{Name{now.Source.ULID, now.Source.Name}, Name{group.Customer.ULID, group.Customer.Name}, tables})
		}
	}

	return opened
}

// whole are the tables that everybody of the group, or somebody, reads every row of. Nil is
// all of them.
func (now Rows) whole(group *Reading) []string {
	if now.PerCustomer {
		return []string{}
	}
	if !now.ByRules {
		return nil
	}
	tables := []string{}
	for _, rule := range now.Rules {
		if rule.Mode == "all" || slices.ContainsFunc(rule.Grants, func(g rowaccess.Grant) bool {
			return g.Every && (g.Group != nil && *g.Group == group.ID || g.User != nil && slices.Contains(group.Members, *g.User))
		}) {
			tables = append(tables, rule.Name)
		}
	}

	return tables
}

// Reading is the group of the people of a customer.
type Reading struct {
	ID       int64
	Customer *models.Customer
	Members  []int64
}

// Readings picks the groups that are of the people of a customer.
func Readings(ctx context.Context, groups []int64) ([]Reading, error) {
	if len(groups) == 0 {
		return nil, nil
	}
	found, err := tenant.Query[models.AccessGroup](ctx).WhereIn("id", groups).WhereEq("customer_part", models.People).With("members").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	readings := make([]Reading, len(found))
	for i, group := range found {
		c, err := tenant.Query[models.Customer](ctx).WhereEq("id", *group.CustomerID).First(ctx)
		if err != nil {
			return nil, err
		}
		readings[i] = Reading{ID: group.ID, Customer: &c}
		for _, user := range group.Members {
			readings[i].Members = append(readings[i].Members, user.ID)
		}
	}

	return readings, nil
}

// ReadersOf are the groups of people of customers that were given a connection.
func ReadersOf(ctx context.Context, source *models.DataSource) ([]Reading, error) {
	if source.CustomerID != nil {
		return nil, nil
	}
	groups, err := tenant.Query[models.GroupAccessGrant](ctx).WhereEq("subject_type", models.DataSourceSubject).WhereEq("subject_id", source.ID).
		Pluck[int64](ctx, "access_group_id")
	if err != nil {
		return nil, err
	}

	return Readings(ctx, groups)
}

// Given is what giving a collection or a connection to the groups would open to the people of
// customers. What is of another customer is refused, confirmed or not.
func Given(ctx context.Context, kind models.Subject, id int64, of *int64, groups []int64) ([]Whole, error) {
	readings, err := Readings(ctx, groups)
	if err != nil || len(readings) == 0 {
		return nil, err
	}
	if of != nil && slices.ContainsFunc(readings, func(r Reading) bool { return r.Customer.ID != *of }) {
		return nil, refuse("groupIds", "other_customer", "This is of another customer.")
	}
	query := tenant.Query[models.DataSource](ctx).WhereEq("id", id)
	if kind == models.CollectionSubject {
		query = tenant.Query[models.DataSource](ctx).WhereIn("id", db.Table("widgets").
			WhereEq("organization_id", tenant.Organization(ctx).ID).WhereEq("collection_id", id).WhereNull("deleted_at").Select("data_source_id"))
	}
	sources, err := query.WhereNull("customer_id").OrderBy("name").Get(ctx)
	if err != nil {
		return nil, err
	}
	var opened []Whole
	for i := range sources {
		now, err := RowsOf(ctx, &sources[i])
		if err != nil {
			return nil, err
		}
		opened = append(opened, now.Opened(nil, readings)...)
	}

	return opened, nil
}

// ConfirmField is how a request says that it knows what it opens.
const ConfirmField = "confirmShared"

// MustConfirm refuses what opens the rows of everybody to one customer, until somebody says that
// it is meant.
func MustConfirm(opened []Whole, confirmed bool) error {
	if len(opened) == 0 || confirmed {
		return nil
	}

	return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed,
		"The people of a customer would read every row of a connection that others share. Write data access rules, or confirm it.",
		struct {
			Reason string  `json:"reason"`
			Opens  []Whole `json:"opens"`
		}{"shared_rows", opened})
}
