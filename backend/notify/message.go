package notify

import (
	"slices"
	"strings"
	"time"

	"go.laravel.com/mail"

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
	// Stopped tells whoever saved a delivery that it cannot be sent any more.
	Stopped Kind = "stopped"
	// LinkClosed tells whoever made a public link, or the embed tokens of a dashboard, that it opens
	// nothing until somebody looks at it.
	LinkClosed Kind = "link_closed"
	// Mentioned tells a person that somebody called them in a comment.
	Mentioned Kind = "mentioned"
	// Commented tells of what is new in a conversation that a person follows.
	Commented Kind = "commented"
)

// Message is what there is to tell, before it is written for a language and a channel.
type Message struct {
	Kind  Kind
	Title string // of the dashboard or the widget, or of the organization in a check
	URL   string // of the studio
	// Ads is where a person may propose a change of the ads that an alert is about, or empty. It opens a
	// page of the studio, and nothing is changed by opening it.
	Ads string
	// At is in the time zone of the organization.
	At time.Time

	// Subject and ReplyTo are of an email, when somebody chose them.
	Subject, ReplyTo string
	// Filters are the ones in effect, as a person reads them, and Values the ones that the
	// message was asked with, by their keys.
	Filters []string
	Values  map[string]string

	Headlines []insight.Headline
	// Numbers are all that a summary may choose from, and Summary is what the author wrote with
	// them, or empty.
	Numbers   []insight.Headline
	Summary   string
	Condition *Condition // of an alert
	Report    *Report    // of insights
	Tables    []Table
	Files     []sheet.File
	TooLarge  []sheet.Skipped
	Limit     int // that they went over
	Cut       []string
	PDFFailed bool
	About     About
	Said      []Said      // the comments of a conversation
	Call      int         // which one of Said mentions the reader
	StopURL   string      // to hear no more of the conversation
	Brand     mails.Brand // of the emails
	Envelope  Envelope
}

// Said is one comment. By is empty when who wrote it left, or is of a team that the reader is not
// told the names of.
type Said struct {
	By, Text string
	ByTeam   bool
}

// Envelope is how the organization sends its emails. The empty one is of the installation.
type Envelope struct {
	Name, ReplyTo string
	Style         string // of models.MailStyles
	// Refuses tells the addresses that may not receive. Nil refuses none.
	Refuses func(address string) bool
	// Server and Address go together: nil is for the server and the address of the installation.
	Server  mail.Transport
	Address string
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
	Chart   *Picture // to show in the place of the rows
}

// Picture is a chart in PNG.
type Picture struct {
	PNG []byte
	// URL is where Slack can read it from.
	URL string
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
	Chart  *Picture // nil for what is not a chart
}

// NewAlert has the number that somebody waited for, and the rest of what the widget shows.
func NewAlert(widget insight.Widget, condition Condition, formats []sheet.Format, url string, at time.Time, about About, settings Settings, reader *locale.Locale) Message {
	message := Message{Kind: Alert, Title: widget.Name, URL: url, At: at, About: about, Condition: &condition, Limit: settings.FileBytes}
	message.Numbers = numbers([]insight.Widget{widget})
	message.Headlines = slices.DeleteFunc(insight.Headlines([]insight.Widget{widget}, 4), func(h insight.Headline) bool {
		return strings.EqualFold(h.Metric, condition.Rule.Metric)
	})
	if table, ok := sheet.Tabulate(widget.Block, reader); ok {
		message.Tables = []Table{short(table, widget, settings)}
		if len(formats) > 0 {
			message.Files, message.TooLarge = sheet.Files(widget.Name, []sheet.Table{message.whole(table, widget, settings)}, formats, at, settings.FileBytes)
		}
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
		one := short(table, widget.Widget, settings)
		one.Chart = widget.Chart
		message.Tables = append(message.Tables, one)
		if len(formats) > 0 {
			files = append(files, message.whole(table, widget.Widget, settings))
		}
	}
	message.Headlines, message.Numbers = insight.Headlines(shown, settings.HeadlineCount), numbers(shown)
	message.Files, message.TooLarge = sheet.Files(title, files, formats, at, settings.FileBytes)

	return message
}

// whole is a table as it goes in a file, and says when the file does not have all of it.
func (m *Message) whole(table sheet.Table, widget insight.Widget, settings Settings) sheet.Table {
	table.Name = widget.Name
	if len(table.Rows) > settings.FileRows || widget.Truncated {
		table.Rows = table.Rows[:min(len(table.Rows), settings.FileRows)]
		m.Cut = append(m.Cut, widget.Name)
	}

	return table
}

// WithoutFiles is the message for who may not take results out in one.
func (m Message) WithoutFiles() Message {
	m.Files, m.TooLarge, m.Cut, m.PDFFailed = nil, nil, nil, false

	return m
}

// Attach adds the dashboard in PDF, if it fits in what the other files left.
func (m *Message) Attach(pdf sheet.File) {
	left := m.Limit
	for _, file := range m.Files {
		left -= len(file.Content)
	}
	if len(pdf.Content) > left {
		m.TooLarge = append(m.TooLarge, sheet.Skipped{Name: pdf.Name, Size: len(pdf.Content)})

		return
	}
	m.Files = append(m.Files, pdf)
}

func short(table sheet.Table, widget insight.Widget, settings Settings) Table {
	total := len(table.Rows)
	table.Name, table.Rows = widget.Name, table.Rows[:min(total, settings.Rows)]

	return Table{Table: table, Total: total, Partial: widget.Truncated}
}
