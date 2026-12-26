package network

import (
	"context"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func (g *Guard) isOwn(ctx context.Context, source Source) bool {
	switch source.Engine {
	case "bigquery", "snowflake", "athena", "lake":
		return false
	case "sqlite":
		return slices.ContainsFunc(g.Own, func(own Source) bool {
			return own.Engine == "sqlite" && sameFile(own.Database, source.Database)
		})
	}

	return slices.ContainsFunc(g.Own, func(own Source) bool {
		return own.Engine != "sqlite" && strings.EqualFold(own.Database, strings.TrimSpace(source.Database)) &&
			g.sameServer(ctx, own.Host, source.Host)
	})
}

func sameFile(a, b string) bool {
	first, err := os.Stat(a)
	if err != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	second, err := os.Stat(b)

	return err == nil && os.SameFile(first, second)
}

// sameServer does not look at the port, because a proxy can listen on another one. The
// product may know its server by a name that hides that it runs on this machine, so a
// source on this machine is always taken for it.
func (g *Guard) sameServer(ctx context.Context, own, source string) bool {
	if strings.EqualFold(own, source) {
		return true
	}
	ips := g.lookup(ctx, source)
	if isSocket(source) || slices.ContainsFunc(ips, isThisMachine) {
		return true
	}

	return slices.ContainsFunc(g.lookup(ctx, own), func(ip netip.Addr) bool {
		return slices.ContainsFunc(ips, func(other netip.Addr) bool { return actual(ip) == actual(other) })
	})
}

// isSocket holds for what drivers read as "this machine".
func isSocket(host string) bool { return host == "" || strings.HasPrefix(host, "/") }

func isThisMachine(ip netip.Addr) bool {
	ip = actual(ip)
	if ip.IsLoopback() || ip.IsUnspecified() {
		return true
	}
	interfaces, _ := net.InterfaceAddrs()

	return slices.ContainsFunc(interfaces, func(address net.Addr) bool {
		prefix, err := netip.ParsePrefix(address.String())

		return err == nil && actual(prefix.Addr()) == ip
	})
}
