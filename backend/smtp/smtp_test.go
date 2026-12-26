package smtp

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"math/big"
	"net"
	"reflect"
	"strings"
	"testing"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/mail"
)

// server answers one conversation and returns what the client said.
func server(t *testing.T, authentication string, implicit, startTLS bool, refuse string) (Transport, <-chan string) {
	t.Helper()
	encryption, roots := certificate(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	said := make(chan string, 1)

	go func() {
		connection, err := listener.Accept()
		if err != nil {
			return
		}
		defer connection.Close()
		if implicit {
			connection = tls.Server(connection, encryption)
		}
		var log strings.Builder
		defer func() { said <- log.String() }()
		reader := bufio.NewReader(connection)
		answer := func(text string) { connection.Write([]byte(text + "\r\n")) }
		answer("220 ready")
		secure := implicit
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimSpace(line)
			log.WriteString(line + "\n")
			verb, _, _ := strings.Cut(strings.ToUpper(line), " ")
			switch {
			case refuse != "" && strings.HasPrefix(line, refuse):
				answer("550 no such user")
			case verb == "EHLO":
				answer("250-hello")
				if startTLS && !secure {
					answer("250-STARTTLS")
				}
				if authentication != "" {
					answer("250-AUTH " + authentication)
				}
				answer("250 SIZE 1000000")
			case verb == "STARTTLS":
				answer("220 go")
				connection = tls.Server(connection, encryption)
				reader, secure = bufio.NewReader(connection), true
				log.WriteString("(encrypted)\n")
			case line == "AUTH LOGIN":
				for _, question := range []string{"Username:", "Password:"} {
					answer("334 " + base64.StdEncoding.EncodeToString([]byte(question)))
					reply, _ := reader.ReadString('\n')
					plain, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(reply))
					log.WriteString(question + string(plain) + "\n")
				}
				answer("235 in")
			case verb == "AUTH":
				answer("235 in")
			case verb == "DATA":
				answer("354 send")
				for {
					line, err := reader.ReadString('\n')
					if err != nil || line == ".\r\n" {
						break
					}
					log.WriteString(line)
				}
				answer("250 queued")
			case verb == "QUIT":
				answer("221 bye")
				return
			default:
				answer("250 ok")
			}
		}
	}()

	address := listener.Addr().(*net.TCPAddr)

	return Transport{
		Host: "127.0.0.1", Port: address.Port, Domain: "analytics.example.com", Implicit: implicit,
		TLS: &tls.Config{RootCAs: roots, ServerName: "127.0.0.1"},
	}, said
}

func certificate(t *testing.T) (*tls.Config, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true,
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(parsed)

	return &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}, roots
}

var invitation = &mail.Email{
	ID:   "019b",
	From: mail.Addr("bi@example.com", "Análises"), To: []mail.Address{mail.Addr("ana@example.com")},
	BCC: []mail.Address{mail.Addr("audit@example.com")}, Subject: "Olá, você", Text: "Oi\n.\nfim", HTML: "<p>Oi</p>",
}

func TestAMessageArrives(t *testing.T) {
	for name, c := range map[string]struct {
		authentication     string
		implicit, startTLS bool
		want               []string
		not                string
	}{
		"open relay":        {want: []string{"EHLO analytics.example.com"}, not: "AUTH"},
		"encryption asked":  {startTLS: true, authentication: "PLAIN LOGIN", want: []string{"(encrypted)", "Username:me", "Password:sécret"}},
		"encrypted at once": {implicit: true, authentication: "PLAIN", want: []string{"AUTH PLAIN " + base64.StdEncoding.EncodeToString([]byte("\x00me\x00sécret"))}, not: "STARTTLS"},
		"plain relay":       {authentication: "LOGIN", want: []string{"Username:me", "Password:sécret"}},
	} {
		t.Run(name, func(t *testing.T) {
			transport, said := server(t, c.authentication, c.implicit, c.startTLS, "")
			if c.authentication != "" {
				transport.Username, transport.Password = "me", "sécret"
			}
			if err := transport.Send(t.Context(), invitation); err != nil {
				t.Fatal(err)
			}
			conversation := <-said
			for _, want := range append(c.want, "MAIL FROM:<bi@example.com>", "RCPT TO:<ana@example.com>", "RCPT TO:<audit@example.com>", "QUIT") {
				if !strings.Contains(conversation, want) {
					t.Errorf("the server did not hear %q:\n%s", want, conversation)
				}
			}
			if c.not != "" && strings.Contains(conversation, c.not) {
				t.Errorf("the server heard %s:\n%s", c.not, conversation)
			}
			_, content, _ := strings.Cut(conversation, "DATA\n")
			if strings.Contains(content, "audit@") {
				t.Error("the hidden recipient is in the message")
			}
		})
	}
}

func TestADeliveryThatFailsSaysSo(t *testing.T) {
	transport, _ := server(t, "", false, false, "RCPT TO:<ana@")
	if err := transport.Send(t.Context(), invitation); err == nil || !strings.Contains(err.Error(), "no such user") {
		t.Errorf("a refused recipient gave %v", err)
	}

	transport, _ = server(t, "", false, true, "")
	transport.TLS = nil
	if err := transport.Send(t.Context(), invitation); err == nil {
		t.Error("a certificate nobody signed was accepted")
	}

	transport, _ = server(t, "XOAUTH2", false, false, "")
	transport.Username = "me"
	if err := transport.Send(t.Context(), invitation); err == nil {
		t.Error("a sign-in that cannot happen was ignored")
	}

	transport, _ = server(t, "", false, false, "")
	transport.Port = 1
	if err := transport.Send(t.Context(), invitation); err == nil {
		t.Error("a server that is down was ignored")
	}
}

func TestTheServerComesFromTheVariablesPHPUses(t *testing.T) {
	for name, c := range map[string]struct {
		variables map[string]string
		want      Transport
	}{
		"example file": {
			map[string]string{"MAIL_SCHEME": "null", "MAIL_USERNAME": "null", "MAIL_PASSWORD": "null", "APP_URL": "http://localhost"},
			Transport{Host: "127.0.0.1", Port: 2525, Domain: "localhost"},
		},
		"provider": {
			map[string]string{"MAIL_HOST": "smtp.example.com", "MAIL_PORT": "587", "MAIL_USERNAME": "me", "MAIL_PASSWORD": "p", "APP_URL": "https://bi.example.com:8443/x"},
			Transport{Host: "smtp.example.com", Port: 587, Username: "me", Password: "p", Domain: "bi.example.com"},
		},
		"port that is always encrypted": {
			map[string]string{"MAIL_PORT": "465", "MAIL_EHLO_DOMAIN": "mx.example.com"},
			Transport{Host: "127.0.0.1", Port: 465, Domain: "mx.example.com", Implicit: true},
		},
		"address without its own encryption": {
			map[string]string{"MAIL_URL": "smtp://smtp.example.com:465"},
			Transport{Host: "smtp.example.com", Port: 465, Domain: "localhost", Implicit: true},
		},
		"address": {
			map[string]string{"MAIL_URL": "smtps://me%40x:p%2F@smtp.example.com:4650", "MAIL_HOST": "ignored"},
			Transport{Host: "smtp.example.com", Port: 4650, Username: "me@x", Password: "p/", Domain: "localhost", Implicit: true},
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := FromEnv(config.NewEnv(c.variables)); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got  %+v\nwant %+v", got, c.want)
			}
		})
	}
}
