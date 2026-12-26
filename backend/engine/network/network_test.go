package network

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"app/engine/failure"
)

// names answers DNS questions with what addresses returns for the name.
func names(t *testing.T, addresses func(name string) []string) *net.Resolver {
	t.Helper()
	server, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { server.Close() })
	go func() {
		buffer := make([]byte, 1500)
		for {
			n, client, err := server.ReadFrom(buffer)
			if err != nil {
				return
			}
			server.WriteTo(answer(buffer[:n], addresses), client)
		}
	}()

	return &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "udp", server.LocalAddr().String())
	}}
}

func answer(question []byte, addresses func(name string) []string) []byte {
	var labels []string
	end := 12
	for question[end] != 0 {
		length := int(question[end])
		labels = append(labels, string(question[end+1:end+1+length]))
		end += 1 + length
	}
	kind := binary.BigEndian.Uint16(question[end+1:])
	end += 5

	var records []byte
	count := uint16(0)
	const a = 1
	if kind == a {
		for _, address := range addresses(strings.Join(labels, ".")) {
			ip := netip.MustParseAddr(address).As4()
			records = append(records, 0xc0, 12, 0, a, 0, 1, 0, 0, 0, 0, 0, 4)
			records = append(records, ip[:]...)
			count++
		}
	}
	header := make([]byte, 12)
	copy(header, question[:2])
	binary.BigEndian.PutUint16(header[2:], 0x8180)
	binary.BigEndian.PutUint16(header[4:], 1)
	binary.BigEndian.PutUint16(header[6:], count)

	return append(append(header, question[12:end]...), records...)
}

// listen returns the port of a server on 127.0.0.1.
func listen(t *testing.T) string {
	t.Helper()
	server, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { server.Close() })
	_, port, _ := net.SplitHostPort(server.Addr().String())

	return port
}

func TestPrivateAddresses(t *testing.T) {
	for _, address := range strings.Fields(`10.0.0.5 172.16.8.1 172.31.255.255 192.168.1.10 127.0.0.1 127.9.9.9
		169.254.1.1 100.64.1.1 0.0.0.0 0.1.2.3 192.0.2.1 198.18.0.1 224.0.0.1 240.0.0.1 255.255.255.255
		:: ::1 fe80::1 fe80::1%eth0 fc00::1 fd12::1 ff02::1 2001:db8::1 2001::1 2002:7f00:1:: ::7f00:1
		::ffff:127.0.0.1 ::ffff:10.0.0.5 64:ff9b::7f00:1 64:ff9b:1::1 100::1
		169.254.169.254 ::ffff:169.254.169.254 64:ff9b::a9fe:a9fe fd00:ec2::254 100.100.100.200 168.63.129.16`) {
		ip := netip.MustParseAddr(address)
		if err := (&Guard{BlockPrivate: true}).check(ip); !errors.Is(err, ErrPrivate) {
			t.Errorf("%s was accepted", address)
		}
	}
	for _, address := range strings.Fields(`8.8.8.8 172.15.0.1 172.32.0.1 100.63.0.1 100.128.0.1 192.0.1.1
		2606:4700::1111 2a00:1450::1 ::ffff:8.8.8.8 64:ff9b::808:808`) {
		if err := (&Guard{BlockPrivate: true}).check(netip.MustParseAddr(address)); err != nil {
			t.Errorf("%s was refused", address)
		}
	}
}

func TestASecretNeedsTLSOutsideOfThePrivateNetwork(t *testing.T) {
	resolver := names(t, func(name string) []string {
		return map[string][]string{"models.lan": {"10.0.0.5"}, "models.example.com": {"8.8.8.8"}, "both.example.com": {"10.0.0.5", "8.8.8.8"}}[name]
	})
	open, closed := &Guard{resolver: resolver}, &Guard{resolver: resolver, BlockPrivate: true}
	for _, one := range []struct {
		address      string
		open, closed error
	}{
		{"https://models.example.com/v1", nil, nil},
		{"https://models.lan/v1", nil, ErrPrivate},
		{"http://models.lan/v1", nil, ErrPrivate},
		{"http://127.0.0.1:11434/v1", nil, ErrPrivate},
		{"http://models.example.com/v1", ErrInsecure, ErrInsecure},
		{"http://8.8.8.8/v1", ErrInsecure, ErrInsecure},
		{"http://nowhere.example.com/v1", ErrInsecure, ErrInsecure},
		{"http://169.254.169.254/v1", ErrPrivate, ErrPrivate},
	} {
		address, err := url.Parse(one.address)
		if err != nil {
			t.Fatal(err)
		}
		if err := open.CheckSecret(t.Context(), address); !errors.Is(err, one.open) {
			t.Errorf("%s: %v", one.address, err)
		}
		if err := closed.CheckSecret(t.Context(), address); !errors.Is(err, one.closed) {
			t.Errorf("%s, without private addresses: %v", one.address, err)
		}
	}

	// One public address is enough.
	if err := open.CheckSecret(t.Context(), &url.URL{Scheme: "http", Host: "both.example.com"}); !errors.Is(err, ErrInsecure) {
		t.Errorf("a name with both kinds of address: %v", err)
	}

	// The name may point somewhere else after the check.
	if _, err := ClientForSecrets(open, time.Second, MaxAnswer).Get("http://models.example.com/v1"); !errors.Is(err, ErrInsecure) {
		t.Errorf("sent to a public address without TLS: %v", err)
	}
}

func TestMetadataIsRefusedOnAPrivateNetworkToo(t *testing.T) {
	guard := &Guard{}
	for _, address := range []string{"169.254.169.254", "::ffff:169.254.169.254", "fd00:ec2::254", "169.254.170.2"} {
		if err := guard.check(netip.MustParseAddr(address)); !errors.Is(err, ErrPrivate) {
			t.Errorf("%s was accepted", address)
		}
	}
	for _, address := range []string{"10.0.0.5", "127.0.0.1", "fd12::1", "169.254.1.1"} {
		if err := guard.check(netip.MustParseAddr(address)); err != nil {
			t.Errorf("%s was refused", address)
		}
	}
}

func TestEveryWayToWriteThisMachine(t *testing.T) {
	port := listen(t)
	guard := &Guard{BlockPrivate: true, resolver: names(t, func(string) []string { return []string{"127.0.0.1"} })}
	for _, host := range []string{"127.0.0.1", "localhost", "db.example", "::ffff:127.0.0.1", "0.0.0.0", "::", ""} {
		if _, err := guard.DialContext(t.Context(), "tcp", net.JoinHostPort(host, port)); !errors.Is(err, ErrPrivate) {
			t.Errorf("%q gave %v", host, err)
		}
	}
	// Some systems read these as the same address, and others as a name.
	for _, host := range []string{"2130706433", "0x7f000001", "0177.0.0.1", "127.1"} {
		if _, err := guard.DialContext(t.Context(), "tcp", net.JoinHostPort(host, port)); err == nil {
			t.Errorf("%q was connected to", host)
		}
	}
	connection, err := (&Guard{}).DialContext(t.Context(), "tcp", net.JoinHostPort("127.0.0.1", port))
	if err != nil {
		t.Fatalf("a private network that is allowed was refused: %v", err)
	}
	connection.Close()
}

func TestASocketInTheFileSystemIsThisMachine(t *testing.T) {
	dir, err := os.MkdirTemp("", "md") // t.TempDir is too long for a socket
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "s")
	server, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()

	if _, err := (&Guard{BlockPrivate: true}).DialContext(t.Context(), "unix", path); !errors.Is(err, ErrPrivate) {
		t.Errorf("got %v", err)
	}
	connection, err := (&Guard{}).DialContext(t.Context(), "unix", path)
	if err != nil {
		t.Fatal(err)
	}
	connection.Close()
}

func TestANameThatChangesAfterTheCheck(t *testing.T) {
	var asked atomic.Int32
	guard := &Guard{BlockPrivate: true, resolver: names(t, func(string) []string {
		if asked.Add(1) == 1 {
			return []string{"8.8.8.8"}
		}

		return []string{"127.0.0.1"}
	})}
	if err := guard.CheckHost(t.Context(), "db.example"); err != nil {
		t.Fatalf("the first answer is public: %v", err)
	}
	if _, err := guard.DialContext(t.Context(), "tcp", "db.example:"+listen(t)); !errors.Is(err, ErrPrivate) {
		t.Errorf("got %v, want the second answer refused", err)
	}
	if asked.Load() != 2 {
		t.Errorf("the name was resolved %d times, want once to check and once to connect", asked.Load())
	}
}

func TestANameWithManyAddresses(t *testing.T) {
	resolver := names(t, func(name string) []string {
		return map[string][]string{
			"mixed.example":    {"8.8.8.8", "10.0.0.5"},
			"private.example":  {"10.0.0.5", "127.0.0.1"},
			"metadata.example": {"169.254.169.254", "127.0.0.1"},
		}[name]
	})
	port := listen(t)
	blocking := &Guard{BlockPrivate: true, resolver: resolver}
	if err := blocking.CheckHost(t.Context(), "mixed.example"); !errors.Is(err, ErrPrivate) {
		t.Errorf("a name with one private address: %v", err)
	}
	if err := blocking.CheckHost(t.Context(), "nowhere.example"); err != nil {
		t.Errorf("a name that does not exist: %v", err)
	}
	if _, err := blocking.DialContext(t.Context(), "tcp", "private.example:"+port); !errors.Is(err, ErrPrivate) {
		t.Errorf("only private addresses: %v", err)
	}

	connection, err := (&Guard{resolver: resolver}).DialContext(t.Context(), "tcp", "metadata.example:"+port)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	if host, _, _ := net.SplitHostPort(connection.RemoteAddr().String()); host != "127.0.0.1" {
		t.Errorf("connected to %s", host)
	}
}

func TestSources(t *testing.T) {
	file := filepath.Join(t.TempDir(), "own.sqlite")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	link := file + ".link"
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	guard := Guard{
		Own: []Source{
			{Engine: "mysql", Host: "db.internal", Database: "maddash"},
			{Engine: "sqlite", Database: file},
			{Engine: "sqlite", Database: "/nowhere/gone.sqlite"},
		},
		resolver: names(t, func(name string) []string {
			return map[string][]string{
				"db.internal":   {"10.1.2.3"},
				"alias.example": {"10.1.2.3"},
				"shop.example":  {"8.8.8.8"},
				"here.example":  {"127.0.0.1"},
			}[name]
		}),
	}
	const own, private = "Data source points at the internal mad-dash database.", "Data source resolves to a private or reserved network address."

	for _, c := range []struct {
		source  Source
		blocked string // with private networks refused
		open    string // with private networks allowed
	}{
		{Source{Engine: "mysql", Host: "db.internal", Database: "maddash"}, own, own},
		{Source{Engine: "mysql", Host: "DB.internal", Database: "MadDash "}, own, own},
		{Source{Engine: "mysql", Host: "alias.example", Database: "maddash"}, own, own},
		{Source{Engine: "mysql", Host: "127.0.0.1", Database: "maddash"}, own, own},
		{Source{Engine: "mysql", Host: "here.example", Database: "maddash"}, own, own},
		{Source{Engine: "pgsql", Host: "/var/run/postgresql", Database: "maddash"}, own, own},
		{Source{Engine: "mysql", Host: "", Database: "maddash"}, own, own},
		{Source{Engine: "mysql", Host: "shop.example", Database: "maddash"}, "", ""},
		{Source{Engine: "mysql", Host: "shop.example", Database: "shop"}, "", ""},
		{Source{Engine: "mysql", Host: "8.8.8.8", Database: "shop"}, "", ""},
		{Source{Engine: "mysql", Host: "db.internal", Database: "shop"}, private, ""},
		{Source{Engine: "mysql", Host: "10.0.0.5", Database: "shop"}, private, ""},
		{Source{Engine: "mysql", Host: "here.example", Database: "shop"}, private, ""},
		{Source{Engine: "mysql", Host: "shop.example", Database: "shop", Through: "192.168.10.20"}, private, ""},
		{Source{Engine: "mysql", Host: "10.0.0.5", Database: "shop", Through: "shop.example"}, "", ""},
		{Source{Engine: "clickhouse", Host: "169.254.169.254", Database: "shop"}, private, private},
		{Source{Engine: "bigquery", Database: "maddash"}, "", ""},
		{Source{Engine: "sqlite", Database: file}, own, own},
		{Source{Engine: "sqlite", Database: link}, own, own},
		{Source{Engine: "sqlite", Database: "/nowhere/../nowhere/gone.sqlite"}, own, own},
		{Source{Engine: "sqlite", Database: filepath.Join(t.TempDir(), "other.sqlite")}, "", ""},
	} {
		for blocked, want := range map[bool]string{true: c.blocked, false: c.open} {
			guard.BlockPrivate = blocked
			err := guard.CheckSource(t.Context(), c.source)
			refused, _ := errors.AsType[*failure.Error](err)
			switch {
			case want == "" && err != nil, want != "" && refused == nil:
				t.Errorf("%+v, blocked %v: got %v, want %q", c.source, blocked, err, want)
			case want != "" && (refused.Message != want || refused.Status != 422 || refused.Code != "datasource.invalid"):
				t.Errorf("%+v, blocked %v: got %+v, want %q", c.source, blocked, refused, want)
			}
		}
	}
}

func FuzzAnAddressIsTheSameInIPv6(f *testing.F) {
	for _, address := range []string{"127.0.0.1", "8.8.8.8", "169.254.169.254", "100.64.0.1"} {
		ip := netip.MustParseAddr(address).As4()
		f.Add(ip[0], ip[1], ip[2], ip[3])
	}
	f.Fuzz(func(t *testing.T, a, b, c, d byte) {
		ip := netip.AddrFrom4([4]byte{a, b, c, d})
		mapped := netip.AddrFrom16(ip.As16())
		inside := netip.MustParseAddr("64:ff9b::").As16()
		copy(inside[12:], ip.AsSlice())
		for _, blocked := range []bool{true, false} {
			guard := &Guard{BlockPrivate: blocked}
			for _, other := range []netip.Addr{mapped, netip.AddrFrom16(inside)} {
				if guard.check(ip) != guard.check(other) {
					t.Fatalf("%s and %s are the same address", ip, other)
				}
			}
			if blocked && guard.check(ip) == nil && (ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()) {
				t.Fatalf("%s was accepted", ip)
			}
		}
	})
}
