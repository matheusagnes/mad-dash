// Package chart draws the cards of the studio without a browser: the same code
// (frontend/src/server/charts.ts), in a JavaScript engine that is written in Go. A chart is
// SVG with the letters of package font, and the other cards are the simple pieces that
// package paper puts on a page.
package chart

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"regexp"
	"sync"
	"time"

	"github.com/dop251/goja"

	"app/engine/block"
	"app/engine/font"
	"app/engine/locale"
	"app/engine/places"
)

var (
	// ErrMissing says that the code of the frontend is not here.
	ErrMissing = errors.New("chart: the code that draws the cards is not installed")
	// ErrTooLarge is for a chart with too many points, or that takes too long.
	ErrTooLarge = errors.New("chart: there is too much to draw")
)

var hex = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// Limits keep one chart from holding the server.
type Limits struct {
	Points int // in one chart
	Time   time.Duration
	AtOnce int // charts that are drawn at the same time
}

// Painter draws cards. It may be used by many at once: the ones over the limit wait.
type Painter struct {
	program func() (*goja.Program, error)
	limits  Limits
	places  chan struct{}
	idle    chan *engine
}

// Dress is how an organization wants its charts. Without anything it is as the product.
type Dress struct {
	Font    *font.Font
	Palette []string // the first colors, from --c-1 on
	Formats locale.Formats
}

func (d *Dress) letters() *font.Font {
	if d.Font == nil {
		return font.Ours()
	}

	return d.Font
}

func (d *Dress) theme() map[string]string {
	theme := map[string]string{"--font-sans": d.letters().CSS()}
	for i, color := range d.Palette {
		// It goes into the drawing as it is.
		if hex.MatchString(color) {
			theme[fmt.Sprintf("--c-%d", i+1)] = color
		}
	}

	return theme
}

// Look is how a card is drawn.
type Look struct {
	Width  int
	Height int // 0 is what the studio gives to a chart
	Locale string
	Dress
	// Style is the one of its place in a dashboard, as the studio reads it.
	Style any
	// Cells are the most that its table may have, and Rest how many rows its table has that are
	// not in the block, or -1 when nobody counted them.
	Cells, Rest int
	// Name is the one of the widget, and With are the others that go in the same chart.
	Name string
	With []Other
}

// Other is a widget that is drawn with another one.
type Other struct {
	Name  string      `json:"name"`
	Block block.Block `json:"block"`
}

// Drawn is a card.
type Drawn struct {
	Pieces jsontext.Value `json:"pieces"`
	Title  string         `json:"title"` // its own, which may not be the name of the widget
	Unit   string         `json:"unit"`
	Cells  int            `json:"cells"` // of its table
}

// Asking are the words of a dashboard: its filters and its texts.
type Asking struct {
	Locale  string         `json:"locale"`
	Today   string         `json:"today"` // 2026-12-26, where the days of the organization begin
	Filters any            `json:"filters"`
	Values  map[string]any `json:"values"` // by the key of the filter
	Texts   []Text         `json:"texts"`
	// Figures are the numbers in the texts, by name. One that is not here has none for the reader.
	Figures map[string]string `json:"figures,omitzero"`
	// Conditions are the ones that somebody chose in a table: a list of label, type, op and value.
	Conditions any `json:"conditions,omitzero"`
	// Dress has the color of a callout.
	Dress `json:"-"`
}

type Text struct {
	Title string `json:"title"`
	Text  string `json:"text"`
	Tone  string `json:"tone,omitzero"`
	URL   string `json:"url,omitzero"`
}

// Words are what the reader sees of them.
type Words struct {
	// Filters are the ones in effect.
	Filters []Said       `json:"filters"`
	Texts   []Paragraphs `json:"texts"`
}

type Said struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type Paragraphs struct {
	Title      string         `json:"title"`
	Paragraphs jsontext.Value `json:"paragraphs"`
	URL        string         `json:"url"`
	Color      string         `json:"color"`
	Fill       string         `json:"fill"`
}

type engine struct {
	vm          *goja.Runtime
	font        *font.Font // of who asks now
	card, words goja.Callable
}

// Find looks for the file that the frontend makes for the server. It is only read when
// somebody asks for the first card.
func Find(path string, limits Limits) (*Painter, error) {
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return nil, ErrMissing
	}
	program := sync.OnceValues(func() (*goja.Program, error) {
		script, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}

		return goja.Compile("charts.js", string(script), false)
	})

	return &Painter{program: program, limits: limits, places: make(chan struct{}, limits.AtOnce), idle: make(chan *engine, limits.AtOnce)}, nil
}

func (p *Painter) start() (*engine, error) {
	program, err := p.program()
	if err != nil {
		return nil, fmt.Errorf("chart: %w", err)
	}
	vm := goja.New()
	e := &engine{vm: vm, font: font.Ours()}
	// The drawing ends when it returns: nothing waits for a clock.
	noop := func(goja.FunctionCall) goja.Value { return vm.ToValue(0) }
	err = errors.Join(
		vm.Set("textWidth", func(text, css string) float64 { return e.font.WidthCSS(text, css) }), vm.Set("utf8", func(text string) goja.Value { return vm.ToValue(vm.NewArrayBuffer([]byte(text))) }),
		vm.Set("setTimeout", noop), vm.Set("clearTimeout", noop),
	)
	if err != nil {
		return nil, fmt.Errorf("chart: %w", err)
	}
	if _, err := vm.RunString(`function TextEncoder() {} TextEncoder.prototype.encode = (text) => new Uint8Array(utf8(text))`); err != nil {
		return nil, fmt.Errorf("chart: %w", err)
	}
	if _, err := vm.RunProgram(program); err != nil {
		return nil, fmt.Errorf("chart: %w", err)
	}
	var isCard, isWords bool
	e.card, isCard = goja.AssertFunction(vm.Get("drawCard"))
	e.words, isWords = goja.AssertFunction(vm.Get("boardWords"))
	if !isCard || !isWords {
		return nil, errors.New("chart: the script is of another version")
	}

	return e, nil
}

// Card waits for its turn. A chart that is too large is ErrTooLarge, and does not disturb
// the others.
func (p *Painter) Card(ctx context.Context, b block.Block, look Look) (*Drawn, error) {
	var drawn struct {
		Drawn
		Refused string `json:"refused"`
	}
	var outlines jsontext.Value
	switch b := b.(type) {
	case *block.BrazilMap:
		outlines = outlinesOf(b.Region)
	case *block.PointsMap:
		outlines = outlinesOf(b.Region)
	}
	err := p.ask(ctx, look.letters(), func(e *engine) goja.Callable { return e.card }, map[string]any{
		"block": b, "style": look.Style, "width": look.Width, "height": look.Height, "locale": look.Locale, "theme": look.theme(), "formats": look.Formats,
		"maxPoints": p.limits.Points, "room": map[string]int{"cells": look.Cells, "rest": look.Rest},
		"outlines": outlines, "name": look.Name, "others": look.With,
	}, &drawn)
	if err == nil && drawn.Refused != "" {
		err = ErrTooLarge
	}
	if err != nil {
		return nil, err
	}

	return &drawn.Drawn, nil
}

// outlinesOf is nil for the states of Brazil, which the script has, and for a map of an
// organization, which is in its block.
func outlinesOf(region string) jsontext.Value {
	if known := places.Of(region); known != nil {
		return known.File
	}

	return nil
}

// Words says what a dashboard shows besides its cards.
func (p *Painter) Words(ctx context.Context, asking Asking) (*Words, error) {
	words := &Words{}

	return words, p.ask(ctx, asking.letters(), func(e *engine) goja.Callable { return e.words }, struct {
		Asking
		Theme   map[string]string `json:"theme"`
		Formats locale.Formats    `json:"formats"`
	}{asking, asking.theme(), asking.Dress.Formats}, words)
}

func (p *Painter) ask(ctx context.Context, letters *font.Font, which func(*engine) goja.Callable, question, answer any) error {
	asked, err := json.Marshal(question)
	if err != nil {
		return fmt.Errorf("chart: %w", err)
	}
	select {
	case p.places <- struct{}{}:
		defer func() { <-p.places }()
	case <-ctx.Done():
		return ctx.Err()
	}
	var e *engine
	select {
	case e = <-p.idle:
	default:
		if e, err = p.start(); err != nil {
			return err
		}
	}
	e.font = letters
	said, err := e.run(ctx, which(e), string(asked), p.limits.Time)
	if err != nil {
		return err // the engine stopped halfway, and nobody uses it again
	}
	p.idle <- e
	if err := json.Unmarshal([]byte(said), answer); err != nil {
		return fmt.Errorf("chart: %w", err)
	}

	return nil
}

func (e *engine) run(ctx context.Context, call goja.Callable, asked string, most time.Duration) (string, error) {
	limited, cancel := context.WithTimeoutCause(ctx, most, ErrTooLarge)
	defer cancel()
	stop := context.AfterFunc(limited, func() { e.vm.Interrupt(context.Cause(limited)) })
	defer stop()
	value, err := call(goja.Undefined(), e.vm.ToValue(asked))
	if err != nil {
		if limited.Err() != nil {
			return "", context.Cause(limited)
		}

		return "", fmt.Errorf("chart: %w", err)
	}
	if !stop() {
		return "", context.Cause(limited) // the interruption came late, and would stop the next one
	}

	return value.String(), nil
}
