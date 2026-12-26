package insight

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"app/engine/block"
	"app/engine/locale"
)

// Figures are what a text may tell of a chart, by name, as a reader sees them: "s1.total" is
// "R$ 1.200,00".
type Figures map[string]string

// Told is a series for who writes about it. The names of its figures begin with Key.
type Told struct {
	Key     string  `json:"key"`
	Metric  string  `json:"metric"`
	Figures Figures `json:"figures"`
}

// FiguresOf does the arithmetic of the first series of a chart. Of an answer with rows left out
// there is no total, nor a largest value: somebody could take them for the ones of all of it.
func FiguresOf(a Answer, reader locale.Locale, most, points int) []Told {
	told := []Told{}
	if a.Block == nil || a.CellsCut {
		return told
	}
	groups, _ := block.LabelFormats(a.Block)
	labeled := func(label string) string {
		if len(groups) > 0 {
			label = reader.Name(label, groups[0])
		}

		return reader.Date(label)
	}
	all := slices.DeleteFunc(seriesOf(a.Block), func(s series) bool { return s.isEmpty() })
	for i, s := range all[:min(len(all), most)] {
		key := "s" + strconv.Itoa(i+1)
		one := Told{Key: key, Metric: s.name, Figures: Figures{key + ".name": s.name}}
		say := func(name string, value float64, at int) {
			one.Figures[key+"."+name] = reader.Number(value, s.format)
			if at >= 0 && s.labels != nil && s.labels[at] != "" {
				one.Figures[key+"."+name+".at"] = labeled(s.labels[at])
			}
		}
		there := []int{}
		for at, value := range s.values {
			if isThere(value) {
				there = append(there, at)
			}
		}
		if len(s.values) == 1 {
			say("value", s.values[0], 0)
			if !isList(a.Block, s) {
				told = append(told, one)

				continue
			}
		}
		if !a.Truncated {
			sum, least, largest := 0.0, there[0], there[0]
			for _, at := range there {
				sum += s.values[at]
				if s.values[at] < s.values[least] {
					least = at
				}
				if s.values[at] > s.values[largest] {
					largest = at
				}
			}
			if s.adds() {
				say("total", sum, -1)
			}
			say("average", sum/float64(len(there)), -1)
			say("min", s.values[least], least)
			say("max", s.values[largest], largest)
		}
		if from, to := s.values[0], s.values[len(s.values)-1]; s.ordered && isThere(from) && isThere(to) {
			say("first", from, 0)
			say("last", to, len(s.values)-1)
			change := ChangeOf(&from, &to)
			say("change", *change.Change, -1)
			if change.Percent != nil {
				one.Figures[key+".change.percent"] = reader.Percent(*change.Percent)
			}
		}
		if s.ordered {
			there = there[max(0, len(there)-points):]
		}
		for n, at := range there[:min(len(there), points)] {
			say("p"+strconv.Itoa(n+1), s.values[at], at)
		}
		told = append(told, one)
	}

	return told
}

// isList tells whether a series could have more values, and has one because of a filter. What a
// text says of a list has to have a number then too, and a card with one number has no total.
func isList(b block.Block, s series) bool {
	switch b.(type) {
	case *block.Table, *block.Pivot:
		return true
	}

	return s.labels != nil
}

var (
	braced = regexp.MustCompile(`\{\{\s*([\w.]+)\s*\}\}`)
	// typed is a number in any writing, or half of a pair of braces.
	typed = regexp.MustCompile(`\p{N}[\p{N}.,:/%]*|\{\{|\}\}`)
	// spelled are the amounts and proportions that people write in words, in the languages of the
	// studio. Small numbers are not here: "one of them" and "the two regions" count nothing.
	spelled = regexp.MustCompile(`(?i)(?:^|\P{L})(` + strings.Join([]string{
		`dobr(?:o|ou|aram)|duplic(?:ou|aram)|tripl(?:o|icou|icaram)|qu[áa]druplo|metade|terços?|dezenas?|centenas?|cem|mil|milhares|milh(?:ão|ões)|bilh(?:ão|ões)|por cento`,
		`(?:duas|três|quatro|cinco|seis|sete|oito|nove|dez) vezes|(?:um|dois|três|quatro) (?:quarto|quinto|décimo)s?`,
		`twice|thrice|half|halved|doubled?|doubles|tripled?|triples|quadrupled?|thirds|dozens?|hundreds?|thousands?|millions?|billions?|per ?cent`,
		`(?:two|three|four|five|six|seven|eight|nine|ten) times|(?:a|one) (?:third|quarter|fifth|tenth)|(?:two|three|four) (?:quarter|fifth|tenth)s`,
		`doble|duplic(?:ó|aron)|triplic(?:ó|aron)|mitad|tercios?|cien|cientos|miles de|mill(?:ón|ones)|por ciento|docenas?`,
		`(?:dos|tres|cuatro|cinco|seis|siete|ocho|nueve|diez) veces|un cuarto|cuarta parte`,
	}, "|") + `)(?:\P{L}|$)`)
	// leads is what somebody could click on, or take for formatting.
	leads = regexp.MustCompile(`(?i)://|\bwww\.|\]\(`)
)

// Unwritten says what is wrong with a text, for who wrote it to try again.
type Unwritten struct{ Reason string }

func (e *Unwritten) Error() string { return e.Reason }

// Tell puts the figures in a text, where it names them: "It grew {{s1.change}}". It refuses a
// text with a number that somebody typed, so every number that is read came from a query.
func Tell(text string, figures Figures) (string, error) {
	text = strings.TrimSpace(text)
	var unknown []string
	for _, name := range braced.FindAllStringSubmatch(text, -1) {
		if _, ok := figures[name[1]]; !ok {
			unknown = append(unknown, name[1])
		}
	}
	if len(unknown) > 0 {
		names := slices.Sorted(maps.Keys(figures))

		return "", &Unwritten{fmt.Sprintf("There is no figure called %s. The ones you may use are: %s.",
			strings.Join(unknown, ", "), strings.Join(names[:min(len(names), 80)], ", "))}
	}
	rest := braced.ReplaceAllString(text, " ")
	if found := typed.FindString(rest); found != "" {
		return "", &Unwritten{fmt.Sprintf("Do not type numbers, and %q is one. Name a figure instead, as in {{s1.total}}, also for dates and for names with numbers in them.", found)}
	}
	if found := spelled.FindStringSubmatch(rest); found != nil {
		return "", &Unwritten{fmt.Sprintf("Do not write amounts in words, and %q is one. Name a figure instead, or say it without an amount.", found[1])}
	}
	if leads.MatchString(rest) {
		return "", &Unwritten{"Write plain text, without addresses or links."}
	}

	return braced.ReplaceAllStringFunc(text, func(name string) string {
		return figures[braced.FindStringSubmatch(name)[1]]
	}), nil
}

// Under gives the figures a longer name, for a text about more than one chart.
func (f Figures) Under(prefix string) Figures {
	under := make(Figures, len(f))
	for name, text := range f {
		under[prefix+"."+name] = text
	}

	return under
}
