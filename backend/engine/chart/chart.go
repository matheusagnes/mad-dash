// Package chart draws the charts of the studio without a browser: the same code
// (frontend/src/server/charts.ts), in a JavaScript engine that is written in Go. What it
// draws is SVG with the letters of package font.
package chart

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"github.com/dop251/goja"

	"app/engine/block"
	"app/engine/font"
)

var (
	// ErrNotAChart is for a block that is not drawn, as a table.
	ErrNotAChart = errors.New("chart: the block is not a chart")
	// ErrTooLarge is for a chart with too many points, or that takes too long.
	ErrTooLarge = errors.New("chart: there is too much to draw")
)

// Limits keep one chart from holding the server.
type Limits struct {
	Points int // in one chart
	Time   time.Duration
	AtOnce int // charts that are drawn at the same time
}

// Painter draws charts. It may be used by many at once: the ones over the limit wait.
type Painter struct {
	program *goja.Program
	limits  Limits
	places  chan struct{}
	idle    chan *engine
}

// Look is how a chart is drawn.
type Look struct {
	Width  int
	Height int // 0 is what the studio gives to the chart
	Locale string
	// Palette are the colors of the organization, and may be empty.
	Palette []string
}

// Image is a chart that was drawn.
type Image struct {
	SVG           string
	Width, Height int
}

type engine struct {
	vm   *goja.Runtime
	draw goja.Callable
}

// New takes the file that the frontend makes for the server.
func New(script string, limits Limits) (*Painter, error) {
	program, err := goja.Compile("charts.js", script, false)
	if err != nil {
		return nil, fmt.Errorf("chart: %w", err)
	}
	p := &Painter{program: program, limits: limits, places: make(chan struct{}, limits.AtOnce), idle: make(chan *engine, limits.AtOnce)}
	e, err := p.start()
	if err != nil {
		return nil, err
	}
	p.idle <- e

	return p, nil
}

func (p *Painter) start() (*engine, error) {
	vm := goja.New()
	// The drawing ends when it returns: nothing waits for a clock.
	noop := func(goja.FunctionCall) goja.Value { return vm.ToValue(0) }
	err := errors.Join(
		vm.Set("textWidth", font.WidthCSS), vm.Set("utf8", func(text string) goja.Value { return vm.ToValue(vm.NewArrayBuffer([]byte(text))) }),
		vm.Set("setTimeout", noop), vm.Set("clearTimeout", noop),
	)
	if err != nil {
		return nil, fmt.Errorf("chart: %w", err)
	}
	if _, err := vm.RunString(`function TextEncoder() {} TextEncoder.prototype.encode = (text) => new Uint8Array(utf8(text))`); err != nil {
		return nil, fmt.Errorf("chart: %w", err)
	}
	if _, err := vm.RunProgram(p.program); err != nil {
		return nil, fmt.Errorf("chart: %w", err)
	}
	draw, ok := goja.AssertFunction(vm.Get("drawChart"))
	if !ok {
		return nil, errors.New("chart: the script has no drawChart")
	}

	return &engine{vm, draw}, nil
}

// Draw waits for its turn. A chart that is too large is ErrTooLarge, and does not disturb
// the others.
func (p *Painter) Draw(ctx context.Context, b block.Block, look Look) (*Image, error) {
	theme := map[string]string{"--font-sans": font.Family}
	for i, color := range look.Palette {
		theme[fmt.Sprintf("--c-%d", i+1)] = color
	}
	asked, err := json.Marshal(map[string]any{
		"block": b, "width": look.Width, "height": look.Height, "locale": look.Locale, "theme": theme, "maxPoints": p.limits.Points,
	})
	if err != nil {
		return nil, fmt.Errorf("chart: %w", err)
	}

	select {
	case p.places <- struct{}{}:
		defer func() { <-p.places }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	var e *engine
	select {
	case e = <-p.idle:
	default:
		if e, err = p.start(); err != nil {
			return nil, err
		}
	}
	answer, err := e.run(ctx, string(asked), p.limits.Time)
	if err != nil {
		return nil, err // the engine stopped halfway, and nobody uses it again
	}
	p.idle <- e

	var drawn struct {
		SVG     string `json:"svg"`
		Height  int    `json:"height"`
		Refused string `json:"refused"`
	}
	if err := json.Unmarshal([]byte(answer), &drawn); err != nil {
		return nil, fmt.Errorf("chart: %w", err)
	}
	switch drawn.Refused {
	case "":
		return &Image{SVG: drawn.SVG, Width: look.Width, Height: drawn.Height}, nil
	case "not_a_chart":
		return nil, ErrNotAChart
	default:
		return nil, ErrTooLarge
	}
}

func (e *engine) run(ctx context.Context, asked string, most time.Duration) (string, error) {
	limited, cancel := context.WithTimeoutCause(ctx, most, ErrTooLarge)
	defer cancel()
	stop := context.AfterFunc(limited, func() { e.vm.Interrupt(context.Cause(limited)) })
	defer stop()
	value, err := e.draw(goja.Undefined(), e.vm.ToValue(asked))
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
