package mails

import (
	"context"

	"go.laravel.com/mail"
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
	Table       *Table // nil when the widget has no rows to show
	Brand       Brand
}

func (m WidgetAlert) Build(context.Context) mail.Message {
	return m.Brand.on(mail.Message{Subject: m.Subject, View: "mails.widget-alert", Data: m})
}
