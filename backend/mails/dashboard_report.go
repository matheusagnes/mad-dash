package mails

import (
	"context"

	"go.laravel.com/mail"

	"app/engine/sheet"
)

// DashboardReport is a dashboard as pictures of its charts and as tables. Its texts come
// ready for the reader.
type DashboardReport struct {
	Subject   string
	Dashboard string
	URL       string
	At        string
	ReplyTo   string
	Filters   string // the ones in effect
	// Insights is nil when nobody asked for them.
	Insights *Insights
	Tables   []Table
	Notes    []string
	Files    []sheet.File      `json:"-"`
	Charts   map[string][]byte `json:"-"` // PNG, by the name that a table gives
	Brand    Brand
}

type Insights struct {
	Summary   string
	Narrative string // written by a model, or empty
	Lines     []string
	Reasons   []string
}

// Table is what a widget has. Failed is for one that could not be run.
type Table struct {
	Name    string
	Failed  bool
	Headers []string
	Rows    [][]string
	More    string // when there are rows that are not here
	Chart   string // of Charts, in the place of the rows
}

func (m DashboardReport) Build(context.Context) mail.Message {
	message := mail.Message{Subject: m.Subject, View: "mails.dashboard-report", Data: m}
	for _, file := range m.Files {
		message.Attachments = append(message.Attachments, mail.AttachData(file.Content, file.Name).WithMime(file.Type))
	}
	for name, picture := range m.Charts {
		if message.Inline == nil {
			message.Inline = map[string]mail.Attachment{}
		}
		message.Inline[name] = mail.AttachData(picture, name+".png").WithMime("image/png")
	}
	if m.ReplyTo != "" {
		message.ReplyTo = []mail.Address{mail.Addr(m.ReplyTo)}
	}

	return m.Brand.on(message)
}
