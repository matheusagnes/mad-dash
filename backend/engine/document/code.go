package document

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"strings"

	"github.com/boombuler/barcode"
	"github.com/boombuler/barcode/code128"
	"github.com/boombuler/barcode/ean"
	"github.com/boombuler/barcode/qr"
)

// Code is what a machine reads in a picture.
type Code string

const (
	QR  Code = "qr"
	Bar Code = "barcode" // an EAN-13 when that is what the number is, or else a Code 128
)

var Codes = []Code{QR, Bar}

// bars are the dark modules of a code.
func (c Code) bars(value string) (image.Image, bool) {
	var made barcode.Barcode
	var err error
	switch {
	case value == "":
		return nil, false
	case c == QR:
		made, err = qr.Encode(value, qr.M, qr.Auto)
	case len(value) == 13 && strings.Trim(value, "0123456789") == "":
		if made, err = ean.Encode(value); err == nil {
			break
		}

		fallthrough // the last digit is not the one of an EAN
	default:
		made, err = code128.Encode(value)
	}

	return made, err == nil
}

// quiet is the blank space that a reader needs around a code, in modules.
func (c Code) quiet() int {
	if c == QR {
		return 4
	}

	return 10
}

// PNG is the picture of a value, and its width over its height. It is not ok when the value does
// not fit in a code, or has letters that it cannot have.
func (c Code) PNG(value string) (content []byte, ratio float64, ok bool) {
	bars, ok := c.bars(value)
	if !ok {
		return nil, 0, false
	}
	const each = 6 // pixels of a module
	quiet, size := c.quiet(), bars.Bounds().Size()
	width := (size.X + 2*quiet) * each
	height := width
	if c != QR {
		height = width / 3
	}
	picture := image.NewGray(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			at, down := x/each-quiet, 0
			if c == QR {
				down = y/each - quiet
			}
			shade := uint8(0xff)
			if at >= 0 && at < size.X && down >= 0 && down < size.Y {
				if dark, _, _, _ := bars.At(bars.Bounds().Min.X+at, bars.Bounds().Min.Y+down).RGBA(); dark == 0 {
					shade = 0
				}
			}
			picture.Pix[y*picture.Stride+x] = shade
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, picture); err != nil {
		return nil, 0, false
	}

	return b.Bytes(), float64(width) / float64(height), true
}

// SVG is the same as a drawing, for paper. A barcode takes the shape of its place.
func (c Code) SVG(value string) (drawing string, ok bool) {
	bars, ok := c.bars(value)
	if !ok {
		return "", false
	}
	quiet, size := c.quiet(), bars.Bounds().Size()
	above, stretch := quiet, ""
	if c != QR {
		size.Y, above, stretch = 1, 0, ` preserveAspectRatio="none"`
	}
	var path strings.Builder
	for y := range size.Y {
		for x := 0; x < size.X; x++ {
			from := x
			for x < size.X {
				if dark, _, _, _ := bars.At(bars.Bounds().Min.X+x, bars.Bounds().Min.Y+y).RGBA(); dark != 0 {
					break
				}
				x++
			}
			if x > from {
				fmt.Fprintf(&path, "M%d %dh%dv1h-%[3]dz", from+quiet, y+above, x-from)
			}
		}
	}

	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d"%s shape-rendering="crispEdges"><path d="%s"/></svg>`,
		size.X+2*quiet, size.Y+2*above, stretch, path.String()), true
}

// pictureSize is the width of a PNG over its height, or 0.
func pictureSize(content []byte) float64 {
	read, err := png.DecodeConfig(bytes.NewReader(content))
	if err != nil || read.Height == 0 {
		return 0
	}

	return float64(read.Width) / float64(read.Height)
}
