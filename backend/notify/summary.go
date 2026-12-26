package notify

import (
	"context"
	"regexp"
	"strings"

	"app/engine/insight"
)

// LongestSummary is the most that an author may write, before the numbers go in.
const LongestSummary = 1500

// mostNumbers is how many numbers of a dashboard a summary may choose from.
const mostNumbers = 200

// Token is something that a summary may say, and what it is now.
type Token struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

var token = regexp.MustCompile(`\{\{([^{}]{1,400})\}\}`)

// Tokens are what there is to say of a message, as its reader sees it.
func Tokens(ctx context.Context, m Message) []Token {
	w := write(ctx)
	first := []Token{{"dashboard", line(m.Title)}, {"date", w.Date(m.At.Format("2006-01-02"))}, {"filters", line(strings.Join(m.Filters, " · "))}}
	if c := m.Condition; c != nil {
		first = []Token{{"card", line(m.Title)}, {"date", w.Date(m.At.Format("2006-01-02"))},
			{"value", w.amount(c.Reading.Value, c.Rule.Aggregation)}, {"condition", w.condition(*c)}}
	}
	seen := map[string]bool{}
	var tokens []Token
	add := func(one Token) {
		if key := strings.ToLower(one.Name); !seen[key] {
			seen[key] = true
			tokens = append(tokens, one)
		}
	}
	for _, one := range first {
		add(one)
	}
	m.Headlines = m.Numbers
	for _, metric := range w.metrics(m) {
		add(Token{strings.NewReplacer("{", "(", "}", ")").Replace(metric.Label), metric.Display})
	}

	return tokens
}

// Say writes a summary of an author with the numbers of the message, which goes the same to every
// channel. It gives the names that nothing in the message has.
func (m *Message) Say(ctx context.Context, summary string) (missing []string) {
	values := map[string]string{}
	for _, one := range Tokens(ctx, *m) {
		values[strings.ToLower(one.Name)] = one.Text
	}
	m.Summary = strings.TrimSpace(token.ReplaceAllStringFunc(summary, func(found string) string {
		name := line(token.FindStringSubmatch(found)[1])
		text, ok := values[strings.ToLower(name)]
		if !ok {
			missing = append(missing, name)

			return "—"
		}

		return text
	}))

	return missing
}

func numbers(widgets []insight.Widget) []insight.Headline {
	return insight.Headlines(widgets, mostNumbers)
}
