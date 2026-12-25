package contract

import (
	"bytes"
	"encoding/json/v2"
	"io"
	"net/http"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"app/deliveries"
	"app/notify"
	"app/services"
	"app/tests"
)

// sealChannels encrypts the settings of the stored channels again. PHP did it with a key
// that was not kept, so what they were comes from the answer and from what was asked of
// others.
func (c *recorded) sealChannels(t *testing.T) {
	t.Helper()
	var before struct {
		Channels []struct {
			ULID   string `json:"ulid"`
			Type   string `json:"type"`
			Config string `json:"config"`
		} `json:"notification_channels"`
	}
	if json.Unmarshal(c.Before, &before) != nil || len(before.Channels) == 0 {
		return
	}
	type channel struct {
		ULID       string   `json:"ulid"`
		Summary    string   `json:"summary"`
		HasSecret  bool     `json:"hasSecret"`
		Recipients []string `json:"recipients"`
	}
	var shown []channel
	if c.Response.Body != nil {
		var many struct {
			Data []channel `json:"data"`
		}
		var one struct {
			Data struct {
				channel
				Channel channel `json:"channel"`
			} `json:"data"`
		}
		if json.Unmarshal([]byte(c.Response.Body.Value), &many) == nil {
			shown = many.Data
		} else if json.Unmarshal([]byte(c.Response.Body.Value), &one) == nil {
			shown = []channel{one.Data.channel, one.Data.Channel}
		}
	}

	key := tests.New(t, nil).Context()
	for _, stored := range before.Channels {
		config := notify.Config{Recipients: []string{"somebody@example.com"}}
		if stored.Type != string(notify.Email) {
			config = notify.Config{URL: "https://hooks.slack.com/services/T000/B000/abcdefghijklmnop"}
		}
		for _, known := range shown {
			switch {
			case known.ULID != stored.ULID:
			case stored.Type == string(notify.Email):
				config.Recipients = known.Recipients
			default:
				config.URL = "https://" + known.Summary + "/services/T000/B000/abcdefghijklmnop"
				if known.HasSecret {
					config.Secret = "the secret of the recording"
				}
			}
		}
		sealed, err := deliveries.SealConfig(key, config)
		if err != nil {
			t.Fatal(err)
		}
		c.Before = bytes.ReplaceAll(c.Before, []byte(stored.Config), []byte(sealed))
		c.Changes = bytes.ReplaceAll(c.Changes, []byte(stored.Config), []byte(sealed))
	}
}

// answerOutside gives the answers that others gave to PHP, and refuses any other request.
func (c *recorded) answerOutside(t *testing.T, client *laraveltest.Client) {
	in := services.From(client.Context())
	in.Sender = in.Sender.Through(func(http.RoundTripper) http.RoundTripper {
		return outside(func(r *http.Request) (*http.Response, error) { return c.outside(t, r) })
	})
}

func (c *recorded) outside(t *testing.T, r *http.Request) (*http.Response, error) {
	if len(c.Outgoing) == 0 || c.Outgoing[0].Method != r.Method || c.Outgoing[0].URL != r.URL.String() {
		t.Errorf("PHP did not ask for %s %s", r.Method, r.URL)

		return nil, http.ErrServerClosed
	}
	answer := c.Outgoing[0].Response
	c.Outgoing = c.Outgoing[1:]
	text := ""
	if answer.Body != nil {
		text = answer.Body.Value
	}

	return &http.Response{StatusCode: answer.Status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(text)), Request: r}, nil
}

type outside func(*http.Request) (*http.Response, error)

func (o outside) RoundTrip(r *http.Request) (*http.Response, error) { return o(r) }
