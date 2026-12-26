package notify

import (
	"slices"
	"strings"
	"time"

	"app/engine/insight"
	"app/engine/locale"
	"app/engine/sheet"
	"app/mails"
)

// Settings are the MD_* variables about messages.
type Settings struct {
	Recipients int // MD_MAIL_MAX_RECIPIENTS, of a channel

	Rows          int // MD_MAIL_MAX_ROWS, of each table in a message
	FileRows      int // MD_MAIL_ATTACHMENT_ROWS
	FileBytes     int // MD_MAIL_MAX_ATTACHMENT_KB, for all the files of a message
	HeadlineCount int // the numbers in a short message

	Attempts int           // MD_NOTIFY_ATTEMPTS, for each channel
	Backoff  time.Duration // MD_NOTIFY_BACKOFF_MS, twice as long each time
	Timeout  time.Duration // MD_NOTIFY_TIMEOUT, of one request
}

type Kind string

const (
	Digest   Kind = "subscription"
	Insights Kind = "insight"
	Alert    Kind = "alert"
	Check    Kind = "test"
)

// Message is what there is to tell, before it is written for a language and a channel.
type Message struct {
	Kind  Kind
	Title string // of the dashboard or the widget, or of the organization in a check
	URL   string // of the studio
	// At is in the time zone of the organization.
	At time.Time

	Headlines []insight.Headline
	Condition *Condition // of an alert
	Report    *Report    // of insights
	Tables    []Table
	Files     []sheet.File
	TooLarge  []sheet.Skipped
	Limit     int // that they went over
	Cut       []string
	About     About
	Brand     mails.Brand // of the emails
}

// Condition is an alert that is met.
type Condition struct {
	Rule    insight.Rule
	Reading insight.Reading
}

// Report is what is worth telling of a dashboard. Narrative is empty without a model.
type Report struct {
	Findings  []insight.Finding
	Drills    []insight.Drill
	Narrative string
	Inspected int
}

// Table is what a widget has, up to the rows a message shows.
type Table struct {
	sheet.Table
	Total   int
	Partial bool // the total is not known either
	Failed  bool
}

// About names the things a message is about, for a webhook.
type About struct {
	Dashboard    *Thing `json:"dashboard,omitzero"`
	Subscription *Thing `json:"subscription,omitzero"`
	Widget       *Thing `json:"widget,omitzero"`
	Alert        *Thing `json:"alert,omitzero"`
	Organization *Thing `json:"organization,omitzero"`
}

type Thing struct {
	ULID string `json:"ulid"`
	Name string `json:"name,omitzero"`
}

// Rendered is a widget of a dashboard, or its name when it failed.
type Rendered struct {
	insight.Widget
	Failed bool
}

// NewAlert has the number that somebody waited for, and the rest of what the widget shows.
func NewAlert(widget insight.Widget, condition Condition, url string, at time.Time, about About, settings Settings, reader *locale.Locale) Message {
	message := Message{Kind: Alert, Title: widget.Name, URL: url, At: at, About: about, Condition: &condition}
	message.Headlines = slices.DeleteFunc(insight.Headlines([]insight.Widget{widget}, 4), func(h insight.Headline) bool {
		return strings.EqualFold(h.Metric, condition.Rule.Metric)
	})
	if table, ok := sheet.Tabulate(widget.Block, reader); ok {
		message.Tables = []Table{short(table, widget, settings)}
	}

	return message
}

// NewDigest has every widget of a dashboard. The report is nil when nobody asked for one.
func NewDigest(title string, widgets []Rendered, report *Report, formats []sheet.Format, url string, at time.Time, about About, settings Settings, reader *locale.Locale) Message {
	message := Message{Kind: Digest, Title: title, URL: url, At: at, About: about, Report: report, Limit: settings.FileBytes}
	if report != nil {
		message.Kind = Insights
	}
	var shown []insight.Widget
	var files []sheet.Table
	for _, widget := range widgets {
		if widget.Failed {
			message.Tables = append(message.Tables, Table{Table: sheet.Table{Name: widget.Name}, Failed: true})
			continue
		}
		shown = append(shown, widget.Widget)
		table, _ := sheet.Tabulate(widget.Block, reader)
		message.Tables = append(message.Tables, short(table, widget.Widget, settings))
		table.Name = widget.Name
		if len(table.Rows) > settings.FileRows || widget.Truncated {
			table.Rows = table.Rows[:min(len(table.Rows), settings.FileRows)]
			if len(formats) > 0 {
				message.Cut = append(message.Cut, widget.Name)
			}
		}
		files = append(files, table)
	}
	message.Headlines = insight.Headlines(shown, settings.HeadlineCount)
	message.Files, message.TooLarge = sheet.Files(title, files, formats, at, settings.FileBytes)

	return message
}

func short(table sheet.Table, widget insight.Widget, settings Settings) Table {
	total := len(table.Rows)
	table.Name, table.Rows = widget.Name, table.Rows[:min(total, settings.Rows)]

	return Table{Table: table, Total: total, Partial: widget.Truncated}
}
