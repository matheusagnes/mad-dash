package repository

import (
	"context"
	"errors"
	"net"

	"app/engine/network"
)

func dial(ctx context.Context, kind, address string) (net.Conn, error) {
	guard, ok := ctx.Value(guardKey{}).(*network.Guard)
	if !ok {
		return nil, errors.New("repository: a call without a guard")
	}

	return guard.DialContext(ctx, kind, address)
}
