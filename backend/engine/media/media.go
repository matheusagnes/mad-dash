// Package media lets in the pictures and the fonts that people send, by what they are and not
// by what their names say. What comes out has only what is needed to be seen.
package media

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/jpeg"
	"image/png"

	"golang.org/x/image/draw"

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

// longest is how many pixels the networks show at most, and more.
const longest = 2560

// Photo makes any picture into the JPEG that all the networks take: standing up, without what is
// clear and not larger than they show.
func Photo(content []byte) (*File, error) {
	broken := refuse("broken", "The picture cannot be read.")
	size, kind, err := image.DecodeConfig(bytes.NewReader(content))
	if err != nil || kind != "png" && kind != "jpeg" {
		return nil, refuse("type", "The file is not a PNG or a JPEG.")
	}
	if size.Width < 1 || size.Height < 1 {
		return nil, broken
	}
	if size.Width > 2*maxSide || size.Height > 2*maxSide || size.Width*size.Height > 4*maxPixels {
		return nil, refuse("pixels", "The picture has too many pixels.")
	}
	picture, _, err := image.Decode(bytes.NewReader(content))
	if err != nil {
		return nil, broken
	}
	width, height := size.Width, size.Height
	if most := max(width, height); most > longest {
		width, height = max(1, width*longest/most), max(1, height*longest/most)
	}
	drawn := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(drawn, drawn.Bounds(), image.White, image.Point{}, draw.Src)
	draw.CatmullRom.Scale(drawn, drawn.Bounds(), picture, picture.Bounds(), draw.Over, nil)
	if kind == "jpeg" {
		drawn = turned(drawn, orientation(content))
	}
	var again bytes.Buffer
	err = jpeg.Encode(&again, drawn, &jpeg.Options{Quality: 92})

	return &File{Type: JPEG, Width: drawn.Rect.Dx(), Height: drawn.Rect.Dy(), Content: again.Bytes()}, err
}

// turned puts a picture as the camera was held, by the numbers of EXIF from 1 to 8.
func turned(p *image.RGBA, how int) *image.RGBA {
	if how < 2 || how > 8 {
		return p
	}
	width, height := p.Rect.Dx(), p.Rect.Dy()
	bounds := p.Rect
	if how >= 5 {
		bounds = image.Rect(0, 0, height, width)
	}
	out := image.NewRGBA(bounds)
	for y := range bounds.Dy() {
		for x := range bounds.Dx() {
			fromX, fromY := x, y
			if how >= 5 {
				fromX, fromY = y, x
			}
			if how == 2 || how == 3 || how == 7 || how == 8 {
				fromX = width - 1 - fromX
			}
			if how == 3 || how == 4 || how == 6 || how == 7 {
				fromY = height - 1 - fromY
			}
			copy(out.Pix[out.PixOffset(x, y):][:4], p.Pix[p.PixOffset(fromX, fromY):][:4])
		}
	}

	return out
}

// orientation reads one number of the EXIF of a JPEG, or gives 1.
func orientation(content []byte) int {
	for at := 2; at+4 <= len(content) && content[at] == 0xff; {
		size := int(binary.BigEndian.Uint16(content[at+2:]))
		if content[at+1] == 0xda || at+2+size > len(content) || size < 2 {
			break
		}
		part := content[at+4 : at+2+size]
		if content[at+1] == 0xe1 && bytes.HasPrefix(part, []byte("Exif\x00\x00")) {
			return ofExif(part[6:])
		}
		at += 2 + size
	}

	return 1
}

func ofExif(tiff []byte) int {
	var order binary.ByteOrder = binary.BigEndian
	if bytes.HasPrefix(tiff, []byte("II")) {
		order = binary.LittleEndian
	}
	if len(tiff) < 8 {
		return 1
	}
	first := int(order.Uint32(tiff[4:]))
	if first < 8 || first+2 > len(tiff) {
		return 1
	}
	for i := range int(order.Uint16(tiff[first:])) {
		entry := first + 2 + 12*i
		if entry+12 > len(tiff) {
			break
		}
		if order.Uint16(tiff[entry:]) == 0x0112 {
			return int(order.Uint16(tiff[entry+8:]))
		}
	}

	return 1
}
