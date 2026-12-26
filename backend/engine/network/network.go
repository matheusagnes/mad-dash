// Package network decides where the product may connect when a user typed the address.
package network

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"syscall"

	"app/engine/failure"
)

// ErrPrivate is in the error of every connection that was refused.
var ErrPrivate = errors.New("the address is private or reserved")

// ErrInsecure is about a secret that would cross the internet for anybody to read.
var ErrInsecure = errors.New("the address is public and has no https")

type Guard struct {
	// BlockPrivate refuses the machine itself, its network and every reserved address.
	// The addresses where clouds hand out credentials are always refused.
	BlockPrivate bool
	// OnlyPrivate refuses everything else, for what must not cross the internet.
	OnlyPrivate bool
	// Own are the databases of the product. Nobody may use one as a source.
	Own []Source

	resolver *net.Resolver
	// plain is for connections without TLS that carry a secret: they stay in the private network.
	plain bool
}

// Source is what a data source says of the database it reads.
type Source struct {
	Engine   string
	Host     string
	Database string // the path of the file for SQLite
	// Through is the SSH server to go through, or empty.
	Through string
}

// DialContext connects to an address that may hold a name. The check is made on the IP of
// each attempt, after the name was resolved: what the name says a moment before or after
// does not matter.
func (g *Guard) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	dialer := net.Dialer{
		Resolver: g.resolver,
		Control: func(_, address string, _ syscall.RawConn) error {
			target, err := netip.ParseAddrPort(address)
			if err != nil {
				// A socket in the file system is this machine too.
				if g.BlockPrivate {
					return ErrPrivate
				}

				return nil
			}

			return g.check(target.Addr())
		},
	}

	return dialer.DialContext(ctx, network, address)
}

func (g *Guard) check(ip netip.Addr) error {
	if isMetadata(ip) || g.BlockPrivate && isPrivate(ip) {
		return ErrPrivate
	}
	if g.OnlyPrivate && !isPrivate(ip) {
		return ErrPublic
	}
	if g.plain && !isPrivate(ip) {
		return ErrInsecure
	}

	return nil
}

// ErrPublic is for an address outside of the network of the installation.
var ErrPublic = errors.New("the address is public")

// CheckSecret tells, when somebody saves an address that will get a secret, what ClientForSecrets
// would refuse later. Without https it has to be known to be private, so its name has to exist.
func (g *Guard) CheckSecret(ctx context.Context, address *url.URL) error {
	guard := g
	if address.Scheme != "https" {
		guard = g.withoutTLS()
		if len(g.lookup(ctx, address.Hostname())) == 0 {
			return ErrInsecure
		}
	}

	return guard.CheckHost(ctx, address.Hostname())
}

func (g *Guard) withoutTLS() *Guard {
	plain := *g
	plain.plain = true

	return &plain
}

// CheckHost tells, when somebody saves an address, what DialContext would refuse later. A
// name that does not exist passes: it cannot be connected to either.
func (g *Guard) CheckHost(ctx context.Context, host string) error {
	for _, ip := range g.lookup(ctx, host) {
		if err := g.check(ip); err != nil {
			return err
		}
	}

	return nil
}

func (g *Guard) lookup(ctx context.Context, host string) []netip.Addr {
	if host == "" {
		return nil
	}
	resolver := g.resolver
	if resolver == nil {
		resolver = net.DefaultResolver
	}
	ips, _ := resolver.LookupNetIP(ctx, "ip", host)

	return ips
}

// CheckSource refuses a source that is the product's own database or is not reachable
// under these rules.
func (g *Guard) CheckSource(ctx context.Context, source Source) error {
	if g.isOwn(ctx, source) {
		return failure.New(failure.InvalidDatasource, "Data source points at the internal mad-dash database.", nil)
	}
	if source.Engine == "sqlite" {
		return nil
	}

	host := source.Host
	if source.Through != "" {
		host = source.Through // which resolves the name of the database itself
	}
	if g.CheckHost(ctx, host) != nil {
		return failure.New(failure.InvalidDatasource, "Data source resolves to a private or reserved network address.", nil)
	}

	return nil
}
