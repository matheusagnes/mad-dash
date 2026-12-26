package transport

import (
	"cmp"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/youmark/pkcs8"
)

// ServerError is what a database reached over HTTP answered instead of rows.
type ServerError struct {
	Engine  string
	Status  int
	Code    string // the name or number the database gives to it
	Message string
}

func (e *ServerError) Error() string {
	return fmt.Sprintf("%s (%s)", e.Message, cmp.Or(e.Code, fmt.Sprintf("HTTP %d", e.Status)))
}

// newClient goes only where the settings let it: no proxy of the environment, and no
// redirect, which would take the credentials along.
func newClient(settings Settings) *http.Client {
	return &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				limited, cancel := context.WithTimeout(ctx, settings.Connect)
				defer cancel()

				return settings.Dial(limited, network, address)
			},
			TLSClientConfig:     settings.certificates,
			TLSHandshakeTimeout: settings.Connect,
			ForceAttemptHTTP2:   true,
			MaxConnsPerHost:     settings.Open,
			MaxIdleConnsPerHost: settings.Open,
			IdleConnTimeout:     settings.Idle,
		},
	}
}

// send returns the whole answer, whatever its status is, unless it is much larger than what
// is written in it may be.
func send(client *http.Client, request *http.Request, answer int) (status int, header http.Header, body []byte, err error) {
	response, err := answered(client, request)
	if err != nil {
		return 0, nil, nil, err
	}
	defer response.Body.Close()
	most := int64(math.MaxInt64 - 1)
	if answer > 0 {
		most = 2*int64(answer) + 1<<20 // JSON takes more than its values
	}
	if body, err = io.ReadAll(io.LimitReader(response.Body, most+1)); int64(len(body)) > most {
		return 0, nil, nil, ErrTooLarge
	}

	return response.StatusCode, response.Header, body, err
}

// answered gives an answer to be read by the caller, who closes it.
func answered(client *http.Client, request *http.Request) (*http.Response, error) {
	// Every query is one that can be sent again if a connection that was waiting turns out
	// to be closed. The empty list says it to net/http only.
	request.Header["Idempotency-Key"] = nil
	response, err := client.Do(request)
	if err != nil {
		if address := (*url.Error)(nil); errors.As(err, &address) {
			// It repeats the address, and that has the values of the parameters.
			err = address.Err
		}
		if request.Context().Err() == nil {
			err = &ConnectError{err}
		}

		return nil, err
	}

	return response, nil
}

// bearer keeps a token until shortly before it ends.
type bearer struct {
	mint func(context.Context) (token string, lasts time.Duration, err error)

	mu    sync.Mutex
	token string
	until time.Time
}

func (b *bearer) get(ctx context.Context) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.token != "" && time.Now().Before(b.until) {
		return b.token, nil
	}
	token, lasts, err := b.mint(ctx)
	if err != nil {
		return "", err
	}
	b.token, b.until = token, time.Now().Add(lasts-time.Minute)

	return token, nil
}

// refuse drops a token the server did not take, unless someone already did.
func (b *bearer) refuse(token string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.token == token {
		b.token = ""
	}
}

// signToken makes a JWT with RS256.
func signToken(key *rsa.PrivateKey, header map[string]string, claims map[string]any) (string, error) {
	header["alg"], header["typ"] = "RS256", "JWT"
	parts := make([]string, 0, 3)
	for _, part := range []any{header, claims} {
		text, err := json.Marshal(part, json.Deterministic(true))
		if err != nil {
			return "", err
		}
		parts = append(parts, base64.RawURLEncoding.EncodeToString(text))
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, ".")))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}

	return strings.Join(append(parts, base64.RawURLEncoding.EncodeToString(signature)), "."), nil
}

func readKey(text, passphrase string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(text))
	if block == nil {
		return nil, errors.New("the private key is not a PEM file")
	}
	var key any
	var err error
	switch block.Type {
	case "PRIVATE KEY":
		key, err = x509.ParsePKCS8PrivateKey(block.Bytes)
	case "RSA PRIVATE KEY":
		key, err = x509.ParsePKCS1PrivateKey(block.Bytes)
	case "ENCRYPTED PRIVATE KEY":
		if passphrase == "" {
			return nil, errors.New("the private key needs its passphrase")
		}
		if key, err = pkcs8.ParsePKCS8PrivateKey(block.Bytes, []byte(passphrase)); err != nil {
			return nil, errors.New("the passphrase does not open the private key")
		}
	case "PUBLIC KEY":
		return nil, errors.New("this is the public key, and the private one is needed")
	default:
		return nil, fmt.Errorf("a %s is not a private key", strings.ToLower(block.Type))
	}
	if err != nil {
		return nil, fmt.Errorf("the private key cannot be read: %w", err)
	}
	if key, ok := key.(*rsa.PrivateKey); ok {
		return key, nil
	}

	return nil, errors.New("the private key is not RSA")
}
