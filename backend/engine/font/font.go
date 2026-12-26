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

// Family is the name of the one of the product.
const Family = "Inter"

// Files are the fonts, for the programs that read them from a directory.
//
//go:embed *.ttf
var Files embed.FS

// Font is what a text is written with: Inter, or the one of an organization.
type Font struct {
	Family string
	// Content is the file of one that is not in Files.
	Content       []byte
	regular, bold *face
}

// Inter is the one of the product.
var Inter = sync.OnceValue(func() *Font {
	load := func(name string) *face {
		content, err := Files.ReadFile(name)
		if err != nil {
			panic(err)
		}
		read, err := open(content)
		if err != nil {
			panic(err)
		}

		return read
	}

	return &Font{Family: Family, regular: load("Inter-Regular.ttf"), bold: load("Inter-Bold.ttf")}
})

// Read opens the file of an organization, which has one weight. The family is the name that
// Typst knows it by.
func Read(family string, content []byte) (*Font, error) {
	one, err := open(content)
	if err != nil {
		return nil, err
	}

	return &Font{family, content, one, one}, nil
}

// CSS asks for it in a drawing. A name may begin with a number, or have one in it.
func (f *Font) CSS() string {
	if f.Content == nil {
		return f.Family
	}

	return "'" + f.Family + "', " + Family
}

// face knows the width of each letter, in units of the font.
type face struct {
	mu     sync.Mutex
	font   *sfnt.Font
	buffer sfnt.Buffer
	units  fixed.Int26_6
	widths map[rune]float64
}

func open(content []byte) (*face, error) {
	parsed, err := sfnt.Parse(content)
	if err != nil {
		return nil, err
	}

	return &face{font: parsed, units: fixed.Int26_6(parsed.UnitsPerEm()) << 6, widths: map[rune]float64{}}, nil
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
func (f *Font) Width(text string, size float64, isBold bool) float64 {
	letters := f.regular
	if isBold {
		letters = f.bold
	}
	letters.mu.Lock()
	defer letters.mu.Unlock()
	total := 0.0
	for _, letter := range text {
		total += letters.width(letter)
	}

	return total * size
}

var pixels = regexp.MustCompile(`([\d.]+)px`)

// WidthCSS is Width for a font as CSS writes it: "bold 12px Inter, sans-serif".
func (f *Font) WidthCSS(text, css string) float64 {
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

	return f.Width(text, size, isBold)
}
