// Package look turns the few colors that somebody chose into all the ones that a page, an email
// or a file needs, and keeps what is written on them readable.
package look

import (
	"math"
	"slices"
)

// Modes of a theme. Auto follows the device of the reader.
const (
	Auto  = "auto"
	Light = "light"
	Dark  = "dark"
)

var (
	Modes    = []string{Auto, Light, Dark}
	Spacings = []string{"compact", "normal", "wide"}
)

const (
	MaxRadius  = 24
	MaxPalette = 6

	// What WCAG asks of texts, and of what is drawn.
	text    = 4.5
	drawing = 3
)

// Colors are what somebody chooses for one mode. An empty one is of the product.
type Colors struct {
	Accent string `json:"accent,omitzero"`
	Page   string `json:"page,omitzero"` // behind the cards
	Card   string `json:"card,omitzero"`
	Text   string `json:"text,omitzero"`
}

// Theme is what is stored.
type Theme struct {
	Mode    string   `json:"mode"`
	Light   Colors   `json:"light"`
	Dark    Colors   `json:"dark"`
	Radius  *int     `json:"radius,omitzero"` // of the cards, in pixels
	Spacing string   `json:"spacing,omitzero"`
	Palette []string `json:"palette,omitzero"` // of the charts
}

// Shades are all the colors of one mode.
type Shades struct {
	Page     string `json:"page"`
	Surface  string `json:"surface"` // of the cards
	Surface2 string `json:"surface2"`
	Ink      string `json:"ink"`
	Ink2     string `json:"ink2"`
	Muted    string `json:"muted"`
	Line     string `json:"line"`
	Grid     string `json:"grid"`
	Accent   string `json:"accent"`
	Strong   string `json:"strong"`   // the accent, for a text
	OnAccent string `json:"onAccent"` // a text on the accent
	Positive string `json:"pos"`
	Warning  string `json:"warn"`
	Negative string `json:"neg"`
}

// Look is a theme with everything decided.
type Look struct {
	Mode    string   `json:"mode"`
	Light   Shades   `json:"light"`
	Dark    Shades   `json:"dark"`
	Radius  *int     `json:"radius,omitzero"`
	Spacing string   `json:"spacing,omitzero"`
	Palette []string `json:"palette,omitzero"`
}

// OnPaper gives the accent for what is drawn on a white page, and for a text there.
func (l *Look) OnPaper() (accent, text string) {
	chosen := l.Light.Accent
	if l.Mode == Dark {
		chosen = l.Dark.Accent
	}
	page, _ := Theme{Light: Colors{Accent: chosen}}.Resolve()

	return chosen, page.Light.Strong
}

// Problem is a choice that people could not read.
type Problem struct {
	Mode string `json:"mode"`
	// What is accent or text, and On is page or card.
	What  string  `json:"what"`
	On    string  `json:"on"`
	Ratio float64 `json:"ratio"`
	Needs float64 `json:"needs"`
}

// The colors of the product, as in frontend/src/embed/embed.css.
var ours = map[string]Shades{
	Light: {
		Page: "#ffffff", Surface: "#ffffff", Surface2: "#f3f5f9", Ink: "#1c2433", Ink2: "#3d4457", Muted: "#526176",
		Line: "#e2e8f0", Grid: "#edf1f7", Accent: "#1e55e8", Positive: "#166534", Warning: "#92400e", Negative: "#b91c1c",
	},
	Dark: {
		Page: "#151b28", Surface: "#151b28", Surface2: "#1c2536", Ink: "#e6eaf2", Ink2: "#b9c2d4", Muted: "#98a2b3",
		Line: "#2a3448", Grid: "#212b3f", Accent: "#7aa2ff", Positive: "#4ade80", Warning: "#fbbf24", Negative: "#f87171",
	},
}

// Resolve decides what was left open. The problems are only of what somebody chose: the rest
// is made to be read.
func (t Theme) Resolve() (Look, []Problem) {
	dark := t.Dark
	if dark.Accent == "" && t.Light.Accent != "" {
		card := or(dark.Card, ours[Dark].Surface)
		dark.Accent = readable(t.Light.Accent, "#ffffff", text, card, or(dark.Page, card))
	}
	look := Look{Mode: t.Mode, Radius: t.Radius, Spacing: t.Spacing, Palette: t.Palette}
	if !slices.Contains(Modes, look.Mode) {
		look.Mode = Auto
	}
	var problems, more []Problem
	look.Light, problems = t.Light.shades(Light)
	look.Dark, more = dark.shades(Dark)

	return look, append(problems, more...)
}

func (c Colors) shades(mode string) (Shades, []Problem) {
	s := ours[mode]
	painted := c.Card != "" || c.Page != "" || c.Text != ""
	s.Surface = or(c.Card, s.Surface)
	// A card alone colors what is behind it too, as in the product.
	s.Page, s.Ink, s.Accent = or(c.Page, s.Surface), or(c.Text, s.Ink), or(c.Accent, s.Accent)

	var problems []Problem
	check := func(what, color string, needs float64) {
		for _, under := range []struct{ name, color string }{{"card", s.Surface}, {"page", s.Page}} {
			if ratio := Contrast(color, under.color); ratio < needs {
				problems = append(problems, Problem{mode, what, under.name, math.Floor(ratio*10) / 10, needs})
			}
		}
	}
	check("text", s.Ink, text)
	check("accent", s.Accent, drawing)

	if painted {
		s.Surface2, s.Line, s.Grid = mix(s.Surface, s.Ink, .05), mix(s.Surface, s.Ink, .14), mix(s.Surface, s.Ink, .08)
		s.Ink2 = readable(mix(s.Ink, s.Surface, .15), s.Ink, text, s.Surface, s.Page)
		s.Muted = readable(mix(s.Ink, s.Surface, .35), s.Ink, text, s.Surface, s.Page)
		for _, signal := range []*string{&s.Positive, &s.Warning, &s.Negative} {
			*signal = readable(*signal, s.Ink, text, s.Surface)
		}
	}
	s.Strong = readable(s.Accent, s.Ink, text, s.Surface, s.Page)
	s.OnAccent = InkOver(s.Accent)

	return s, problems
}

func or(chosen, ours string) string {
	if IsColor(chosen) {
		return chosen
	}

	return ours
}
