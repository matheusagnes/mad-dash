package paper

import (
	"context"
	"fmt"
	"io"

	"github.com/pdfcpu/pdfcpu/pkg/api"
)

// Labels are sheets of them. Sizes are in millimeters, and the one of the letters in points.
type Labels struct {
	Title   string  `json:"title"`
	Paper   string  `json:"paper"` // empty for a page as large as a label
	Columns int     `json:"columns"`
	Rows    int     `json:"rows"`
	Width   float64 `json:"width"`
	Height  float64 `json:"height"`
	Top     float64 `json:"top"`
	Left    float64 `json:"left"`
	GapX    float64 `json:"gapX"`
	GapY    float64 `json:"gapY"`
	Size    float64 `json:"size"`
	Center  bool    `json:"center"`
	Border  bool    `json:"border"`
	Wide    bool    `json:"wide"` // the code goes below the text, and not at its side
	Labels  []Label `json:"labels"`
}

type Label struct {
	Lines []string `json:"lines"`
	Code  string   `json:"code"` // an SVG, made here
}

// Labels makes a PDF of them.
func (p *Press) Labels(ctx context.Context, labels Labels, to io.Writer) (pages int, err error) {
	each := labels.Columns * labels.Rows
	if pages = (len(labels.Labels) + each - 1) / each; pages > p.limits.Pages {
		return pages, ErrTooLarge
	}
	err = p.at(ctx, func(ctx context.Context, d *desk) error {
		if err := d.write("labels.json", labels); err != nil {
			return err
		}
		made := d.file("labels.pdf")
		if _, err := d.run(ctx, "compile", "labels.typ", made); err != nil {
			return err
		}
		if pages, err = api.PageCountFile(ctx, made); err != nil {
			return fmt.Errorf("paper: %w", err)
		}

		return d.send(made, p.limits.Bytes, to)
	})

	return pages, err
}
