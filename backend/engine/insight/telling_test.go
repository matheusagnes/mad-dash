package insight

import (
	"maps"
	"strings"
	"testing"

	"app/engine/block"
	"app/engine/locale"
	"app/engine/model"
)

func revenue(points ...float64) Answer {
	labels := []string{"2026-01", "2026-02", "2026-03"}[:len(points)]

	return Answer{Block: &block.Line{XLabels: labels, Series: []block.PointSeries{
		{Name: "Revenue", Points: points, Format: &model.Format{Kind: "currency", Currency: "BRL"}},
	}}}
}

func TestTheFiguresOfAChartAreWrittenForItsReader(t *testing.T) {
	told := FiguresOf(revenue(100, 80, 150.5), locale.Of("pt-BR"), 3, 2)
	if len(told) != 1 || told[0].Metric != "Revenue" {
		t.Fatalf("got %+v", told)
	}
	want := map[string]string{
		"s1.name": "Revenue", "s1.total": "R$\u00a0330,50", "s1.max": "R$\u00a0150,50", "s1.min": "R$\u00a080,00",
		"s1.first": "R$\u00a0100,00", "s1.last": "R$\u00a0150,50", "s1.change": "R$\u00a050,50", "s1.change.percent": "50,5%",
		"s1.p1": "R$\u00a080,00", "s1.p2": "R$\u00a0150,50",
	}
	for name, text := range want {
		if got := told[0].Figures[name]; got != text {
			t.Errorf("%s: got %q, want %q", name, got, text)
		}
	}
	if at := told[0].Figures["s1.max.at"]; at == "" || at == "2026-03" {
		t.Errorf("the month of the largest is %q", at)
	}

	cut := revenue(100, 80, 150.5)
	cut.Truncated = true
	for name := range FiguresOf(cut, locale.Of("en"), 3, 2)[0].Figures {
		if strings.HasPrefix(name, "s1.total") || strings.HasPrefix(name, "s1.max") || strings.HasPrefix(name, "s1.average") {
			t.Errorf("%s is of rows that were left out", name)
		}
	}
	// A filter may leave one month, and a text about the total still has it. A card with one number has none.
	if one := FiguresOf(revenue(7), locale.Of("en"), 3, 2)[0].Figures; one["s1.value"] == "" || one["s1.total"] != one["s1.value"] || one["s1.max"] != one["s1.value"] {
		t.Errorf("got %v", one)
	}
	card := Answer{Block: &block.KPIs{Items: []block.KPI{{Label: "Revenue", Value: "7"}}}}
	if one := FiguresOf(card, locale.Of("en"), 3, 2)[0].Figures; one["s1.value"] != "7" || one["s1.total"] != "" {
		t.Errorf("got %v", one)
	}
}

func TestATextOnlyHasTheNumbersOfItsChart(t *testing.T) {
	figures := Figures{"s1.total": "R$ 10", "s1.max.at": "mar/2026"}
	got, err := Tell(" It made {{s1.total}}, most in {{ s1.max.at }}. ", figures)
	if err != nil || got != "It made R$ 10, most in mar/2026." {
		t.Errorf("got %q, %v", got, err)
	}
	for _, text := range []string{
		"It made 10.", "It grew by 12%", "Half: ½", "In ２０２６", "{{s1.total}} of 3", "It made {{s2.total}}", "It made {{s1.total}", "See https://example.com",
		"[here](javascript:alert)", "٣ stores",
	} {
		if got, err := Tell(text, figures); err == nil {
			t.Errorf("%q was taken as %q", text, got)
		}
	}
	for _, text := range []string{
		"It made twice as much", "Half of it is in the south", "Três vezes mais", "Um terço das vendas", "As vendas dobraram.", "Mais de mil pedidos", "Cresceu cem por cento",
		"El doble que antes", "La facturación se duplicó", "Un cuarto del total", "It sold ten times more", "MILHÕES em vendas",
	} {
		if got, err := Tell(text, figures); err == nil {
			t.Errorf("%q was taken as %q", text, got)
		}
	}
	for _, text := range []string{
		"The two regions grew", "One of them leads", "A família comprou mais", "Milena vende mais", "O último trimestre foi melhor", "The last quarter was better", "Miles driven went up",
	} {
		if _, err := Tell(text, figures); err != nil {
			t.Errorf("%q: %v", text, err)
		}
	}
	// What is in the data may be called anything.
	if got, err := Tell("{{s1.name}} leads", Figures{"s1.name": "Mil Cores"}); err != nil || got != "Mil Cores leads" {
		t.Errorf("got %q, %v", got, err)
	}
	// A figure is never read again as a name.
	if got, err := Tell("{{a}}", Figures{"a": "{{b}}", "b": "secret"}); err != nil || got != "{{b}}" {
		t.Errorf("got %q, %v", got, err)
	}
	if under := figures.Under("c1"); !maps.Equal(under, Figures{"c1.s1.total": "R$ 10", "c1.s1.max.at": "mar/2026"}) {
		t.Errorf("got %v", under)
	}
}
