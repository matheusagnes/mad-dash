package transport

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"
)

// issuer signs certificates for the tests.
type issuer struct {
	t           *testing.T
	certificate *x509.Certificate
	key         *ecdsa.PrivateKey
	pem         string
}

func authority(t *testing.T) *issuer {
	i := &issuer{t: t}
	i.pem, _, i.certificate, i.key = issue(t, nil, &x509.Certificate{
		Subject: pkix.Name{CommonName: "Authority"}, IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	})

	return i
}

func (i *issuer) sign(host string, until time.Time) (certificate, key string) {
	certificate, key, _, _ = issue(i.t, i, &x509.Certificate{
		Subject: pkix.Name{CommonName: "anybody"}, DNSNames: []string{host}, NotAfter: until,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
	})

	return certificate, key
}

func issue(t *testing.T, by *issuer, template *x509.Certificate) (string, string, *x509.Certificate, *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template.SerialNumber, template.NotBefore = big.NewInt(time.Now().UnixNano()), time.Now().Add(-48*time.Hour)
	if template.NotAfter.IsZero() {
		template.NotAfter = time.Now().Add(time.Hour)
	}
	parent, signs := template, key
	if by != nil {
		parent, signs = by.certificate, by.key
	}
	der, err := x509.CreateCertificate(rand.Reader, template, parent, &key.PublicKey, signs)
	if err != nil {
		t.Fatal(err)
	}
	secret, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	block := func(kind string, bytes []byte) string {
		return string(pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: bytes}))
	}

	return block("CERTIFICATE", der), block("PRIVATE KEY", secret), parsed, key
}

// entered is a server that only knows how to begin: once somebody gets as far as the
// password, it is always the wrong one. It tells whether that came encrypted.
func entered(t *testing.T, begin func(net.Conn, *tls.Config) (net.Conn, error), encryption *tls.Config) (host string, port int, encrypted func() bool) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	last := make(chan bool, 10)
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer connection.Close()
				if reached, err := begin(connection, encryption); err == nil {
					_, over := reached.(*tls.Conn)
					last <- over
				}
			}()
		}
	}()

	return "127.0.0.1", listener.Addr().(*net.TCPAddr).Port, func() bool {
		select {
		case over := <-last:
			return over
		case <-time.After(5 * time.Second):
			t.Fatal("nobody got as far as the password")

			return false
		}
	}
}

func beginPostgres(connection net.Conn, encryption *tls.Config) (net.Conn, error) {
	head := make([]byte, 8)
	if _, err := io.ReadFull(connection, head); err != nil {
		return nil, err
	}
	const askForTLS = 80877103
	if binary.BigEndian.Uint32(head[4:]) == askForTLS {
		if encryption == nil {
			_, err := connection.Write([]byte("N"))
			if err == nil {
				err = io.EOF // the client begins again
			}

			return nil, err
		}
		if _, err := connection.Write([]byte("S")); err != nil {
			return nil, err
		}
		connection = tls.Server(connection, encryption)
		if _, err := io.ReadFull(connection, head); err != nil {
			return nil, err
		}
	}
	if _, err := io.CopyN(io.Discard, connection, int64(binary.BigEndian.Uint32(head))-8); err != nil {
		return nil, err
	}
	fields := "SFATAL\x00C28P01\x00Mno\x00\x00"
	_, err := connection.Write(append(binary.BigEndian.AppendUint32([]byte("E"), uint32(len(fields)+4)), fields...))

	return connection, err
}

func beginMySQL(connection net.Conn, encryption *tls.Config) (net.Conn, error) {
	const (
		plain = 0x00080200 // protocol 4.1, and plugins
		can   = 0x00000800 // use TLS
	)
	capabilities := uint32(plain)
	if encryption != nil {
		capabilities |= can
	}
	hello := append([]byte{10}, "8.0.0\x00\x01\x00\x00\x00abcdefgh\x00"...)
	hello = binary.LittleEndian.AppendUint16(hello, uint16(capabilities))
	hello = append(hello, 45, 2, 0)
	hello = binary.LittleEndian.AppendUint16(hello, uint16(capabilities>>16))
	hello = append(hello, 21)
	hello = append(hello, make([]byte, 10)...)
	hello = append(hello, "ijklmnopqrst\x00mysql_native_password\x00"...)
	send := func(number byte, body []byte) error {
		_, err := connection.Write(append([]byte{byte(len(body)), byte(len(body) >> 8), 0, number}, body...))

		return err
	}
	receive := func() (body []byte, number byte, err error) {
		head := make([]byte, 4)
		if _, err := io.ReadFull(connection, head); err != nil {
			return nil, 0, err
		}
		body = make([]byte, int(head[0])|int(head[1])<<8)
		_, err = io.ReadFull(connection, body)

		return body, head[3], err
	}
	if err := send(0, hello); err != nil {
		return nil, err
	}
	body, number, err := receive()
	if err != nil {
		return nil, err
	}
	if binary.LittleEndian.Uint32(body)&can != 0 {
		connection = tls.Server(connection, encryption)
		if _, number, err = receive(); err != nil {
			return nil, err
		}
	}

	return connection, send(number+1, append([]byte{0xff, 0x15, 0x04}, "#28000no"...))
}

func TestHowAConnectionIsEncrypted(t *testing.T) {
	ours, another := authority(t), authority(t)
	tomorrow := time.Now().Add(24 * time.Hour)
	server := func(host string, until time.Time) *tls.Config {
		shown, err := tls.X509KeyPair(pair(ours.sign(host, until)))
		if err != nil {
			t.Fatal(err)
		}

		return &tls.Config{Certificates: []tls.Certificate{shown}}
	}
	named, renamed, expired := server("db.example", tomorrow), server("other.example", tomorrow), server("db.example", time.Now().Add(-time.Hour))
	strict := server("db.example", tomorrow)
	strict.ClientAuth, strict.ClientCAs = tls.RequireAndVerifyClientCert, x509.NewCertPool()
	strict.ClientCAs.AddCert(ours.certificate)
	certificate, key := ours.sign("client", tomorrow)

	for engine, begin := range map[string]func(net.Conn, *tls.Config) (net.Conn, error){Postgres: beginPostgres, MySQL: beginMySQL} {
		for name, c := range map[string]struct {
			server *tls.Config
			tls    TLS
			key    string
			want   Reason // AuthFailed is as far as anybody gets
			plain  bool
		}{
			"nothing chosen":                       {server: renamed, want: AuthFailed},
			"nothing chosen, and a plain server":   {want: AuthFailed, plain: true},
			"off":                                  {server: named, tls: TLS{Mode: Disable}, want: AuthFailed, plain: true},
			"always":                               {server: expired, tls: TLS{Mode: Require}, want: AuthFailed},
			"always, and a plain server":           {tls: TLS{Mode: Require}, want: TLSUnsupported},
			"the authority":                        {server: renamed, tls: TLS{Mode: VerifyCA, Authority: ours.pem}, want: AuthFailed},
			"another authority":                    {server: named, tls: TLS{Mode: VerifyCA, Authority: another.pem}, want: Untrusted},
			"the ones of the system":               {server: named, tls: TLS{Mode: VerifyCA}, want: Untrusted},
			"expired":                              {server: expired, tls: TLS{Mode: VerifyCA, Authority: ours.pem}, want: Untrusted},
			"the authority, and a plain server":    {tls: TLS{Mode: VerifyCA, Authority: ours.pem}, want: TLSUnsupported},
			"everything":                           {server: named, tls: TLS{Mode: VerifyFull, Authority: ours.pem}, want: AuthFailed},
			"everything, of another authority":     {server: named, tls: TLS{Mode: VerifyFull, Authority: another.pem}, want: Untrusted},
			"everything, for another host":         {server: renamed, tls: TLS{Mode: VerifyFull, Authority: ours.pem}, want: OtherHost},
			"everything, and a plain server":       {tls: TLS{Mode: VerifyFull, Authority: ours.pem}, want: TLSUnsupported},
			"a client that shows who it is":        {server: strict, tls: TLS{Mode: VerifyFull, Authority: ours.pem, Certificate: certificate}, key: key, want: AuthFailed},
			"a client that does not say who it is": {server: strict, tls: TLS{Mode: VerifyFull, Authority: ours.pem}, want: TLSFailed},
		} {
			t.Run(engine+", "+name, func(t *testing.T) {
				t.Parallel()
				host, port, encrypted := entered(t, begin, c.server)
				settings := quick
				settings.Dial = func(ctx context.Context, network, _ string) (net.Conn, error) {
					return (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort(host, strconv.Itoa(port)))
				}
				source := Source{Engine: engine, Host: "db.example", Username: "ana", Database: "shop", TLS: c.tls, Credentials: c.key}
				_, err := open(t, settings).Run(t.Context(), source, "SELECT 1")
				if engine == MySQL && c.want == TLSFailed {
					c.want = "" // the driver does not say what the server answered
				}
				if got := ReasonOf(err); got != c.want {
					t.Fatalf("%v is %q, want %q", err, got, c.want)
				}
				if c.want == AuthFailed && encrypted() == c.plain {
					t.Errorf("encrypted: %v", !c.plain)
				}
			})
		}
	}
}

func TestTheWordsOfACertificateAreNotTheOnesOfADatabase(t *testing.T) {
	err := &tls.CertificateVerificationError{Err: x509.CertificateInvalidError{Reason: x509.NotAuthorizedToSign}}
	if got := ReasonOf(&ConnectError{err}); got != Untrusted {
		t.Errorf("%v is %q", err, got)
	}
}

func pair(certificate, key string) ([]byte, []byte) { return []byte(certificate), []byte(key) }

func TestCertificatesThatCannotBeUsed(t *testing.T) {
	ours := authority(t)
	certificate, key := ours.sign("client", time.Now().Add(time.Hour))
	_, other := ours.sign("client", time.Now().Add(time.Hour))
	for want, source := range map[string]Source{
		"SSL mode":              {TLS: TLS{Mode: "verify"}},
		"not a certificate":     {TLS: TLS{Mode: VerifyCA, Authority: "ours"}},
		"needs its private key": {TLS: TLS{Certificate: certificate}},
		"not a pair":            {TLS: TLS{Certificate: certificate}, Credentials: other},
		"has a password":        {TLS: TLS{Certificate: certificate}, Credentials: strings.ReplaceAll(key, "PRIVATE", "ENCRYPTED PRIVATE")},
		"field of its own":      {TLS: TLS{Certificate: certificate + key}, Credentials: key},
		"a private key where":   {TLS: TLS{Mode: VerifyFull, Authority: key}},
	} {
		if _, err := source.Encryption(); err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "MII") {
			t.Errorf("got %v, want one about %q", err, want)
		}
	}
}
