package notify

import (
	"cmp"
	"strings"
	"unicode/utf16"

	"go.laravel.com/lang"
)

type slackText struct {
	Type  string `json:"type"` // plain_text or mrkdwn
	Text  string `json:"text"`
	Emoji bool   `json:"emoji,omitzero"`
}

type slackBlock struct {
	Type     string      `json:"type"`
	Text     *slackText  `json:"text,omitzero"`
	Fields   []slackText `json:"fields,omitzero"`
	Elements []any       `json:"elements,omitzero"`
	// Of an image. Slack brings it from its address.
	Title    *slackText `json:"title,omitzero"`
	ImageURL string     `json:"image_url,omitzero"`
	AltText  string     `json:"alt_text,omitzero"`
}

type slackButton struct {
	Type string    `json:"type"`
	Text slackText `json:"text"`
	URL  string    `json:"url"`
}

type slackMessage struct {
	Text   string       `json:"text"`
	Blocks []slackBlock `json:"blocks"`
}

func section(text string) slackBlock {
	return slackBlock{Type: "section", Text: &slackText{Type: "mrkdwn", Text: text}}
}

func small(text string) slackBlock {
	return slackBlock{Type: "context", Elements: []any{slackText{Type: "mrkdwn", Text: text}}}
}

// slack is the message in the blocks of an incoming webhook. Slack refuses all of it when
// one text is over its limit.
func (w writer) slack(m Message) slackMessage {
	link := "<" + escape(m.URL, 2000) + "|" + escape(strings.ReplaceAll(line(m.Title), "|", "/"), 300) + ">"
	var header, intro, button string
	switch m.Kind {
	case Alert:
		header, button = "🚨 "+line(m.Title), w.text("Open the analysis")
		intro = w.text("Alert on :link: :condition", "link", link, "condition", "*"+escape(w.condition(*m.Condition), 500)+"*")
	case Insights:
		header, button = "🔎 "+line(m.Title), w.text("Open the dashboard")
		intro = w.text("What changed in :link.", "link", link)
	case Digest:
		header, button = "📊 "+line(m.Title), w.text("Open the dashboard")
		intro = w.text("Scheduled digest of :link.", "link", link)
	default:
		header, button = "✅ "+w.subject(m), w.text("Open :name", "name", m.Brand.Title())
		intro = w.text("If you can read this, the channel is configured correctly.")
	}
	blocks := []slackBlock{{Type: "header", Text: &slackText{"plain_text", escape(header, 150), true}}, section(intro)}

	if m.Report != nil {
		blocks = append(blocks, section("*"+escape(w.summary(m.Report), 200)+"*"))
		if m.Report.Narrative != "" {
			blocks = append(blocks, section(escape(m.Report.Narrative, 2800)))
		}
		var lines []string
		for _, text := range w.findings(m.Report)[:min(len(m.Report.Findings), 5)] {
			lines = append(lines, "• "+escape(text, 500))
		}
		if lines != nil {
			blocks = append(blocks, section(strings.Join(lines, "\n")))
		}
	}

	var fields []slackText
	for _, metric := range w.metrics(m) {
		label := escape(metric.Label, 200)
		if metric.Aggregate == "sum" {
			label += " (" + w.text("sum") + ")"
		}
		if len(fields) < 10 {
			fields = append(fields, slackText{Type: "mrkdwn", Text: "*" + label + "*\n" + escape(metric.Display, 200)})
		}
	}
	if fields != nil {
		blocks = append(blocks, slackBlock{Type: "section", Fields: fields})
	}

	var failed []string
	for _, table := range m.Tables {
		if table.Failed {
			failed = append(failed, table.Name)
		}
		if table.Chart != nil && table.Chart.URL != "" {
			name := line(table.Name)
			blocks = append(blocks, slackBlock{
				Type: "image", Title: &slackText{"plain_text", escape(name, 1900), false}, ImageURL: table.Chart.URL, AltText: escape(cmp.Or(name, line(m.Title)), 1900),
			})
		}
	}
	if failed != nil {
		blocks = append(blocks, small(escape(w.text("Could not be shown: :names", "names", line(strings.Join(failed, ", "))), 1900)))
	}
	if len(m.Filters) > 0 {
		blocks = append(blocks, small(escape(w.text("Filters: :filters", "filters", line(strings.Join(m.Filters, " · "))), 1900)))
	}
	about := escape(w.Moment(m.At), 200)
	if c := m.Condition; c != nil {
		about = "`" + escape(strings.ReplaceAll(line(w.watched(c.Rule)), "`", "'"), 300) + "` (" + w.aggregation(c.Rule.Aggregation) + ")  ·  " + about
	} else if len(m.Tables) > 0 {
		about = lang.Choice(w.ctx, len(m.Tables), ":count analysis", ":count analyses") + "  ·  " + about
	}
	blocks = append(blocks, small(about))
	if m.URL != "" {
		buttons := []any{slackButton{"button", slackText{"plain_text", button, true}, m.URL}}
		if m.Ads != "" {
			buttons = append(buttons, slackButton{"button", slackText{"plain_text", w.text("Change the ads"), true}, m.Ads})
		}
		blocks = append(blocks, slackBlock{Type: "actions", Elements: buttons})
	}

	return slackMessage{escape(w.subject(m), 150), blocks}
}

// escape keeps a name from being read as a link or as a call to everybody in the channel,
// and cuts at most as Slack counts, without leaving half of an escape.
func escape(text string, most int) string {
	var b strings.Builder
	size, whole := 0, 0
	for _, r := range text {
		piece, units := string(r), utf16.RuneLen(r)
		switch r {
		case '&':
			piece, units = "&amp;", 5
		case '<':
			piece, units = "&lt;", 4
		case '>':
			piece, units = "&gt;", 4
		}
		size += units
		if size > most {
			return b.String()[:whole] + "…"
		}
		b.WriteString(piece)
		if size < most {
			whole = b.Len()
		}
	}

	return b.String()
}
