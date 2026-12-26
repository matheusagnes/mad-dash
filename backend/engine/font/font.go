// Package font has the letters of what the server draws. A browser takes them from the
// computer of who reads, and a file has to bring its own: Inter, under the Open Font License.
package font

import (
	"embed"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// Family is the name to ask for in an SVG or in a document.
const Family = "Inter"

// Files are the fonts, for the programs that read them from a directory.
//
//go:embed *.ttf
var Files embed.FS

// face knows the width of each letter, in units of the font.
type face struct {
	mu     sync.Mutex
	font   *sfnt.Font
	buffer sfnt.Buffer
	units  fixed.Int26_6
	widths map[rune]float64
}

var regular, bold = sync.OnceValue(func() *face { return load("Inter-Regular.ttf") }), sync.OnceValue(func() *face { return load("Inter-Bold.ttf") })

func load(name string) *face {
	data, err := Files.ReadFile(name)
	if err != nil {
		panic(err)
	}
	parsed, err := sfnt.Parse(data)
	if err != nil {
		panic(err)
	}

	return &face{font: parsed, units: fixed.Int26_6(parsed.UnitsPerEm()) << 6, widths: map[rune]float64{}}
}

// width is a part of the size of the font. A letter that it does not have takes the place
// of the box that is drawn for it.
func (f *face) width(letter rune) float64 {
	if known, ok := f.widths[letter]; ok {
		return known
	}
	index, err := f.font.GlyphIndex(&f.buffer, letter)
	if err != nil {
		index = 0
	}
	advance, err := f.font.GlyphAdvance(&f.buffer, index, f.units, 0)
	if err != nil {
		advance = f.units / 2
	}
	f.widths[letter] = float64(advance) / float64(f.units)

	return f.widths[letter]
}

// Width measures a text of one line, for a size.
func Width(text string, size float64, isBold bool) float64 {
	f := regular()
	if isBold {
		f = bold()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	total := 0.0
	for _, letter := range text {
		total += f.width(letter)
	}

	return total * size
}

var pixels = regexp.MustCompile(`([\d.]+)px`)

// WidthCSS is Width for a font as CSS writes it: "bold 12px Inter, sans-serif".
func WidthCSS(text, css string) float64 {
	size := 12.0
	if found := pixels.FindStringSubmatchIndex(css); found != nil {
		if n, err := strconv.ParseFloat(css[found[2]:found[3]], 64); err == nil {
			size = n
		}
		css = css[:found[0]]
	}
	isBold := false
	for word := range strings.FieldsSeq(css) {
		weight, _ := strconv.Atoi(word)
		isBold = isBold || word == "bold" || word == "bolder" || weight >= 600
	}

	return Width(text, size, isBold)
}
