package notify

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/json/v2"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/textproto"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"go.laravel.com/mail"

	"app/engine/network"
)

// Sender delivers messages. One is enough for the whole server.
type Sender struct {
	settings Settings
	client   *http.Client
}

func NewSender(guard *network.Guard, settings Settings) *Sender {
	return &Sender{settings, &http.Client{
		Timeout: settings.Timeout,
		Transport: &http.Transport{
			// Without a proxy: it would be the one to connect, and the guard would only
			// see the address of the proxy.
			DialContext:            guard.DialContext,
			TLSHandshakeTimeout:    settings.Timeout,
			MaxResponseHeaderBytes: 64 << 10,
			MaxIdleConnsPerHost:    1,
			IdleConnTimeout:        30 * time.Second,
		},
		// A redirect is an answer that is not 2xx: what somebody saved is where it goes.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Through gives a sender whose requests to Slack and to webhooks go another way, such as
// one that a test watches.
func (s *Sender) Through(way func(http.RoundTripper) http.RoundTripper) *Sender {
	client := *s.client
	client.Transport = way(client.Transport)

	return &Sender{s.settings, &client}
}

// Result is what became of a message in a channel. Error can be shown and stored: it has
// no address, and nothing that the other side wrote.
type Result struct {
	Channel  string  `json:"channel"`
	OK       bool    `json:"ok"`
	Skipped  bool    `json:"skipped"`
	Attempts int     `json:"attempts"`
	Error    *string `json:"error"`
}

// failure is an attempt that did not work.
type failure struct {
	text  string
	retry bool
}

// Send tries a few times. The language is the one of the context.
func (s *Sender) Send(ctx context.Context, channel Channel, m Message) Result {
	if !channel.Enabled {
		return Result{Channel: channel.ULID, Skipped: true, Error: new("Channel is disabled.")}
	}

	return s.send(ctx, channel, m, s.settings.Attempts)
}

// Check tries once, for who is waiting to see whether the channel works, on or off.
func (s *Sender) Check(ctx context.Context, channel Channel, m Message) Result {
	return s.send(ctx, channel, m, 1)
}

func (s *Sender) send(ctx context.Context, channel Channel, m Message, attempts int) Result {
	try := s.attempt(ctx, channel, m)
	result := Result{Channel: channel.ULID}
	for wait := s.settings.Backoff; ; wait *= 2 {
		result.Attempts++
		failed := try()
		if failed == nil {
			result.OK = true

			return result
		}
		result.Error = &failed.text
		if !failed.retry || result.Attempts >= attempts || !sleep(ctx, wait) {
			break
		}
	}
	slog.WarnContext(ctx, "a message was not delivered", "channel", channel, "attempts", result.Attempts, "error", *result.Error)

	return result
}

func sleep(ctx context.Context, wait time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(wait):
		return true
	}
}

// attempt gives what is done each time. What it keeps from one to the next is who has
// already received an email, and the id a webhook uses to know a message that came twice.
func (s *Sender) attempt(ctx context.Context, channel Channel, m Message) func() *failure {
	w := write(ctx)
	switch channel.Type {
	case Email:
		return emails(ctx, channel.Config.Recipients, w.email(m))
	case Slack:
		body, err := json.Marshal(w.slack(m), anyText)
		withCharts := slices.ContainsFunc(m.Tables, func(t Table) bool { return t.Chart != nil && t.Chart.URL != "" })

		return func() *failure {
			if err != nil {
				return &failure{"The message could not be written.", false}
			}
			failed := s.post(ctx, channel, body, http.Header{})
			if failed == nil || failed.retry || !withCharts {
				return failed
			}
			// Slack refuses all of it when it cannot read one picture, as the ones of an
			// installation that only answers inside of a company.
			withCharts, m.Tables = false, slices.Clone(m.Tables)
			for i := range m.Tables {
				m.Tables[i].Chart = nil
			}
			if body, err = json.Marshal(w.slack(m), anyText); err != nil {
				return &failure{"The message could not be written.", false}
			}

			return s.post(ctx, channel, body, http.Header{})
		}
	case Webhook:
		id := strings.ToLower(rand.Text())

		return func() *failure {
			now := time.Now()
			body, err := w.webhook(channel, m, id, now)
			if err != nil {
				return &failure{"The message could not be written.", false}
			}

			return s.post(ctx, channel, body, webhookHeaders(m.Kind, body, channel.Config.Secret, id, now))
		}
	}

	return func() *failure { return &failure{"Unsupported channel type.", false} }
}

func emails(ctx context.Context, recipients []string, email mail.Mailable) func() *failure {
	pending, refused, refusal := recipients, 0, ""

	return func() *failure {
		if len(recipients) == 0 {
			return &failure{"This email channel has no recipients.", false}
		}
		var again []string
		reason := ""
		for _, recipient := range pending {
			err := mail.To(mail.Addr(recipient)).Send(ctx, email)
			if err == nil {
				continue
			}
			answer, isAnswer := errors.AsType[*textproto.Error](err)
			permanent := isAnswer && answer.Code >= 500
			if isAnswer {
				reason = "SMTP " + strconv.Itoa(answer.Code)
			} else {
				reason = cmp.Or(reason, explain(err))
			}
			if permanent {
				refused++
				refusal = reason
			} else {
				again = append(again, recipient)
			}
		}
		pending = again
		if missing := refused + len(pending); missing > 0 {
			return &failure{strconv.Itoa(missing) + " of " + strconv.Itoa(len(recipients)) + " recipients not served: " + cmp.Or(refusal, reason), len(pending) > 0}
		}

		return nil
	}
}

// code is how Slack says what is wrong, such as no_service.
var code = regexp.MustCompile(`^[a-z_]{1,64}$`)

func (s *Sender) post(ctx context.Context, channel Channel, body []byte, header http.Header) *failure {
	_, failed := s.call(ctx, channel.Config.URL, body, header, channel.Type == Slack)

	return failed
}

// Post sends a signed body once. It gives the status of the answer, or 0 without one, and what
// went wrong, or "", which can be shown and stored.
func (s *Sender) Post(ctx context.Context, address string, body []byte, header http.Header) (int, string) {
	status, failed := s.call(ctx, address, body, header, false)
	if failed != nil {
		return status, failed.text
	}

	return status, ""
}

func (s *Sender) call(ctx context.Context, address string, body []byte, header http.Header, isSlack bool) (int, *failure) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil || request.URL.Host == "" {
		return 0, &failure{"This channel has no valid address.", false}
	}
	request.Header = header
	request.Header.Set("Content-Type", "application/json")
	response, err := s.client.Do(request)
	if err != nil {
		return 0, &failure{explain(err), !errors.Is(err, network.ErrPrivate)}
	}
	defer response.Body.Close()
	if response.StatusCode >= 200 && response.StatusCode < 300 {
		return response.StatusCode, nil
	}
	text := "HTTP " + strconv.Itoa(response.StatusCode)
	// What a webhook answers is not repeated: it could be a page of an internal server.
	if isSlack {
		answer, _ := io.ReadAll(io.LimitReader(response.Body, 65))
		if word := strings.TrimSpace(string(answer)); code.MatchString(word) {
			text += ": " + word
		}
	}

	return response.StatusCode, &failure{text, response.StatusCode == http.StatusTooManyRequests || response.StatusCode >= 500}
}

// explain says why nothing answered, without the text of the error: it has the address,
// that is a secret.
func explain(err error) string {
	timeout, isTimeout := errors.AsType[net.Error](err)
	_, isName := errors.AsType[*net.DNSError](err)
	_, isCertificate := errors.AsType[*tls.CertificateVerificationError](err)
	_, isTLS := errors.AsType[tls.RecordHeaderError](err)
	switch {
	case errors.Is(err, network.ErrPrivate):
		return "The address is private or reserved."
	case isTimeout && timeout.Timeout() || errors.Is(err, context.DeadlineExceeded):
		return "The server did not answer in time."
	case isName:
		return "The host was not found."
	case isCertificate || isTLS:
		return "The connection could not be made secure."
	case errors.Is(err, syscall.ECONNREFUSED):
		return "The server refused the connection."
	}

	return "The connection failed."
}
