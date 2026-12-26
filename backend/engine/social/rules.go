package social

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Rules are what a network takes in one kind of post, as its documentation says. Zero is for a limit
// that is not written there: the network itself says no.
type Rules struct {
	Kind Kind `json:"kind"`
	// Wordless is for a post that has no text.
	Wordless bool `json:"wordless"`
	// Text is the most that fits, counted in Unit.
	Text     int    `json:"text"`
	Unit     string `json:"unit"`
	Hashtags int    `json:"hashtags"`
	Links    int    `json:"links"`
	// Files are the fewest and the most that go together.
	Least int  `json:"least"`
	Most  int  `json:"most"`
	Mixed bool `json:"mixed"` // pictures and videos in one post
	// MostVideos is how many of the files may be videos.
	MostVideos int `json:"mostVideos"`
	// NeedsText is for a post that is nothing without words or files.
	NeedsText bool    `json:"needsText"`
	Image     *Limits `json:"image"` // nil when it takes none
	Video     *Limits `json:"video"`
	// Fetches is for a network that brings the files from here, so this server has to be on the
	// internet.
	Fetches bool `json:"fetches"`
}

// Limits of one file. A ratio is the width divided by the height.
type Limits struct {
	Bytes     int64   `json:"bytes"`
	Width     int     `json:"width"` // the smallest
	Height    int     `json:"height"`
	Narrowest float64 `json:"narrowest"`
	Widest    float64 `json:"widest"`
	Shortest  float64 `json:"shortest"` // in seconds
	Longest   float64 `json:"longest"`
	Alt       int     `json:"alt"` // letters of the words for who does not see it
}

// The ways that networks count the letters of a text.
const (
	Letters = "letters"
	Units   = "utf16"
	Bytes   = "bytes"
	Emojis  = "emojis" // one for each letter, and the bytes for an emoji
)

// Count is how long a text is for a network.
func Count(text, unit string) int {
	switch unit {
	case Units:
		return len(utf16.Encode([]rune(text)))
	case Bytes:
		return len(text)
	case Emojis:
		total := 0
		for _, letter := range text {
			total++
			if letter >= 0x1F000 || letter >= 0x2600 && letter < 0x27C0 {
				total += utf8.RuneLen(letter) - 1
			}
		}

		return total
	}

	return utf8.RuneCountInString(text)
}

// Problem is why a network would not take a post, with the limit that it is over.
type Problem struct {
	Field string `json:"field"` // text, files, or the name of an option
	Code  string `json:"code"`
	Limit any    `json:"limit,omitzero"`
	// File is which one, counted from one.
	File int `json:"file,omitzero"`
}

var (
	hashtag = regexp.MustCompile(`(?:^|[^\p{L}\p{N}_&/])#([\p{L}\p{N}_]+)`)
	link    = regexp.MustCompile(`https?://[^\s]+`)
)

// Rule is the one of a kind of post, or nil when the network has none of it.
func (n *Network) Rule(kind Kind) *Rules {
	i := slices.IndexFunc(n.Rules, func(r Rules) bool { return r.Kind == kind })
	if i < 0 {
		return nil
	}

	return &n.Rules[i]
}

// Check says everything that is wrong with a post, before anybody confirms it.
func (n *Network) Check(p *Post) []Problem {
	rules := n.Rule(p.Kind)
	if rules == nil {
		return []Problem{{Field: "kind", Code: "kind"}}
	}
	problems := []Problem{}
	add := func(field, code string, limit any, file int) {
		problems = append(problems, Problem{field, code, limit, file})
	}

	switch size := Count(p.Text, rules.Unit); {
	case rules.Wordless && size > 0:
		add("text", "no_text", nil, 0)
	case rules.Text > 0 && size > rules.Text:
		add("text", "long", rules.Text, 0)
	case strings.TrimSpace(p.Text) == "" && (rules.NeedsText || len(p.Files) == 0 && rules.Least == 0 && p.Options["link"] == ""):
		add("text", "required", nil, 0)
	}
	if rules.Hashtags > 0 && len(hashtag.FindAllString(p.Text, -1)) > rules.Hashtags {
		add("text", "hashtags", rules.Hashtags, 0)
	}
	if rules.Links > 0 && len(link.FindAllString(p.Text, -1)) > rules.Links {
		add("text", "links", rules.Links, 0)
	}

	videos := 0
	for _, file := range p.Files {
		if file.Kind == Video {
			videos++
		}
	}
	switch {
	case len(p.Files) < rules.Least:
		add("files", "few", rules.Least, 0)
	case len(p.Files) > rules.Most:
		add("files", "many", rules.Most, 0)
	case videos > 0 && rules.Video != nil && videos > max(1, rules.MostVideos):
		add("files", "videos", max(1, rules.MostVideos), 0)
	case videos > 0 && videos < len(p.Files) && !rules.Mixed && rules.Video != nil && rules.Image != nil:
		add("files", "mixed", nil, 0)
	}
	for i, file := range p.Files {
		limits := rules.Image
		if file.Kind == Video {
			limits = rules.Video
		}
		if limits == nil {
			add("files", "no_"+file.Kind, nil, i+1)

			continue
		}
		limits.check(&file, func(code string, limit any) { add("files", code, limit, i+1) })
	}

	return append(problems, n.options(p)...)
}

func (l *Limits) check(file *File, add func(code string, limit any)) {
	ratio := 0.0
	if file.Height > 0 {
		ratio = float64(file.Width) / float64(file.Height)
	}
	// A picture of 1080 by 1350 is 4:5 for every network, whatever the last digit says.
	const near = 0.01
	switch {
	case l.Bytes > 0 && file.Bytes > l.Bytes:
		add("heavy", l.Bytes)
	case file.Width < l.Width || file.Height < l.Height:
		add("small", []int{l.Width, l.Height})
	case l.Narrowest > 0 && ratio < l.Narrowest-near:
		add("narrow", l.Narrowest)
	case l.Widest > 0 && ratio > l.Widest+near:
		add("wide", l.Widest)
	case l.Shortest > 0 && file.Seconds < l.Shortest:
		add("short", l.Shortest)
	case l.Longest > 0 && file.Seconds > l.Longest+0.5:
		add("lasting", l.Longest)
	}
	if l.Alt > 0 && Count(file.Alt, Letters) > l.Alt {
		add("alt", l.Alt)
	}
}

func (n *Network) options(p *Post) []Problem {
	var problems []Problem
	for _, field := range n.Fields {
		value := strings.TrimSpace(p.Options[field.Name])
		switch {
		case value == "":
			if field.Required {
				problems = append(problems, Problem{Field: field.Name, Code: "required"})
			}
		case field.Kind == YesField && value != "true" && value != "false",
			field.Kind == ChoiceField && !field.Live && !slices.Contains(field.Choices, value):
			problems = append(problems, Problem{Field: field.Name, Code: "choice"})
		case field.Max > 0 && Count(value, Letters) > field.Max:
			problems = append(problems, Problem{Field: field.Name, Code: "long", Limit: field.Max})
		case field.Kind == LinkField && !isLink(value):
			problems = append(problems, Problem{Field: field.Name, Code: "link"})
		}
	}
	for name := range p.Options {
		if !slices.ContainsFunc(n.Fields, func(f Field) bool { return f.Name == name }) {
			problems = append(problems, Problem{Field: name, Code: "unknown"})
		}
	}
	if n.also != nil {
		problems = append(problems, n.also(p)...)
	}

	return problems
}

func isLink(text string) bool {
	address, err := url.Parse(text)

	return err == nil && (address.Scheme == "https" || address.Scheme == "http") && address.Host != "" && address.User == nil
}

// same takes away what networks change in a text by themselves: the spaces at the ends, and the kind
// of the breaks between lines.
func same(text string) string { return strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n")) }
