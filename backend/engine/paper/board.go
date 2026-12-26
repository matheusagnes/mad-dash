package paper

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"io"
	"os"

	"github.com/pdfcpu/pdfcpu/pkg/api"

	"app/engine/font"
)

// Board is a dashboard, or a few of its cards.
type Board struct {
	Title    string    `json:"title"`
	Lang     string    `json:"lang"`
	Page     string    `json:"page"`  // "Page {page} of {pages}"
	About    []string  `json:"about"` // under the title: the date of the data, and the filters
	Scale    float64   `json:"scale"` // points for each pixel of the screen
	Sections []Section `json:"sections"`
	// Picture is for one page as large as what is in it, without a title.
	Picture bool `json:"picture"`
	// Upright is for what is read as a text: taller than wide, with larger letters.
	Upright bool  `json:"upright"`
	Brand   Brand `json:"brand"`
	// Files are the pictures that the places name.
	Files map[string][]byte `json:"-"`
	// Pictures are the files in the texts, with how much of the width of the text each one takes.
	Pictures map[string]float64 `json:"pictures"`
}

// Brand is of who the document is. Without anything it is as the product.
type Brand struct {
	Font *font.Font `json:"-"`
	Logo []byte     `json:"-"` // a PNG, a JPEG or an SVG
	// Accent is for what is drawn, and Strong is the same for a text.
	Accent string `json:"accent"`
	Strong string `json:"strong"`
}

// Section is a tab.
type Section struct {
	Title string `json:"title"`
	Place Place  `json:"place"`
}

type PlaceKind string

const (
	Card    PlaceKind = "card"
	Text    PlaceKind = "text"
	Image   PlaceKind = "image"
	Rows    PlaceKind = "rows"    // one under the other
	Columns PlaceKind = "columns" // side by side
	Blank   PlaceKind = "blank"
)

// Place is what goes somewhere: a card, a text, or other places.
type Place struct {
	Kind PlaceKind `json:"kind"`
	// Of rows and columns. Widths are the ones of the columns, in any unit.
	Parts  []Place `json:"parts"`
	Widths []int   `json:"widths"`
	// Of cards and texts.
	Title string `json:"title"`
	// Of a card, as package chart draws it. Long is for one that may go on in the next page.
	Unit    string         `json:"unit"`
	Pieces  jsontext.Value `json:"pieces"`
	Warning string         `json:"warning"`
	Long    bool           `json:"long"`
	// Of a text.
	Variant    string         `json:"variant"`
	Paragraphs jsontext.Value `json:"paragraphs"`
	URL        string         `json:"url"`
	Color      string         `json:"color"`
	Fill       string         `json:"fill"`
	// Of an image: its name in the files, and its size on the screen. The title says what is in it.
	File  string  `json:"file"`
	Width float64 `json:"width"`
	Spots []Spot  `json:"spots"`
}

// Spot is a number over an image, with its middle at a part of it from 0 to 1.
type Spot struct {
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	Label string  `json:"label"`
	Text  string  `json:"text"`
	Size  float64 `json:"size"` // of the letters, on the screen
	Ink   string  `json:"ink"`
	Fill  string  `json:"fill"`
}

// Board writes the document, and says how many pages it has.
func (p *Press) Board(ctx context.Context, board Board, to io.Writer) (pages int, err error) {
	err = p.at(ctx, func(ctx context.Context, d *desk) error {
		made := d.file("board.pdf")
		if err := d.board(ctx, board, made); err != nil {
			return err
		}
		if pages, err = api.PageCountFile(ctx, made); err != nil {
			return fmt.Errorf("paper: %w", err)
		}
		if pages > p.limits.Pages {
			return ErrTooLarge
		}

		return d.send(made, p.limits.Bytes, to)
	})

	return pages, err
}

// Picture draws the board as a PNG, for a message.
func (p *Press) Picture(ctx context.Context, board Board, to io.Writer) error {
	board.Picture = true

	return p.at(ctx, func(ctx context.Context, d *desk) error {
		made := d.file("board.png")
		if err := d.board(ctx, board, made, "--format", "png", "--ppi", "144"); err != nil {
			return err
		}

		return d.send(made, p.limits.Bytes, to)
	})
}

func (d *desk) board(ctx context.Context, board Board, to string, options ...string) error {
	board.Title = written(board.Title, 200)
	if err := d.letters(board.Brand.Font); err != nil {
		return err
	}
	if err := d.logo(board.Brand.Logo); err != nil {
		return err
	}
	for name, content := range board.Files {
		if err := d.keep(name, content); err != nil {
			return err
		}
	}
	shown := struct {
		Board
		Font    []string `json:"font"`
		HasLogo bool     `json:"logo"`
	}{board, names(board.Brand.Font), len(board.Brand.Logo) > 0}
	if err := d.write("board.json", shown); err != nil {
		return err
	}
	_, err := d.run(ctx, "compile", append(options, "board.typ", to)...)

	return err
}

func (d *desk) send(path string, most int64, to io.Writer) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("paper: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return fmt.Errorf("paper: %w", err)
	}
	if info.Size() > most {
		return ErrTooLarge
	}
	_, err = io.Copy(to, file)

	return err
}
