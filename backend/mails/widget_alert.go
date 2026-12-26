package mails

import (
	"context"

	"go.laravel.com/mail"

	"app/engine/sheet"
)

// WidgetAlert says that a number reached what somebody was waiting for.
type WidgetAlert struct {
	Subject     string
	Widget      string
	URL         string
	At          string
	Metric      string
	Aggregation string
	Value       string
	Condition   string
	Ads         string // where the ads that it is about can be changed, or empty
	Summary     string // what the author wrote, or empty
	Table       *Table // nil when the widget has no rows to show
	Notes       []string
	Files       []sheet.File `json:"-"`
	Brand       Brand
}

func (m WidgetAlert) Build(context.Context) mail.Message {
	return m.Brand.on(mail.Message{Subject: m.Subject, View: "mails.widget-alert", Data: m, Attachments: attached(m.Files)})
}

func attached(files []sheet.File) []mail.Attachment {
	var all []mail.Attachment
	for _, file := range files {
		all = append(all, mail.AttachData(file.Content, file.Name).WithMime(file.Type))
	}

	return all
}
