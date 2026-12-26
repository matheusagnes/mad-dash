package notify

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"app/engine/insight"
	"app/engine/sheet"
)

var events = map[Kind]string{
	Digest: "subscription.delivered", Insights: "insight.delivered", Alert: "alert.triggered", Check: "channel.test",
}

type envelope struct {
	Version    int       `json:"version"`
	Event      string    `json:"event"`
	DeliveryID string    `json:"deliveryId"`
	Timestamp  time.Time `json:"timestamp"`
	SentAt     int64     `json:"sentAt"`
	Channel    Thing     `json:"channel"`
	Data       payload   `json:"data"`
}

type payload struct {
	Title       string            `json:"title"`
	URL         string            `json:"url"`
	GeneratedAt time.Time         `json:"generatedAt"`
	Summary     string            `json:"summary,omitzero"` // what the author wrote, with its numbers
	Metrics     []metric          `json:"metrics"`
	Condition   *webhookCondition `json:"condition"`
	Tables      []webhookTable    `json:"tables"`
	Insights    *webhookInsights  `json:"insights"`
	Filters     map[string]string `json:"filters,omitzero"` // that a subscription has of its own
	About
}

type webhookCondition struct {
	insight.Rule
	insight.Reading
	Display string `json:"display"`
	Text    string `json:"text"`
}

type webhookTable struct {
	Name      string   `json:"name"`
	Headers   []string `json:"headers"`
	Rows      [][]any  `json:"rows"`
	Total     int      `json:"total"`
	Truncated bool     `json:"truncated"`
	Error     *string  `json:"error"`
}

type webhookInsights struct {
	Summary   string            `json:"summary"`
	Narrative string            `json:"narrative"`
	AIUsed    bool              `json:"aiUsed"`
	Inspected int               `json:"seriesInspected"`
	Findings  []insight.Finding `json:"findings"`
	Drills    []insight.Drill   `json:"drills"`
}

// webhook is the body for a machine: numbers stay numbers, and nil is what is not there.
func (w writer) webhook(channel Channel, m Message, id string, now time.Time) ([]byte, error) {
	data := payload{
		Title: m.Title, URL: m.URL, GeneratedAt: m.At.Truncate(time.Second), Summary: m.Summary, Metrics: w.metrics(m), Filters: m.Values, About: m.About,
	}
	if c := m.Condition; c != nil {
		data.Condition = &webhookCondition{c.Rule, c.Reading, w.amount(c.Reading.Value, c.Rule.Aggregation), w.condition(*c)}
	}
	for _, table := range m.Tables {
		one := webhookTable{Name: table.Name, Headers: table.Headers, Total: table.Total, Truncated: table.Partial || table.Total > len(table.Rows)}
		if table.Failed {
			one.Error = new(w.text("This analysis could not be shown."))
		}
		for _, row := range table.Rows {
			one.Rows = append(one.Rows, values(row))
		}
		data.Tables = append(data.Tables, one)
	}
	if r := m.Report; r != nil {
		data.Insights = &webhookInsights{w.summary(r), r.Narrative, r.Narrative != "", r.Inspected, r.Findings, r.Drills}
	}

	return json.Marshal(envelope{
		1, events[m.Kind], id, now.UTC().Truncate(time.Second), now.Unix(), Thing{channel.ULID, channel.Name}, data,
	}, anyText)
}

// anyText is for databases that do not check theirs.
var anyText = jsontext.AllowInvalidUTF8(true)

// values has as text the integers that many readers of JSON would round.
func values(row []sheet.Cell) []any {
	all := make([]any, len(row))
	for i, cell := range row {
		switch value := cell.Value.(type) {
		case int64:
			all[i] = value
			if value > 1<<53 || value < -1<<53 {
				all[i] = cell.String()
			}
		case float64:
			if !math.IsNaN(value) && !math.IsInf(value, 0) {
				all[i] = value
			}
		default:
			all[i] = value
		}
	}

	return all
}

// webhookHeaders sign the body as it is sent. The time is inside of it, so whoever got one
// cannot send it again later as if it were new.
func webhookHeaders(kind Kind, body []byte, secret, id string, now time.Time) http.Header {
	return Signed(events[kind], id, body, now, secret)
}

// Signed are the headers of anything that goes to a system of the customer. With more than one
// secret, one of the signatures has to be right.
func Signed(event, id string, body []byte, now time.Time, secrets ...string) http.Header {
	header := http.Header{}
	header.Set("User-Agent", "mad-dash-webhook/1")
	header.Set("X-MadDash-Event", event)
	header.Set("X-MadDash-Delivery", id)
	header.Set("X-MadDash-Timestamp", strconv.FormatInt(now.Unix(), 10))
	var signatures []string
	for _, secret := range secrets {
		if secret != "" {
			mac := hmac.New(sha256.New, []byte(secret))
			mac.Write(body)
			signatures = append(signatures, "sha256="+hex.EncodeToString(mac.Sum(nil)))
		}
	}
	if len(signatures) > 0 {
		header.Set("X-MadDash-Signature", strings.Join(signatures, ", "))
	}

	return header
}
