package notify

import (
	"strings"
	"unicode/utf16"

	"go.laravel.com/lang"
)

// markup is how a service writes text that is not only text. What comes from the message is
// escaped before anything else is put around it.
type markup struct {
	escape func(string) string
	strong func(string) string
	link   func(text, address string) string
}

// opening is how a message begins, and what its link says.
func (w writer) opening(m Message, link string, strong func(string) string) (header, intro, button string) {
	switch m.Kind {
	case Alert:
		return "🚨 " + line(m.Title), w.text("Alert on :link: :condition", "link", link, "condition", strong(w.condition(*m.Condition))), w.text("Open the analysis")
	case Insights:
		return "🔎 " + line(m.Title), w.text("What changed in :link.", "link", link), w.text("Open the dashboard")
	case Digest:
		return "📊 " + line(m.Title), w.text("Scheduled digest of :link.", "link", link), w.text("Open the dashboard")
	}

	return "✅ " + w.subject(m), w.text("If you can read this, the channel is configured correctly."), w.text("Open :name", "name", m.Brand.Title())
}

// plain is the message for the services that take one text and no layout. What does not fit is
// left out by whole lines, for half of a mark would make the service refuse all of it.
func (w writer) plain(m Message, in markup, most int) string {
	clean := func(text string, most int) string { return in.escape(clip(line(text), most)) }
	header, intro, _ := w.opening(m, in.link(clean(m.Title, 200), m.URL), func(text string) string { return in.strong(clean(text, 500)) })
	lines := []string{in.strong(clean(header, 200)), intro}
	if m.Summary != "" {
		lines = append(lines, "", in.escape(m.Summary))
	}
	if m.Report != nil {
		lines = append(lines, "", in.strong(clean(w.summary(m.Report), 200)))
		if m.Report.Narrative != "" {
			lines = append(lines, in.escape(clip(m.Report.Narrative, 1500)))
		}
		for _, text := range w.findings(m.Report)[:min(len(m.Report.Findings), 5)] {
			lines = append(lines, "• "+clean(text, 300))
		}
	}
	if metrics := w.metrics(m); len(metrics) > 0 {
		lines = append(lines, "")
		for _, metric := range metrics {
			label := clean(metric.Label, 200)
			if metric.Aggregate == "sum" {
				label += " (" + w.text("sum") + ")"
			}
			lines = append(lines, label+": "+in.strong(clean(metric.Display, 200)))
		}
	}
	var failed []string
	for _, table := range m.Tables {
		if table.Failed {
			failed = append(failed, table.Name)
		}
	}
	lines = append(lines, "")
	if failed != nil {
		lines = append(lines, clean(w.text("Could not be shown: :names", "names", strings.Join(failed, ", ")), 500))
	}
	if len(m.Filters) > 0 {
		lines = append(lines, clean(w.text("Filters: :filters", "filters", strings.Join(m.Filters, " · ")), 500))
	}
	for _, note := range w.notes(m) {
		lines = append(lines, clean(note, 500))
	}
	about := w.Moment(m.At)
	if m.Condition == nil && len(m.Tables) > 0 {
		about = lang.Choice(w.ctx, len(m.Tables), ":count analysis", ":count analyses") + " · " + about
	}
	lines = append(lines, clean(about, 200))

	var text strings.Builder
	size := 0
	for _, one := range lines {
		if size+units(one)+1 > most {
			continue
		}
		size += units(one) + 1
		text.WriteString(one + "\n")
	}

	return strings.TrimSpace(text.String())
}

// clip cuts a text by its letters.
func clip(text string, most int) string {
	if letters := []rune(text); len(letters) > most {
		return string(letters[:most-1]) + "…"
	}

	return text
}

// units is how these services measure a text.
func units(text string) int {
	size := 0
	for _, r := range text {
		size += max(1, utf16.RuneLen(r))
	}

	return size
}
