package notify

import (
	"strconv"
	"strings"

	"go.laravel.com/mail"

	"app/mails"
)

func (w writer) email(m Message) mail.Mailable {
	at := w.Moment(m.At)
	switch m.Kind {
	case Alert:
		c := *m.Condition
		alert := mails.WidgetAlert{
			Subject: w.subject(m), Widget: line(m.Title), URL: m.URL, At: at,
			Metric: w.watched(c.Rule), Aggregation: w.aggregation(c.Rule.Aggregation),
			Value: w.amount(c.Reading.Value, c.Rule.Aggregation), Condition: w.condition(c), Ads: m.Ads, Brand: m.Brand,
			Summary: m.Summary, Files: m.Files, Notes: w.notes(m),
		}
		if len(m.Tables) > 0 {
			alert.Table = new(w.table(m.Tables[0]))
		}

		return alert
	case Check:
		return mails.ChannelCheck{Subject: w.subject(m), URL: m.URL, At: at, Brand: m.Brand}
	case LinkClosed:
		return mails.LinkClosed{Subject: w.subject(m), Name: line(m.Title), URL: m.URL, Brand: m.Brand}
	case Mentioned, Commented:
		said := make([]mails.Said, len(m.Said))
		for i, one := range m.Said {
			said[i] = mails.Said{By: w.author(one), Text: one.Text}
		}
		why := w.text("You receive this because you wrote in this conversation, follow it or take care of the dashboard.")
		if m.Kind == Mentioned {
			why = w.text("You receive this because :author mentioned you in a comment.", "author", said[m.Call].By)
		}

		return mails.Comments{Subject: w.subject(m), Said: said, Why: why, URL: m.URL, StopURL: m.StopURL, Brand: m.Brand}
	case Stopped:
		return mails.DeliveryStopped{Subject: w.subject(m), Name: line(m.Title), URL: m.URL, Brand: m.Brand}
	}

	report := mails.DashboardReport{
		Subject: w.subject(m), Dashboard: line(m.Title), URL: m.URL, At: at, Notes: w.notes(m), Files: m.Files,
		Filters: strings.Join(m.Filters, " · "), ReplyTo: m.ReplyTo, Summary: m.Summary, Charts: map[string][]byte{}, Brand: m.Brand,
	}
	for i, table := range m.Tables {
		one := w.table(table)
		if table.Chart != nil {
			one = mails.Table{Name: table.Name, Chart: "chart-" + strconv.Itoa(i+1)}
			report.Charts[one.Chart] = table.Chart.PNG
		}
		report.Tables = append(report.Tables, one)
	}
	if r := m.Report; r != nil {
		report.Insights = &mails.Insights{Summary: w.summary(r), Narrative: r.Narrative, Lines: w.findings(r), Reasons: w.reasons(r)}
	}

	return report
}

func (w writer) table(t Table) mails.Table {
	table := mails.Table{Name: t.Name, Failed: t.Failed, Headers: t.Headers}
	for _, row := range t.Rows {
		table.Rows = append(table.Rows, w.cells(row))
	}
	shown, total := w.Exact(float64(len(t.Rows))), w.Exact(float64(t.Total))
	switch {
	case t.Partial && len(t.Rows) > 0:
		table.More = w.text("The first :shown rows. There are more in the dashboard.", "shown", shown)
	case t.Total > len(t.Rows):
		table.More = w.text("Showing :shown of :total rows.", "shown", shown, "total", total)
	}

	return table
}
