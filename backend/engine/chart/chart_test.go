package chart

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"app/engine/block"
)

// script is what `npm run build:charts` made.
func script(t testing.TB) string {
	t.Helper()
	text, err := os.ReadFile("../../../frontend/dist/server/charts.js")
	if err != nil {
		if os.Getenv("MD_TEST_CHARTS") != "" {
			t.Fatal(err)
		}
		t.Skip("run `npm run build:charts` in frontend first")
	}

	return string(text)
}

func open(t testing.TB, limits Limits) *Painter {
	t.Helper()
	p, err := New(script(t), limits)
	if err != nil {
		t.Fatal(err)
	}

	return p
}

var usual = Limits{Points: 10_000, Time: time.Minute, AtOnce: 2}

// written is a block as the studio receives it.
type written struct {
	block.Header
	text string
}

func (w written) MarshalJSONTo(to *jsontext.Encoder) error {
	return to.WriteValue(jsontext.Value(w.text))
}

const (
	evil   = `<img src=x onerror=alert(1)>`
	series = `"series":[{"name":"Vendas","color":"var(--c-1)","values":[1500.5,2500],"points":[1500.5,2500]},{"name":"<img src=x onerror=alert(1)>","values":[1,2],"points":[1,2]}]`
	nodes  = `"nodes":[{"label":"Ação","value":5,"children":[{"label":"São Paulo","value":5}]},{"label":"<img src=x onerror=alert(1)>","value":3}]`
)

// charts has one of each kind, and a text that has to be in it.
var charts = map[string]struct{ body, says string }{
	"bar":       {`"data":[{"label":"2026-01-01","value":1234567.8},{"label":"<img src=x onerror=alert(1)>","value":5}],"labelFormat":{"kind":"date","date":"month"}`, "jan 2026"},
	"bars":      {`"categories":["Ação","b"],` + series, "Ação"},
	"line":      {`"xLabels":["2026-01-01","2026-02-01"],"events":[{"id":"1","x":1,"date":"2026-02-05","allDay":true,"title":"Black Friday"}],` + series, "Black Friday"},
	"area":      {`"xLabels":["a","b"],` + series, "Vendas"},
	"combo":     {`"categories":["a","b"],"bars":[{"name":"Vendas","values":[1,2]}],"lines":[{"name":"Meta","points":[1,2]}]`, "Meta"},
	"donut":     {`"data":[{"label":"Ação","value":5},{"label":"<img src=x onerror=alert(1)>","value":2}]`, "Ação"},
	"pie":       {`"data":[{"label":"Ação","value":5},{"label":"b","value":2}]`, "Ação"},
	"gauge":     {`"value":1500,"max":2000,"label":"Meta"`, "Meta"},
	"funnel":    {`"steps":[{"label":"Visita","value":9},{"label":"Compra","value":2}]`, "Visita"},
	"scatter":   {`"points":[{"x":1,"y":2,"label":"p"}],"xLabel":"Preço","yLabel":"Vendas"`, "Preço"},
	"heatmap":   {`"xLabels":["a","b"],"yLabels":["Ação"],"values":[[5,7]],"shades":[[{"strength":0.5},{"strength":1}]]`, "Ação"},
	"calendar":  {`"days":[{"date":"2026-01-05","value":3,"shade":{"strength":1}}]`, "jan"},
	"waterfall": {`"total":5,"totalLabel":"Total geral","steps":[{"label":"a","value":5,"from":0,"to":5,"tone":"pos"}]`, "Total geral"},
	"radar":     {`"categories":["Ação","b","c"],"max":9,"series":[{"name":"x","values":[5,7,1],"points":[5,7,1]}]`, "Ação"},
	"treemap":   {nodes, "São Paulo"},
	"sunburst":  {nodes, "Ação"},
	"sankey":    {`"links":[{"from":"Loja","to":"Caixa","value":5}]`, "Loja"},
	"boxplot":   {`"boxes":[{"label":"Ação","low":1,"q1":2,"median":3,"q3":4,"high":5,"count":9,"outliers":[8]}]`, "Ação"},
}

func of(kind, body string) block.Block {
	return written{text: fmt.Sprintf(`{"type":%q,"showValues":true,%s}`, kind, body)}
}

func TestEveryChart(t *testing.T) {
	p := open(t, usual)
	for kind, chart := range charts {
		t.Run(kind, func(t *testing.T) {
			image, err := p.Draw(t.Context(), of(kind, chart.body), Look{Width: 640, Locale: "pt-BR", Palette: []string{"#123456"}})
			if err != nil {
				t.Fatal(err)
			}
			if image.Width != 640 || image.Height < 100 {
				t.Errorf("it is %d by %d", image.Width, image.Height)
			}
			if said := texts(t, image.SVG); !strings.Contains(said, chart.says) || strings.Contains(chart.body, evil) && !strings.Contains(said, "<img src=x") && kind != "treemap" && kind != "sunburst" {
				t.Errorf("no %q in %q", chart.says, said)
			}
			if kind == "line" && !strings.Contains(image.SVG, "#123456") {
				t.Error("the colors are not the ones of the organization")
			}
			if !strings.Contains(image.SVG, "Inter") && strings.Contains(image.SVG, "<text") {
				t.Error("the letters are of another font")
			}
		})
	}
	image, err := p.Draw(t.Context(), of("bar", `"data":[{"label":"a","value":1234567.8}],"format":{"kind":"currency","currency":"BRL"}`), Look{Width: 640, Height: 200, Locale: "es", Palette: []string{"#123456"}})
	if err != nil {
		t.Fatal(err)
	}
	// The versions of Node do not agree on the space before the currency.
	if said := strings.ReplaceAll(texts(t, image.SVG), "\u00a0", ""); !strings.Contains(strings.ReplaceAll(said, " ", ""), "1,2MBRL") || image.Height != 200 {
		t.Errorf("got %d %s", image.Height, image.SVG)
	}
}

// texts reads the SVG as strict XML, which has no element that a chart does not draw.
func texts(t *testing.T, svg string) string {
	t.Helper()
	var said strings.Builder
	var in string
	for decoder := xml.NewDecoder(strings.NewReader(svg)); ; {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return said.String()
		}
		if err != nil {
			t.Fatal(err)
		}
		switch token := token.(type) {
		case xml.StartElement:
			in = token.Name.Local
			switch in {
			case "svg", "g", "rect", "path", "text", "style", "defs", "clipPath", "polyline", "polygon", "circle", "line", "tspan", "linearGradient", "stop":
			default:
				t.Errorf("the chart has <%s>", in)
			}
		case xml.CharData:
			if in == "text" {
				said.Write(token)
				said.WriteByte('\n')
			}
		}
	}
}

func scattered(points int) block.Block {
	var body strings.Builder
	for i := range points {
		fmt.Fprintf(&body, `,{"x":%d,"y":%d}`, i, i*i%997)
	}

	return of("scatter", `"points":[`+strings.TrimPrefix(body.String(), ",")+`]`)
}

func TestOneChartDoesNotHoldTheServer(t *testing.T) {
	p := open(t, Limits{Points: 3000, Time: time.Minute, AtOnce: 1})
	small := of("pie", charts["pie"].body)
	look := Look{Width: 640, Locale: "en"}
	draw := func(ctx context.Context, b block.Block) error {
		_, err := p.Draw(ctx, b, look)

		return err
	}

	if err := draw(t.Context(), scattered(3001)); !errors.Is(err, ErrTooLarge) {
		t.Errorf("too many points: %v", err)
	}
	p.limits.Time = time.Millisecond
	if err := draw(t.Context(), scattered(3000)); !errors.Is(err, ErrTooLarge) {
		t.Errorf("too much time: %v", err)
	}
	p.limits.Time = time.Minute
	if err := draw(t.Context(), of("table", `"rows":[]`)); !errors.Is(err, ErrNotAChart) {
		t.Errorf("a table: %v", err)
	}
	if err := draw(t.Context(), of("line", `"xLabels":null`)); err == nil {
		t.Error("a chart without anything was drawn")
	}
	// None of them left something behind for the next one.
	if err := draw(t.Context(), small); err != nil {
		t.Error(err)
	}

	// Who waits for a place may give up.
	p.places <- struct{}{}
	waiting, cancel := context.WithTimeout(t.Context(), time.Millisecond)
	defer cancel()
	if err := draw(waiting, small); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("it did not wait: %v", err)
	}
	<-p.places
}

func TestManyAtOnce(t *testing.T) {
	p := open(t, usual)
	want, err := p.Draw(t.Context(), of("pie", charts["pie"].body), Look{Width: 300, Locale: "en"})
	if err != nil {
		t.Fatal(err)
	}
	var all sync.WaitGroup
	for range 8 {
		all.Go(func() {
			got, err := p.Draw(t.Context(), of("pie", charts["pie"].body), Look{Width: 300, Locale: "en"})
			if err != nil || texts(t, got.SVG) != texts(t, want.SVG) {
				t.Errorf("another chart: %v", err)
			}
		})
	}
	all.Wait()
}

func BenchmarkDraw(b *testing.B) {
	p := open(b, usual)
	line, _ := json.Marshal(make([]float64, 1000))
	many := of("line", fmt.Sprintf(`"xLabels":%s,"series":[{"name":"a","points":%s}]`, line, line))
	for name, block := range map[string]block.Block{
		"bar": of("bar", charts["bar"].body), "line-1000": many, "scatter-1000": scattered(1000), "scatter-5000": scattered(5000),
	} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := p.Draw(b.Context(), block, Look{Width: 640, Locale: "pt-BR"}); err != nil {
					b.Fatal(err)
				}
			}
			var memory runtime.MemStats
			runtime.ReadMemStats(&memory)
			b.ReportMetric(float64(memory.HeapInuse>>20), "MB-heap")
		})
	}
}
