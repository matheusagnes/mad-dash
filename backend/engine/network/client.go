package network

import (
	"errors"
	"io"
	"net/http"
	"time"
)

// MaxAnswer is how much of an answer is read.
const MaxAnswer = 1 << 20

// ErrTooLong is for an answer past the limit of the client.
var ErrTooLong = errors.New("the answer is too long")

// Client makes requests to the addresses the guard allows. It does not follow redirects,
// which could take a secret somewhere else, nor use the proxy of the machine, behind which
// the guard would not see where the connection ends.
func Client(guard *Guard, timeout time.Duration) *http.Client {
	return ClientFor(guard, timeout, MaxAnswer)
}

// ClientFor is a client with room for longer answers.
func ClientFor(guard *Guard, timeout time.Duration, most int64) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: limited{&http.Transport{
			DialContext: guard.DialContext, ForceAttemptHTTP2: true, TLSHandshakeTimeout: timeout, ResponseHeaderTimeout: timeout,
			MaxIdleConnsPerHost: 2, IdleConnTimeout: time.Minute, MaxResponseHeaderBytes: 64 << 10,
		}, most},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// Limit ends the answers that are too long.
func Limit(next http.RoundTripper, most int64) http.RoundTripper { return limited{next, most} }

// ClientForSecrets is ClientFor for requests with a key or a password in them: without https they
// only go to private addresses, wherever the name points to at that moment.
func ClientForSecrets(guard *Guard, timeout time.Duration, most int64) *http.Client {
	client := ClientFor(guard, timeout, most)
	client.Transport = byScheme{client.Transport, ClientFor(guard.withoutTLS(), timeout, most).Transport}

	return client
}

type byScheme struct{ https, http http.RoundTripper }

func (b byScheme) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme == "https" {
		return b.https.RoundTrip(r)
	}

	return b.http.RoundTrip(r)
}

type limited struct {
	next http.RoundTripper
	most int64
}

func (l limited) RoundTrip(r *http.Request) (*http.Response, error) {
	response, err := l.next.RoundTrip(r)
	if err == nil {
		response.Body = &capped{response.Body, l.most}
	}

	return response, err
}

type capped struct {
	io.ReadCloser
	left int64
}

func (c *capped) Read(p []byte) (int, error) {
	if c.left < 0 {
		return 0, ErrTooLong
	}
	// One byte more tells an answer that ends at the limit from one that goes on.
	n, err := c.ReadCloser.Read(p[:min(int64(len(p)), c.left+1)])
	if c.left -= int64(n); c.left < 0 {
		return n - 1, ErrTooLong
	}

	return n, err
}
