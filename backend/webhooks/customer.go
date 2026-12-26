package webhooks

import (
	"context"

	"go.laravel.com/db"

	"app/models"
	"app/tenant"
)

// customerOf is whose something is, or nil when it is of the organization itself. What went to
// the trash is still of its customer.
func customerOf(ctx context.Context, subject Subject) (*thing, error) {
	var collection *int64
	var err error
	switch subject.Kind {
	case "dashboard":
		collection, err = collectionOf[models.Dashboard](ctx, subject.ULID)
	case "widget":
		collection, err = collectionOf[models.Widget](ctx, subject.ULID)
	case "post":
		post, err := tenant.Query[models.Post](ctx).WhereEq("ulid", subject.ULID).First(ctx)
		if err != nil || post.CustomerID == nil {
			return nil, ignoreMissing(err)
		}

		return named(ctx, *post.CustomerID)

	case "account":
		source, err := tenant.WithTrash[models.DataSource](ctx).
			WhereIn("id", tenant.Query[models.ConnectorAccount](ctx).WhereEq("ulid", subject.ULID).Select("data_source_id")).First(ctx)
		if err != nil || source.CustomerID == nil {
			return nil, ignoreMissing(err)
		}

		return named(ctx, *source.CustomerID)
	case "file":
		export, err := tenant.Query[models.Export](ctx).WhereEq("ulid", subject.ULID).First(ctx)
		if err != nil {
			return nil, ignoreMissing(err)
		}
		if export.WidgetULID != nil {
			return customerOf(ctx, Subject{Kind: "widget", ULID: *export.WidgetULID})
		}
		if export.DashboardULID != nil {
			return customerOf(ctx, Subject{Kind: "dashboard", ULID: *export.DashboardULID})
		}
	}
	if err != nil || collection == nil {
		return nil, ignoreMissing(err)
	}
	found, err := tenant.WithTrash[models.Collection](ctx).WhereEq("id", *collection).First(ctx)
	if err != nil || found.CustomerID == nil {
		return nil, ignoreMissing(err)
	}

	return named(ctx, *found.CustomerID)
}

func named(ctx context.Context, id int64) (*thing, error) {
	customer, err := tenant.Query[models.Customer](ctx).WhereEq("id", id).First(ctx)
	if err != nil {
		return nil, ignoreMissing(err)
	}

	return &thing{customer.ULID, customer.Name}, nil
}

func collectionOf[M any](ctx context.Context, ulid string) (*int64, error) {
	found, err := tenant.WithTrash[M](ctx).WhereEq("ulid", ulid).Pluck[*int64](ctx, "collection_id")
	if err != nil || len(found) == 0 {
		return nil, err
	}

	return found[0], nil
}

func ignoreMissing(err error) error {
	if db.IsNotFound(err) {
		return nil
	}

	return err
}
