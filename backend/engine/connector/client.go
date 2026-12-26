package connector

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"app/engine/intake"
	"app/engine/network"
	"app/engine/ordered"
)

// Session is a way into a service for one connection.
type Session struct {
	// HTTP goes through the guard of the network, and does not follow redirects.
	HTTP *http.Client
	// Secrets is the same for a request with a credential, which only goes without encryption
	// inside the network of the installation.
	Secrets *http.Client
	// Guard is the network of both, for what does not go over HTTP.
	Guard *network.Guard
	// Fields are what the person typed, with the secrets.
	Fields map[string]string
	// Token is the one of OAuth.
	Token string
	// Prove signs a token with the secret of the app, which stays with who opened the session.
	Prove func(token string) string
	// App has the fields of the app that are not the client, such as a developer token.
	App map[string]string
	// Wait holds a request until the limits of the service let it go.
	Wait func(context.Context) error
	// Site is the address of the installation, for the services that want to know who asks.
	Site string
	// FileBytes and Limits are for the spreadsheets.
	FileBytes int64
	Limits    intake.Limits
	// Sleep is for the tests.
	Sleep func(context.Context, time.Duration) error
	// Bases replaces the addresses of the services, for the tests.
	Bases map[string]string
	// Renew gives another token when the service refuses the one there is.
	Renew func(context.Context) (string, error)
	// asks are what Lock keeps the session to.
	asks []Ask
	// roots are who signs the certificates of a server of files, in the tests.
	roots *x509.CertPool
}

// Call is a request. It has either a form, a JSON body or a file, or none.
type Call struct {
	Method string
	URL    string
	Query  url.Values
	Header http.Header
	Form   url.Values
	JSON   any
	Upload *Upload
	// Sign puts the credential in the request. It is not called for another host that a
	// redirect leads to.
	Sign func(*http.Request)
	// Judge is for a service whose errors do not follow the status. It gives nil when there is
	// none.
	Judge func(*Answer) error
	// Alone is for an answer that may come as a list with the page inside of it.
	Alone bool
	// File is for an address that the service made for one download. It takes no credential, so
	// that what the permission allows does not matter there.
	File bool
	// Once is for a request that may not be made twice when nobody knows whether the first one arrived.
	Once bool
	// Body is what goes as it is, in the place of a form or of JSON.
	Body []byte
}

// Upload is the body of a request that sends a file, or a part of one.
type Upload struct {
	Type string
	Size int64
	Open func() (io.ReadCloser, error)
}

type Answer struct {
	Status int
	Header http.Header
	Body   []byte
}

const (
	redirects = 5
	tries     = 3
	// patience is the longest wait that keeps a worker busy. Past that, the reading ends, and
	// goes on when the time comes.
	patience = 20 * time.Second
)

func (s *Session) sleep(ctx context.Context, d time.Duration) error {
	if s.Sleep != nil {
		return s.Sleep(ctx, d)
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// Pause waits, for who asks a service whether it finished with something.
func (s *Session) Pause(ctx context.Context, d time.Duration) error { return s.sleep(ctx, d) }

// Do asks, and asks again when the service is busy or out. A request that only reads may be made
// twice, and one that writes says when it may not.
func (s *Session) Do(ctx context.Context, call *Call) (*Answer, error) {
	renewed := false
	for try := 1; ; try++ {
		if s.Wait != nil {
			if err := s.Wait(ctx); err != nil {
				return nil, err
			}
		}
		answer, err := s.once(ctx, call)
		if err == nil {
			err = call.judge(answer)
		}
		if err == nil {
			return answer, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		failure, ok := errors.AsType[*Failure](err)
		if !ok {
			return nil, err
		}
		if failure.Code == Unauthorized && s.Renew != nil && !renewed {
			// It may have ended before its time.
			token, err := s.Renew(ctx)
			if err != nil {
				return nil, err
			}
			s.Token, renewed = token, true

			continue
		}
		wait := failure.After
		if wait == 0 {
			wait = time.Duration(1<<(2*try-2)) * time.Second
		}
		if !failure.Passing() || try >= tries || wait > patience || call.Once && failure.Code == Unavailable {
			return nil, err
		}
		if err := s.sleep(ctx, wait); err != nil {
			return nil, err
		}
	}
}

// Once is for a request that changes something at the service. Nobody knows what became of one whose
// answer was lost, so it is never asked again here. A token that is over is another matter: the
// service did nothing, and said so.
func (s *Session) Once(ctx context.Context, call *Call) (*Answer, error) {
	for renewed := false; ; renewed = true {
		if s.Wait != nil {
			if err := s.Wait(ctx); err != nil {
				return nil, err
			}
		}
		answer, err := s.once(ctx, call)
		if err == nil {
			err = call.judge(answer)
		}
		if !Is(err, Unauthorized) || s.Renew == nil || renewed {
			return answer, err
		}
		if s.Token, err = s.Renew(ctx); err != nil {
			return nil, err
		}
	}
}

// Bring writes a file of the service somewhere, without all of it in memory.
func (s *Session) Bring(ctx context.Context, call *Call, to io.Writer) error {
	if s.Wait != nil {
		if err := s.Wait(ctx); err != nil {
			return err
		}
	}
	response, err := s.open(ctx, call)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode >= 300 {
		return call.judge(&Answer{Status: response.StatusCode, Header: response.Header})
	}
	if _, err := io.Copy(to, response.Body); err != nil {
		return unreachable(ctx, err)
	}

	return nil
}

func (s *Session) once(ctx context.Context, call *Call) (*Answer, error) {
	response, err := s.open(ctx, call)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, unreachable(ctx, err)
	}

	return &Answer{response.StatusCode, response.Header, body}, nil
}

// open follows the redirects, each one through the guard.
func (s *Session) open(ctx context.Context, call *Call) (*http.Response, error) {
	address, err := url.Parse(call.URL)
	if err != nil || address.Host == "" || address.Scheme != "https" && address.Scheme != "http" || address.User != nil {
		return nil, fail(Refused, "address")
	}
	if len(call.Query) > 0 {
		query := address.Query()
		for name, values := range call.Query {
			query[name] = values
		}
		address.RawQuery = query.Encode()
	}
	home := address.Host
	for hop := 0; ; hop++ {
		request, err := call.request(ctx, address)
		if err != nil {
			return nil, err
		}
		// A header may turn one method into another.
		free := call.File && call.Sign == nil && request.Method == http.MethodGet
		if !free && !s.allows(request.Method, address) || s.asks != nil && request.Header.Get("X-Http-Method-Override") != "" {
			return nil, fail(Refused, "writes")
		}
		client := s.HTTP
		if address.Host == home && call.Sign != nil {
			client = s.Secrets
			call.Sign(request)
		}
		response, err := client.Do(request)
		if err != nil {
			return nil, unreachable(ctx, err)
		}
		location := response.Header.Get("Location")
		if response.StatusCode < 300 || response.StatusCode > 399 || location == "" {
			return response, nil
		}
		response.Body.Close()
		to, err := address.Parse(location)
		if err != nil || to.User != nil || to.Scheme != "https" && to.Scheme != address.Scheme || hop == redirects || request.Method != http.MethodGet {
			return nil, fail(Refused, "redirect")
		}
		address = to
	}
}

func (c *Call) request(ctx context.Context, address *url.URL) (*http.Request, error) {
	var body io.Reader
	method, kind := c.Method, ""
	switch {
	case c.Body != nil:
		body, kind = bytes.NewReader(c.Body), "application/octet-stream"
	case c.Form != nil:
		body, kind = strings.NewReader(c.Form.Encode()), "application/x-www-form-urlencoded"
	case c.JSON != nil:
		written, err := json.Marshal(c.JSON, json.Deterministic(true))
		if err != nil {
			return nil, err
		}
		body, kind = bytes.NewReader(written), "application/json"
	case c.Upload != nil:
		file, err := c.Upload.Open()
		if err != nil {
			return nil, err
		}
		body, kind = file, c.Upload.Type
	}
	if method == "" {
		method = http.MethodGet
		if body != nil {
			method = http.MethodPost
		}
	}
	request, err := http.NewRequestWithContext(ctx, method, address.String(), body)
	if err != nil {
		return nil, fail(Refused, "address")
	}
	if c.Upload != nil {
		request.ContentLength = c.Upload.Size
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "mad-dash")
	if kind != "" {
		request.Header.Set("Content-Type", kind)
	}
	for name, values := range c.Header {
		request.Header[http.CanonicalHeaderKey(name)] = values
	}

	return request, nil
}

// unreachable leaves out the words of the error, which have the whole address.
func unreachable(ctx context.Context, err error) error {
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, network.ErrPrivate):
		return fail(Refused, "private")
	case errors.Is(err, network.ErrInsecure):
		return fail(Refused, "insecure")
	case errors.Is(err, network.ErrTooLong):
		return fail(TooLarge, "")
	case errors.Is(err, os.ErrDeadlineExceeded) || errors.Is(err, context.DeadlineExceeded):
		return fail(Unavailable, "timeout")
	}

	return fail(Unavailable, "")
}

func (c *Call) judge(answer *Answer) error {
	if c.Judge != nil {
		return c.Judge(answer)
	}

	return judge(answer)
}

// judge tells what a status means, with the code that the service gives, if any.
func judge(answer *Answer) error {
	if answer.Status < 300 {
		return nil
	}
	failure := &Failure{Status: answer.Status, Reason: reasonOf(answer.Body)}
	switch {
	case answer.Status == http.StatusUnauthorized:
		failure.Code = Unauthorized
	case answer.Status == http.StatusTooManyRequests:
		failure.Code, failure.After = Limited, waitOf(answer.Header)
	case answer.Status == http.StatusForbidden && slowDown[failure.Reason]:
		failure.Code, failure.After = Limited, waitOf(answer.Header)
	case answer.Status == http.StatusForbidden || answer.Status == http.StatusPaymentRequired:
		failure.Code = Forbidden
	case answer.Status == http.StatusNotFound || answer.Status == http.StatusGone:
		failure.Code = Missing
	case answer.Status >= 500 || answer.Status == http.StatusRequestTimeout:
		failure.Code, failure.After = Unavailable, waitOf(answer.Header)
	default:
		failure.Code = Rejected
	}

	return failure
}

// slowDown are what services say with a 403 when there were too many requests.
var slowDown = map[string]bool{
	"RESOURCE_EXHAUSTED": true, "rateLimitExceeded": true, "userRateLimitExceeded": true, "quotaExceeded": true, "dailyLimitExceeded": true,
}

// reasonOf looks where most services put the code of an error.
func reasonOf(body []byte) string {
	decoded, err := ordered.Decode(body)
	if err != nil {
		return ""
	}
	for _, path := range []string{
		"error.errors.0.reason", "error.status", "error.code", "error.type", "errors.0.code", "error_code", "error", "code", "type",
	} {
		if found := reason(At(decoded, path)); found != "" {
			return found
		}
	}

	return ""
}

// waitOf is how long the service asks to wait, in the ways that they have to say it.
func waitOf(header http.Header) time.Duration {
	for _, name := range []string{"Retry-After", "RateLimit-Reset", "X-RateLimit-Reset"} {
		if text := header.Get(name); text != "" {
			if wait := after(text); wait <= time.Hour {
				return wait
			}
			// It is the moment, and not how long it takes.
			if at, ok := momentOf(text, time.UTC); ok {
				return max(0, time.Until(at))
			}
		}
	}

	return 0
}

// after reads a Retry-After, in seconds or as a date.
func after(header string) time.Duration {
	if seconds, err := strconv.ParseFloat(strings.TrimSpace(header), 64); err == nil && seconds >= 0 && seconds < 1e7 {
		return time.Duration(seconds * float64(time.Second))
	}
	if at, err := http.ParseTime(header); err == nil {
		return max(0, time.Until(at))
	}

	return 0
}

// Ask gives the JSON of the answer. The integers stay whole.
func (s *Session) Ask(ctx context.Context, call *Call) (any, error) {
	decoded, _, err := s.ask(ctx, call)

	return decoded, err
}

func (s *Session) ask(ctx context.Context, call *Call) (any, *Answer, error) {
	answer, err := s.Do(ctx, call)
	if err != nil {
		return nil, nil, err
	}
	if len(bytes.TrimSpace(answer.Body)) == 0 {
		return nil, answer, nil
	}
	decoded, err := ordered.Decode(answer.Body)
	if err != nil {
		return nil, nil, fail(Unexpected, "json")
	}
	if list, ok := decoded.([]any); ok && call.Alone && len(list) == 1 {
		decoded = list[0]
	}

	return decoded, answer, nil
}

// accepted are the names that a service still takes, each one tried alone. When it takes none,
// the names are not what is wrong.
func accepted(names []string, try func(name string) error, isRefusal func(error) bool) ([]string, error) {
	var taken []string
	var refusal error
	for _, name := range names {
		switch err := try(name); {
		case err == nil:
			taken = append(taken, name)
		case isRefusal(err):
			refusal = err
		default:
			return nil, err
		}
	}
	if len(taken) == 0 {
		return nil, refusal
	}

	return taken, nil
}

// Base is where a service is.
func (s *Session) Base(address string) string {
	if to, ok := s.Bases[address]; ok {
		return to
	}

	return address
}

// Bearer signs with the token.
func (s *Session) Bearer(r *http.Request) { r.Header.Set("Authorization", "Bearer "+s.Token) }

// bearer signs with a token that the person made at the service.
func bearer(token string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }
}
