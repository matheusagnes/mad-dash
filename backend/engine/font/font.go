// Package font has the letters of what the server draws. A browser takes them from the
// computer of who reads, and a file has to bring its own: Manrope, as the screens of the
// product, and Inter for the letters that it does not have. Both are under the Open Font License.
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
const Family = "Manrope"

const reserve = "Inter"

// Files are the fonts, for the programs that read them from a directory.
//
//go:embed *.ttf
var Files embed.FS

// Font is what a text is written with: the one of the product, or of an organization.
type Font struct {
	Family string
	// Content is the file of one that is not in Files.
	Content       []byte
	regular, bold *face
}

// Ours is the one of the product.
var Ours = sync.OnceValue(func() *Font { return bundled(Family) })

var last = sync.OnceValue(func() *Font { return bundled(reserve) })

func bundled(family string) *Font {
	load := func(weight string) *face {
		content, err := Files.ReadFile(family + "-" + weight + ".ttf")
		if err != nil {
			panic(err)
		}
		read, err := open(content)
		if err != nil {
			panic(err)
		}

		return read
	}

	return &Font{Family: family, regular: load("Regular"), bold: load("Bold")}
}

// Read opens the file of an organization, which has one weight. The family is the name that
// Typst knows it by.
func Read(family string, content []byte) (*Font, error) {
	one, err := open(content)
	if err != nil {
		return nil, err
	}

	return &Font{family, content, one, one}, nil
}

// Families are the names to ask for, each with the letters that the ones before it do not have.
func (f *Font) Families() []string { return []string{f.Family, reserve} }

// CSS asks for it in a drawing. A name may begin with a number, or have one in it.
func (f *Font) CSS() string { return "'" + strings.Join(f.Families(), "', '") + "'" }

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

// width is a part of the size of the font. A letter that it does not have is of the next one,
// and without a next one it takes the place of the box that is drawn for it.
func (f *face) width(letter rune, next *face) float64 {
	if known, ok := f.widths[letter]; ok {
		return known
	}
	index, err := f.font.GlyphIndex(&f.buffer, letter)
	if (err != nil || index == 0) && next != nil {
		next.mu.Lock()
		defer next.mu.Unlock()
		f.widths[letter] = next.width(letter, nil)

		return f.widths[letter]
	}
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
	letters, next := f.regular, last().regular
	if isBold {
		letters, next = f.bold, last().bold
	}
	if next == letters {
		next = nil
	}
	letters.mu.Lock()
	defer letters.mu.Unlock()
	total := 0.0
	for _, letter := range text {
		total += letters.width(letter, next)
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
