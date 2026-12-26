// Package smtp sends mail through an SMTP server, which the framework does not do.
package smtp

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/smtp"
	"net/url"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/mail"
)

// timeout covers a whole delivery, attachments included.
const timeout = time.Minute

// ErrNotEncrypted is of a server that offers no encryption to who requires it.
var ErrNotEncrypted = errors.New("the server offers no encryption")

// ErrNoSignIn is of one that does not take a password, or only in ways that are not known here.
var ErrNoSignIn = errors.New("the server offers no way to sign in that is known here")

// Transport is the server of the MAIL_* variables.
type Transport struct {
	Host     string
	Port     int
	Username string
	Password string
	// Domain is how this server introduces itself.
	Domain string
	// Implicit starts the connection encrypted, instead of asking for it later.
	Implicit bool
	// Encrypted refuses a server that does not encrypt. Without it, one that offers nothing is
	// spoken to in the clear, as the relay of the installation may be.
	Encrypted bool
	// Dial is for a server that a person typed. Nil connects anywhere.
	Dial func(ctx context.Context, network, address string) (net.Conn, error)
	// TLS is for tests. Nil checks the server's certificate against its host.
	TLS *tls.Config
}

// FromEnv reads the MAIL_* variables.
func FromEnv(env *config.Env) Transport {
	t := Transport{
		Host:     env.String("MAIL_HOST", "127.0.0.1"),
		Port:     env.Int("MAIL_PORT", 2525),
		Username: env.String("MAIL_USERNAME"),
		Password: env.String("MAIL_PASSWORD"),
		Domain:   env.String("MAIL_EHLO_DOMAIN"),
	}
	scheme := env.String("MAIL_SCHEME")
	if address, err := url.Parse(env.String("MAIL_URL")); err == nil && address.Host != "" {
		scheme, t.Host = address.Scheme, address.Hostname()
		if port, err := strconv.Atoi(address.Port()); err == nil {
			t.Port = port
		}
		if address.User != nil {
			t.Username = address.User.Username()
			t.Password, _ = address.User.Password()
		}
	}
	t.Implicit = scheme == "smtps" || t.Port == 465
	if t.Domain == "" {
		t.Domain = "localhost"
		if app, err := url.Parse(env.String("APP_URL")); err == nil && app.Hostname() != "" {
			t.Domain = app.Hostname()
		}
	}

	return t
}

func (t Transport) Send(ctx context.Context, email *mail.Email) error {
	message, err := email.MIME(ctx)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	if err := t.deliver(ctx, email, message); err != nil {
		return fmt.Errorf("smtp: %s:%d: %w", t.Host, t.Port, err)
	}

	return nil
}

func (t Transport) deliver(ctx context.Context, email *mail.Email, message []byte) error {
	dial := t.Dial
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	connection, err := dial(ctx, "tcp", net.JoinHostPort(t.Host, strconv.Itoa(t.Port)))
	if err != nil {
		return err
	}
	defer connection.Close()
	stop := context.AfterFunc(ctx, func() { connection.Close() })
	defer stop()

	encryption := t.TLS
	if encryption == nil {
		encryption = &tls.Config{ServerName: t.Host}
	}
	if t.Implicit {
		connection = tls.Client(connection, encryption)
	}
	client, err := smtp.NewClient(connection, t.Host)
	if err != nil {
		return err
	}
	defer client.Close()
	if err := client.Hello(t.Domain); err != nil {
		return err
	}
	if !t.Implicit {
		if offered, _ := client.Extension("STARTTLS"); offered {
			if err := client.StartTLS(encryption); err != nil {
				return err
			}
		} else if t.Encrypted {
			return ErrNotEncrypted
		}
	}
	if t.Username != "" {
		if err := t.authenticate(client); err != nil {
			return err
		}
	}

	if err := client.Mail(email.From.Email); err != nil {
		return err
	}
	for _, group := range [][]mail.Address{email.To, email.CC, email.BCC} {
		for _, recipient := range group {
			if err := client.Rcpt(recipient.Email); err != nil {
				return err
			}
		}
	}
	body, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := body.Write(message); err != nil {
		return err
	}
	if err := body.Close(); err != nil {
		return err
	}

	// The message was accepted: failing now would send it again.
	_ = client.Quit()

	return nil
}

func (t Transport) authenticate(client *smtp.Client) error {
	_, methods := client.Extension("AUTH")
	for _, method := range []string{"CRAM-MD5", "LOGIN", "PLAIN"} {
		if !strings.Contains(" "+strings.ToUpper(methods)+" ", " "+method+" ") {
			continue
		}
		if method == "CRAM-MD5" {
			return client.Auth(smtp.CRAMMD5Auth(t.Username, t.Password))
		}

		return client.Auth(&credentials{method: method, username: t.Username, password: t.Password})
	}

	return ErrNoSignIn
}

// credentials signs in with LOGIN, which the standard library lacks, or with PLAIN,
// which it refuses on a connection that is not encrypted. Relays inside a private
// network work that way today.
type credentials struct{ method, username, password string }

func (c *credentials) Start(*smtp.ServerInfo) (string, []byte, error) {
	if c.method == "PLAIN" {
		return c.method, []byte("\x00" + c.username + "\x00" + c.password), nil
	}

	return c.method, nil, nil
}

func (c *credentials) Next(question []byte, more bool) ([]byte, error) {
	switch asked := strings.ToLower(string(question)); {
	case !more:
		return nil, nil
	case strings.HasPrefix(asked, "user"):
		return []byte(c.username), nil
	case strings.HasPrefix(asked, "pass"):
		return []byte(c.password), nil
	default:
		return nil, fmt.Errorf("the server asked %q while signing in", question)
	}
}
