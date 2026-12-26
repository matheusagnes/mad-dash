package paper

import (
	"bytes"
	"cmp"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"image/png"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"golang.org/x/image/font/gofont/gomono"
)

const evil = `<img src=x onerror=alert(1)> #strong[a] $x$ \\u{41}`

func boardOf(rows int) Board {
	quoted, _ := jsontext.AppendQuote(nil, evil)
	table := fmt.Sprintf(`{"kind":"table","widths":[5,3],"header":[[{"text":"a","tall":2},{"text":"b","right":true}],[{"text":"c"}]],"rows":[%s]}`,
		strings.TrimPrefix(strings.Repeat(fmt.Sprintf(`,[{"text":%s,"sign":{"text":"✓","color":"#166534"}},{"text":"5","right":true,"fill":"#eeeeee","bar":{"from":0.2,"to":1,"color":"#3565e8"}}]`, quoted), rows), ","))
	pieces := jsontext.Value(fmt.Sprintf(`[{"kind":"image","width":300,"height":100,"svg":"<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"300\" height=\"100\"><text x=\"5\" y=\"50\" font-family=\"Inter\">a</text></svg>"},`+
		`{"kind":"figures","columns":2,"boxed":true,"items":[{"label":"a","value":%s,"lines":[{"text":"b","fill":"#eeeeee"}]}]},{"kind":"words","words":{"text":%[1]s}},%s]`, quoted, table))
	paragraphs := jsontext.Value(fmt.Sprintf(`[{"kind":"heading","level":6,"runs":[{"text":%s}]},{"kind":"list","isOrdered":true,"items":[[{"text":"a","code":true}]]},{"kind":"list","isOrdered":false,"items":[]},`+
		`{"kind":"rule"},{"kind":"quote","runs":[]},{"kind":"text","runs":[{"text":"a","bold":true,"italic":true,"href":"https://example.com"}]}]`, quoted))
	card := Place{Kind: Card, Title: evil, Unit: "R$", Pieces: pieces, Warning: evil, Long: rows > 20}
	refused := Place{Kind: Card, Warning: "no"} // nothing of it was drawn
	note := Place{Kind: Text, Title: evil, Paragraphs: paragraphs, URL: "https://example.com", Color: "#92400e", Fill: "#ffffff"}
	callout, heading := note, note
	callout.Variant, heading.Variant = "callout", "heading"

	return Board{
		Title: evil, Lang: "pt", Page: "Página {page} de {pages}", About: []string{evil}, Scale: 0.6,
		Sections: []Section{
			{"", Place{Kind: Rows, Parts: []Place{heading, {Kind: Columns, Widths: []int{8, 2, 2}, Parts: []Place{card, refused, {Kind: Blank}}}, callout, note}}},
			{evil, card},
		},
	}
}

func TestABoard(t *testing.T) {
	p := press(t, usual)
	var few, many bytes.Buffer
	pages, err := p.Board(t.Context(), boardOf(3), &few)
	if err != nil {
		t.Fatal(err)
	}
	if pages != 3 { // the first section does not fit in one
		t.Errorf("%d pages for two sections", pages)
	}
	if found, err := api.PageCount(t.Context(), bytes.NewReader(few.Bytes()), nil); err != nil || found != pages {
		t.Errorf("the file has %d: %v", found, err)
	}
	if pages, err = p.Board(t.Context(), boardOf(250), &many); err != nil || pages < 8 {
		t.Errorf("a long table has %d pages: %v", pages, err)
	}

	upright := boardOf(3)
	upright.Upright = true
	var text bytes.Buffer
	if _, err := p.Board(t.Context(), upright, &text); err != nil {
		t.Fatal(err)
	}
	if sizes, err := api.PageDims(t.Context(), bytes.NewReader(text.Bytes()), nil); err != nil || sizes[0].Width >= sizes[0].Height {
		t.Errorf("a text is on pages of %v: %v", sizes, err)
	}

	var picture bytes.Buffer
	one := boardOf(3)
	one.Sections = one.Sections[:1]
	if err := p.Picture(t.Context(), one, &picture); err != nil {
		t.Fatal(err)
	}
	if size, err := png.DecodeConfig(&picture); err != nil || size.Width != 960 || size.Height < 300 {
		t.Errorf("the picture is %+v: %v", size, err)
	}

	small := usual
	small.Pages = 1
	if _, err := press(t, small).Board(t.Context(), boardOf(3), &few); !errors.Is(err, ErrTooLarge) {
		t.Errorf("too many pages: %v", err)
	}
	small = usual
	small.Bytes = 100
	if _, err := press(t, small).Board(t.Context(), boardOf(3), &few); !errors.Is(err, ErrTooLarge) {
		t.Errorf("too many bytes: %v", err)
	}
}

func TestATitleStaysWithWhatFollowsIt(t *testing.T) {
	link := func(kind string, i int) string { return fmt.Sprintf("https://example.com/%s/%d", kind, i) }
	var parts []Place
	const titles = 60
	for i := range titles {
		// The card is as tall as its words, and its link is in the first of them.
		words := jsontext.Value(fmt.Sprintf(`[{"kind":"text","runs":[{"text":"a","href":%q}%s]}]`, link("card", i), strings.Repeat(`,{"text":" several words of a card"}`, i%9*12)))
		title := Place{Kind: Text, Variant: "heading", Title: "Title", URL: link("title", i)}
		card := Place{Kind: Text, Variant: "callout", Paragraphs: words, Color: "#92400e", Fill: "#ffffff"}
		alone := func(it Place) Place {
			return Place{Kind: Columns, Widths: []int{8, 4}, Parts: []Place{it, {Kind: Blank}}}
		}
		parts = append(parts, alone(title), alone(card))
	}
	var made bytes.Buffer
	if _, err := press(t, usual).Board(t.Context(), Board{Title: "a", Lang: "en", Page: "{page}", Scale: 0.6, Sections: []Section{{Place: Place{Kind: Rows, Parts: parts}}}}, &made); err != nil {
		t.Fatal(err)
	}
	pages, err := api.Annotations(t.Context(), bytes.NewReader(made.Bytes()), nil, nil)
	if err != nil || len(pages) < 3 {
		t.Fatal(len(pages), err)
	}
	at := map[string]int{}
	for page, notes := range pages {
		for _, note := range notes[model.AnnLink].Map {
			address := note.(model.LinkAnnotation).URI
			at[address] = min(page, cmp.Or(at[address], page))
		}
	}
	for i := range titles {
		if title, card := at[link("title", i)], at[link("card", i)]; title == 0 || title != card {
			t.Errorf("the title %d is on the page %d and its card on the page %d", i, title, card)
		}
	}
}

func TestABoardOfABrand(t *testing.T) {
	p := press(t, usual)
	letters, err := p.Font(t.Context(), gomono.TTF)
	if err != nil {
		t.Fatal(err)
	}
	if letters.Family != "Go Mono" {
		t.Errorf("the program knows it as %q", letters.Family)
	}
	if _, err := p.Font(t.Context(), []byte("\x00\x01\x00\x00 no font")); !errors.Is(err, ErrFont) {
		t.Errorf("a broken font: %v", err)
	}

	var plain, branded bytes.Buffer
	board := boardOf(3)
	if _, err := p.Board(t.Context(), board, &plain); err != nil {
		t.Fatal(err)
	}
	drawing := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="400" height="20"><rect width="400" height="20" fill="#0f766e"/></svg>`)
	board.Brand = Brand{Font: letters, Logo: drawing, Accent: "#c2410c", Strong: "#9a3412"}
	board.Files = map[string][]byte{"picture-1": drawing}
	board.Sections = append(board.Sections, Section{Place: Place{Kind: Rows, Parts: []Place{
		{Kind: Image, File: "picture-1", Title: evil, URL: "https://example.com", Width: 400}, {Kind: Image, File: "picture-1", Width: 9000},
	}}})
	if _, err := p.Board(t.Context(), board, &branded); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(plain.Bytes(), []byte("GoMono")) || !bytes.Contains(branded.Bytes(), []byte("GoMono")) {
		t.Error("the font is not the one of the brand")
	}
}
