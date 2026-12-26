package connectors

import (
	"context"

	"go.laravel.com/model"

	"app/engine/connector"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/tenant"
)

// Said are the guides of the services that a message speaks of, among the ones whose accounts the
// member may see, by the name of the connector. Message is as connector.IsSaid takes it.
func Said(ctx context.Context, may *permissions.Permissions, message string) (map[string]string, error) {
	if limited, err := rowaccess.Limited(ctx); err != nil || limited {
		return nil, err
	}
	accounts, err := Accounts(ctx, may)
	if err != nil {
		return nil, err
	}
	found, err := guides(ctx, accounts)
	for name := range found {
		if !connector.IsSaid(name, message) {
			delete(found, name)
		}
	}

	return found, err
}

// Shown are the guides of the services that some data sources have, for who sees a dashboard of them.
func Shown(ctx context.Context, sources []string) (map[string]string, error) {
	return guides(ctx, tenant.Query[models.ConnectorAccount](ctx).
		WhereIn("data_source_id", tenant.Query[models.DataSource](ctx).WhereIn("ulid", sources).Select("id")))
}

func guides(ctx context.Context, accounts *model.Builder[models.ConnectorAccount]) (map[string]string, error) {
	names, err := accounts.Distinct().Pluck[string](ctx, "connector")
	found := map[string]string{}
	for _, name := range names {
		if text := connector.Guide(name); text != "" {
			found[name] = text
		}
	}

	return found, err
}
