package connectors

import (
	"context"
	"errors"
	"slices"
	"strings"

	"app/engine/connector"
	"app/models"
)

// Put sends rows through a connection, and gives what the service said when it did not take them.
func Put(ctx context.Context, connection *models.ConnectorConnection, rows *connector.Rows) error {
	service, s, err := open(ctx, connection, "")
	if err == nil {
		to, takes := service.(connector.Destination)
		if !takes {
			return errors.New("connectors: " + connection.Connector + " takes no rows")
		}
		err = to.Put(ctx, s, rows)
	}
	if err != nil {
		return errors.Join(err, problem(ctx, connection, err))
	}

	return works(ctx, connection)
}

// told are the reasons that say more to a person than the code of the failure.
var told = []string{"spreadsheet", "dataset", "table_taken", "cells"}

// Why is a short code for what a service said of some rows, or empty when it said nothing.
func Why(err error) string {
	said, ok := errors.AsType[*connector.Failure](err)
	switch {
	case !ok:
		return ""
	case slices.Contains(told, said.Reason):
		return said.Reason
	}

	return strings.TrimPrefix(codes[said.Code], "connector.")
}
