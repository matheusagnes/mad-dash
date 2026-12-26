package transport

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// gateway is an SSH server that forwards connections and can drop its clients.
type gateway struct {
	SSH
	key     string // the private key it accepts
	mu      sync.Mutex
	clients []net.Conn
	entries int
}

func newGateway(t *testing.T) *gateway {
	t.Helper()
	_, host, _ := ed25519.GenerateKey(rand.Reader)
	signer, err := ssh.NewSignerFromKey(host)
	if err != nil {
		t.Fatal(err)
	}
	public, private, _ := ed25519.GenerateKey(rand.Reader)
	allowed, _ := ssh.NewPublicKey(public)
	block, err := ssh.MarshalPrivateKey(private, "")
	if err != nil {
		t.Fatal(err)
	}

	configuration := &ssh.ServerConfig{
		PasswordCallback: func(_ ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
			if string(password) != "gateway-password" {
				return nil, errors.New("no")
			}
			return nil, nil
		},
		PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if string(key.Marshal()) != string(allowed.Marshal()) {
				return nil, errors.New("no")
			}
			return nil, nil
		},
	}
	configuration.AddHostKey(signer)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })

	g := &gateway{
		SSH: SSH{Host: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port, User: "me", Password: "gateway-password"},
		key: string(pem.EncodeToMemory(block)),
	}
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			g.mu.Lock()
			g.clients = append(g.clients, connection)
			g.mu.Unlock()
			go g.serve(connection, configuration)
		}
	}()

	return g
}

func (g *gateway) serve(connection net.Conn, configuration *ssh.ServerConfig) {
	_, channels, requests, err := ssh.NewServerConn(connection, configuration)
	if err != nil {
		return
	}
	g.mu.Lock()
	g.entries++
	g.mu.Unlock()
	go ssh.DiscardRequests(requests)
	for asked := range channels {
		var target struct {
			Host   string
			Port   uint32
			Origin string
			From   uint32
		}
		ssh.Unmarshal(asked.ExtraData(), &target)
		forward, err := net.Dial("tcp", net.JoinHostPort(target.Host, strconv.Itoa(int(target.Port))))
		if err != nil {
			asked.Reject(ssh.ConnectionFailed, err.Error())
			continue
		}
		channel, requests, err := asked.Accept()
		if err != nil {
			forward.Close()
			continue
		}
		go ssh.DiscardRequests(requests)
		go func() { io.Copy(channel, forward); channel.Close() }()
		go func() { io.Copy(forward, channel); forward.Close() }()
	}
}

func (g *gateway) drop() {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, client := range g.clients {
		client.Close()
	}
	g.clients = nil
}

// fall makes the server go away, and waits until every tunnel knows it. The connections in it are
// closed then, and the drivers do not use them again.
func (g *gateway) fall(t *testing.T, pools *Pools) {
	t.Helper()
	pools.mu.Lock()
	defer pools.mu.Unlock()
	before := map[*pool]*ssh.Client{}
	for _, open := range pools.open {
		open.tunnel.mu.Lock()
		before[open] = open.tunnel.client
		open.tunnel.mu.Unlock()
	}
	g.drop()
	for open, gone := range before {
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
			open.tunnel.mu.Lock()
			client := open.tunnel.client
			open.tunnel.mu.Unlock()
			if client != gone { // MongoDB is watched all the time, so there may be another already
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("the tunnel does not know that it fell")
			}
		}
	}
}

func TestADatabaseBehindATunnel(t *testing.T) {
	for name, source := range servers(t) {
		if source.Engine == SQLite {
			continue
		}
		t.Run(name, func(t *testing.T) {
			g := newGateway(t)
			direct := []string{}
			settings := quick
			settings.Dial = func(ctx context.Context, network, address string) (net.Conn, error) {
				direct = append(direct, address)

				return (&net.Dialer{}).DialContext(ctx, network, address)
			}
			pools := open(t, settings)
			source.SSH, source.ReadOnly = &g.SSH, true

			var group sync.WaitGroup
			for range 9 {
				group.Go(func() {
					if _, err := pools.Run(t.Context(), source, one(source.Engine)); err != nil {
						t.Error(err)
					}
				})
			}
			group.Wait()
			if g.entries != 1 {
				t.Errorf("nine queries opened %d tunnels", g.entries)
			}

			g.fall(t, pools)
			run(t, pools, source, one(source.Engine))
			if g.entries != 2 {
				t.Errorf("after the tunnel fell there were %d entries", g.entries)
			}

			ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
			defer cancel()
			started := time.Now()
			if _, err := pools.Run(ctx, source, slow[source.Engine]); err == nil {
				t.Error("the slow query ended")
			}
			if took := time.Since(started); took > 3*time.Second {
				t.Errorf("giving up took %v", took)
			}
			for _, address := range direct {
				if address != net.JoinHostPort(g.Host, strconv.Itoa(g.Port)) {
					t.Errorf("%s was reached without the tunnel", address)
				}
			}
		})
	}
}

func TestWhoIsTheGateway(t *testing.T) {
	g := newGateway(t)
	enter := func(change func(*SSH)) (*tunnel, error) {
		server := g.SSH
		change(&server)
		tunnel := &tunnel{server: server, timeout: time.Second, dial: (&net.Dialer{}).DialContext}
		t.Cleanup(tunnel.close)
		_, _, err := tunnel.enter(t.Context())

		return tunnel, err
	}

	first, err := enter(func(*SSH) {})
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		change func(*SSH)
		want   string
	}{
		"key":               {func(s *SSH) { s.PrivateKey, s.Password = g.key, "" }, ""},
		"same server":       {func(s *SSH) { s.HostKey = first.fingerprint() }, ""},
		"another server":    {func(s *SSH) { s.HostKey = "SHA256:other" }, "identified itself as"},
		"wrong password":    {func(s *SSH) { s.Password = "nope" }, "unable to authenticate"},
		"a key that is not": {func(s *SSH) { s.PrivateKey = "nope" }, "private key"},
		"nothing there":     {func(s *SSH) { s.Port = 1 }, "refused"},
	} {
		_, err := enter(c.change)
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s gave %v", name, err)
		}
	}
}
