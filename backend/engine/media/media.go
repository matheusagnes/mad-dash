// Package media lets in the pictures and the fonts that people send, by what they are and not
// by what their names say. What comes out has only what is needed to be seen.
package media

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"

	"app/engine/failure"
)

// Types that come out.
const (
	PNG  = "image/png"
	JPEG = "image/jpeg"
	SVG  = "image/svg+xml"
	TTF  = "font/ttf"
	OTF  = "font/otf"
)

// A small file may open into a picture that fills the memory.
const (
	maxSide   = 6000
	maxPixels = 16 << 20
)

// File is what came in, cleaned.
type File struct {
	Type          string
	Width, Height int    // in pixels, zero for a font
	Name          string // of the family of a font
	Content       []byte
}

func refuse(reason, message string) error {
	return failure.New(failure.Invalid, message, failure.Details("field", "file", "reason", reason))
}

// Picture reads a PNG, a JPEG or an SVG.
func Picture(content []byte) (*File, error) {
	switch {
	case bytes.HasPrefix(content, []byte("\x89PNG\r\n\x1a\n")):
		return raster(content, PNG)
	case bytes.HasPrefix(content, []byte("\xff\xd8\xff")):
		return raster(content, JPEG)
	case bytes.Contains(content[:min(len(content), 4096)], []byte("<svg")):
		return drawing(content)
	}

	return nil, refuse("type", "The file is not a PNG, a JPEG or an SVG.")
}

// raster draws the picture again. The place where a photo was taken stays behind, and so does
// anything that somebody hid after the picture.
func raster(content []byte, kind string) (*File, error) {
	broken := refuse("broken", "The picture cannot be read.")
	size, _, err := image.DecodeConfig(bytes.NewReader(content))
	if err != nil || size.Width < 1 || size.Height < 1 {
		return nil, broken
	}
	if size.Width > maxSide || size.Height > maxSide || size.Width*size.Height > maxPixels {
		return nil, refuse("pixels", "The picture has too many pixels.")
	}
	picture, _, err := image.Decode(bytes.NewReader(content))
	if err != nil {
		return nil, broken
	}
	var again bytes.Buffer
	if kind == JPEG {
		err = jpeg.Encode(&again, picture, &jpeg.Options{Quality: 90})
	} else {
		err = (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&again, picture)
	}

	return &File{Type: kind, Width: size.Width, Height: size.Height, Content: again.Bytes()}, err
}
