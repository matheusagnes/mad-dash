package customers

import (
	"context"

	"go.laravel.com/db"

	"app/audit"
	"app/models"
	"app/rowaccess"
	"app/tenant"
)

// Databases is what each customer reads in place of a connection, by the id of the customer.
func Databases(ctx context.Context, source *models.DataSource) (map[int64]*models.DataSource, error) {
	rows, err := tenant.Query[models.CustomerDatabase](ctx).WhereEq("data_source_id", source.ID).Get(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(rows))
	for i, row := range rows {
		ids[i] = row.TargetID
	}
	found, err := tenant.Query[models.DataSource](ctx).WhereIn("id", ids).Get(ctx)
	if err != nil {
		return nil, err
	}
	of := map[int64]*models.DataSource{}
	for _, row := range rows {
		for i := range found {
			if found[i].ID == row.TargetID {
				of[row.CustomerID] = &found[i]
			}
		}
	}

	return of, nil
}

// unfit is why a connection may not answer in place of another, or empty. It has to be of the
// customer, to speak the same SQL and to have no rules of its own, which nobody would apply.
func unfit(ctx context.Context, source, target *models.DataSource, customer int64) string {
	switch {
	case target.CustomerID == nil || *target.CustomerID != customer:
		return "other_customer"
	case target.Engine != source.Engine:
		return "engine"
	case target.PerCustomer || rowaccess.HoldsUploads(ctx, target):
		return "kind"
	case target.RowSecurityEnabled:
		return "rules"
	}

	return ""
}

// Fits tells whether a connection may answer in place of another for its customer.
func Fits(ctx context.Context, source, target *models.DataSource) bool {
	return target.CustomerID != nil && unfit(ctx, source, target, *target.CustomerID) == ""
}

// Assign says whether each customer reads its own database in place of a connection, and which
// one. The people of who has one may see the connection from then on, and never read its rows.
func Assign(ctx context.Context, source *models.DataSource, perCustomer bool, chosen map[*models.Customer]*models.DataSource, confirmed bool) error {
	if source.CustomerID != nil {
		return refuse("perCustomer", "customer", "This connection is of one customer.")
	}
	if perCustomer && rowaccess.HoldsUploads(ctx, source) {
		return refuse("perCustomer", "uploads", "The spreadsheets of everybody are in one file.")
	}
	for customer, target := range chosen {
		if reason := unfit(ctx, source, target, customer.ID); reason != "" {
			return refuse("databases", reason, "This connection cannot answer for "+customer.Name+".")
		}
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		readers, err := ReadersOf(ctx, source)
		if err != nil {
			return err
		}
		before, err := RowsOf(ctx, source)
		if err != nil {
			return err
		}
		after := before
		after.PerCustomer = perCustomer
		opened := after.Opened(&before, readers)
		if err := MustConfirm(opened, confirmed); err != nil {
			return err
		}
		if _, err := tenant.Query[models.DataSource](ctx).WhereEq("id", source.ID).Update(ctx, db.Values{"per_customer": perCustomer}); err != nil {
			return err
		}
		source.PerCustomer = perCustomer
		if _, err := tenant.Query[models.CustomerDatabase](ctx).WhereEq("data_source_id", source.ID).Delete(ctx); err != nil {
			return err
		}
		for customer, target := range chosen {
			row := &models.CustomerDatabase{CustomerID: customer.ID, DataSourceID: source.ID, TargetID: target.ID}
			if err := tenant.Create(ctx, row); err != nil {
				return err
			}
			if err := show(ctx, source, customer); err != nil {
				return err
			}
		}
		details := audit.Details{"perCustomer": perCustomer, "databases": len(chosen)}
		if len(opened) > 0 {
			details["shared"] = len(opened)
		}

		return audit.Record(ctx, models.CustomerDatabases, audit.OfDataSource(source), details)
	})
}

// show lets the team and the people of the customer see a connection, if they did not yet.
func show(ctx context.Context, source *models.DataSource, customer *models.Customer) error {
	groups, err := groupsOf(ctx, customer)
	if err != nil {
		return err
	}
	for _, group := range groups {
		given, err := tenant.Query[models.GroupAccessGrant](ctx).WhereEq("subject_type", models.DataSourceSubject).
			WhereEq("subject_id", source.ID).WhereEq("access_group_id", group.ID).Exists(ctx)
		if err != nil {
			return err
		}
		if given {
			continue
		}
		err = tenant.Create(ctx, &models.GroupAccessGrant{
			AccessGroupID: group.ID, SubjectType: models.DataSourceSubject, SubjectID: source.ID, Permission: "view", Queries: "sql", CreatedBy: tenant.Author(ctx),
		})
		if err != nil {
			return err
		}
	}

	return nil
}
