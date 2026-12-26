package paper

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"io"
	"os"

	"github.com/pdfcpu/pdfcpu/pkg/api"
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
	if err := d.write("board.json", board); err != nil {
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
