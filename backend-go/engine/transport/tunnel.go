package transport

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// keepAlive finds out that a tunnel died, and keeps routers from forgetting it.
const keepAlive = 30 * time.Second

// tunnel is one SSH connection that carries every connection to a database.
type tunnel struct {
	server  SSH
	timeout time.Duration
	dial    DialFunc

	mu     sync.Mutex
	client *ssh.Client
	key    string
}

// Dial reaches address from the SSH server. The name is resolved there.
func (t *tunnel) Dial(ctx context.Context, network, address string) (net.Conn, error) {
	client, reused, err := t.enter(ctx)
	if err != nil {
		return nil, fmt.Errorf("ssh: %w", err)
	}
	connection, err := client.DialContext(ctx, network, address)
	if refused := (*ssh.OpenChannelError)(nil); err != nil && reused && !errors.As(err, &refused) && ctx.Err() == nil {
		t.forget(client)
		if client, _, err = t.enter(ctx); err != nil {
			return nil, fmt.Errorf("ssh: %w", err)
		}
		connection, err = client.DialContext(ctx, network, address)
	}
	if err != nil {
		return nil, fmt.Errorf("from the SSH server to %s: %w", address, err)
	}

	return &channel{Conn: connection}, nil
}

func (t *tunnel) enter(ctx context.Context) (client *ssh.Client, reused bool, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.client != nil {
		return t.client, true, nil
	}
	configuration, err := t.configuration()
	if err != nil {
		return nil, false, err
	}

	ctx, cancel := context.WithTimeout(ctx, t.timeout)
	defer cancel()
	address := net.JoinHostPort(t.server.Host, strconv.Itoa(cmp.Or(t.server.Port, 22)))
	connection, err := t.dial(ctx, "tcp", address)
	if err != nil {
		return nil, false, err
	}
	stop := context.AfterFunc(ctx, func() { connection.Close() })
	encrypted, channels, requests, err := ssh.NewClientConn(connection, address, configuration)
	if !stop() && err == nil {
		err = ctx.Err()
	}
	if err != nil {
		connection.Close()

		return nil, false, errors.Join(ctx.Err(), err)
	}
	t.client = ssh.NewClient(encrypted, channels, requests)
	go t.watch(t.client)

	return t.client, false, nil
}

func (t *tunnel) configuration() (*ssh.ClientConfig, error) {
	configuration := &ssh.ClientConfig{User: t.server.User, HostKeyCallback: t.check}
	if t.server.PrivateKey != "" {
		key, err := ssh.ParsePrivateKey([]byte(t.server.PrivateKey))
		if err != nil {
			return nil, fmt.Errorf("reading the private key: %w", err)
		}
		configuration.Auth = []ssh.AuthMethod{ssh.PublicKeys(key)}

		return configuration, nil
	}
	answer := func(_, _ string, questions []string, _ []bool) ([]string, error) {
		answers := make([]string, len(questions))
		for i := range answers {
			answers[i] = t.server.Password
		}

		return answers, nil
	}
	configuration.Auth = []ssh.AuthMethod{ssh.Password(t.server.Password), ssh.KeyboardInteractive(answer)}

	return configuration, nil
}

// check runs inside enter, which holds the lock.
func (t *tunnel) check(_ string, _ net.Addr, key ssh.PublicKey) error {
	t.key = ssh.FingerprintSHA256(key)
	if t.server.HostKey != "" && t.server.HostKey != t.key {
		return fmt.Errorf("the server identified itself as %s, and before it was %s", t.key, t.server.HostKey)
	}

	return nil
}

func (t *tunnel) fingerprint() string {
	t.mu.Lock()
	defer t.mu.Unlock()

	return t.key
}

func (t *tunnel) watch(client *ssh.Client) {
	ended := make(chan struct{})
	go func() {
		client.Wait()
		close(ended)
	}()
	ticker := time.NewTicker(keepAlive)
	defer ticker.Stop()
	defer t.forget(client)
	for {
		select {
		case <-ended:
			return
		case <-ticker.C:
			late := time.AfterFunc(keepAlive, func() { client.Close() })
			_, _, err := client.SendRequest("keepalive@openssh.com", true, nil)
			late.Stop()
			if err != nil {
				return
			}
		}
	}
}

func (t *tunnel) forget(client *ssh.Client) {
	client.Close()
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.client == client {
		t.client = nil
	}
}

func (t *tunnel) close() {
	t.mu.Lock()
	client := t.client
	t.mu.Unlock()
	if client != nil {
		t.forget(client)
	}
}

// channel closes itself at its deadline. SSH channels have none, and drivers set one in
// the past to interrupt a query: without this they would wait for the answer.
type channel struct {
	net.Conn
	mu    sync.Mutex
	timer *time.Timer
}

func (c *channel) SetDeadline(at time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
	if !at.IsZero() {
		c.timer = time.AfterFunc(time.Until(at), func() { c.Conn.Close() })
	}

	return nil
}

func (c *channel) SetReadDeadline(at time.Time) error  { return c.SetDeadline(at) }
func (c *channel) SetWriteDeadline(at time.Time) error { return c.SetDeadline(at) }

func (c *channel) Close() error {
	c.SetDeadline(time.Time{})

	return c.Conn.Close()
}
