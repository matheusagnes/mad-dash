// Package document fills the documents that people design with the rows of a table: a file of a
// word processor, or a sheet of labels. What comes from the rows is only ever text.
package document

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"app/engine/failure"
	"app/engine/locale"
	"app/engine/model"
	"app/engine/result"
	"app/engine/sheet"
)

// Table is what fills a document.
type Table struct {
	Columns []string
	Rows    [][]sheet.Cell
	Reader  *locale.Locale
	// These are of the whole document.
	Title, Organization, Date string
	Logo                      []byte // a PNG, or nil
}

type word int

const (
	column word = iota
	each
	end
	sum
	average
	count
	number
	title
	date
	organization
	logo
	code
)

// words are what a place may say besides the name of a column, in the languages of the studio.
var words = map[string]word{}

func init() {
	for of, said := range map[word]string{
		each: "each,cada,chaque", end: "end,fim,fin", sum: "sum,soma,suma,somme", average: "average,média,media,promedio,moyenne",
		count: "count,quantidade,cantidad,nombre", number: "number,número,numero,numéro", title: "title,título,titulo,titre", date: "date,data,fecha",
		organization: "organization,organização,organizacao,organización,organizacion,organisation", logo: "logo",
	} {
		for one := range strings.SplitSeq(said, ",") {
			words[one] = of
		}
	}
}

// place is what is written between {{ and }}.
type place struct {
	word word
	of   string // the column
	code Code
	size float64 // of a picture, in centimeters, or 0
	page bool    // each one begins a page
}

var (
	places = regexp.MustCompile(`\{\{([^{}]*)\}\}`)
	about  = regexp.MustCompile(`^([\pL -]+?)(?:\s+(\d{1,2}(?:[.,]\d)?))?\s*(?::\s*(.*))?$`)
)

// read understands a place. The name of a column wins over a word.
func read(text string, columns []string) (place, bool) {
	text = strings.Join(strings.Fields(text), " ") // a word processor writes spaces of its own
	if at := find(columns, text); at >= 0 {
		return place{word: column, of: columns[at]}, true
	}
	parts := about.FindStringSubmatch(text)
	if parts == nil {
		return place{of: text}, false
	}
	said, size, of := strings.ToLower(parts[1]), parts[2], parts[3]
	p := place{of: of}
	p.size, _ = strconv.ParseFloat(strings.Replace(size, ",", ".", 1), 64)
	switch said {
	case "qr", "qr code", "qrcode":
		p.word, p.code = code, QR
	case "barcode", "código de barras", "codigo de barras", "code-barres", "code barres":
		p.word, p.code = code, Bar
	case "page", "página", "pagina":
		p.word, p.page = each, true
	default:
		known := false
		if p.word, known = words[said]; !known {
			return place{of: text}, false
		}
	}
	needs := slices.Contains([]word{sum, average, code}, p.word)
	if of == "" {
		return p, !needs && !p.page
	}
	at := find(columns, of)
	if at < 0 || !needs && p.word != each {
		return p, false
	}
	p.of = columns[at]

	return p, true
}

func find(columns []string, name string) int {
	return slices.IndexFunc(columns, func(column string) bool {
		return strings.EqualFold(strings.Join(strings.Fields(column), " "), name)
	})
}

// scope is the part of the rows that a piece of the document is about.
type scope struct {
	*Table
	rows   [][]sheet.Cell
	number int
}

func (s scope) cell(name string) sheet.Cell {
	at := slices.Index(s.Columns, name)
	if at >= len(s.rows[0]) {
		return sheet.Cell{}
	}

	return s.rows[0][at]
}

// split is the pieces that a block repeats for.
func (s scope) split(p place) []scope {
	if p.of == "" {
		pieces := make([]scope, len(s.rows))
		for i := range s.rows {
			pieces[i] = scope{s.Table, s.rows[i : i+1], i + 1}
		}

		return pieces
	}
	var pieces []scope
	places := map[string]int{}
	for _, row := range s.rows {
		value := scope{s.Table, [][]sheet.Cell{row}, 0}.cell(p.of)
		key := value.String()
		at, isKnown := places[key]
		if !isKnown {
			at = len(pieces)
			places[key] = at
			pieces = append(pieces, scope{s.Table, nil, at + 1})
		}
		pieces[at].rows = append(pieces[at].rows, row)
	}

	return pieces
}

// text is what a place says. Pictures and blocks are not text.
func (s scope) text(p place) string {
	switch p.word {
	case column:
		return s.cell(p.of).Read(s.Reader)
	case sum, average:
		return s.total(p)
	case count:
		return s.Reader.Number(float64(len(s.rows)), nil)
	case number:
		return strconv.Itoa(max(s.number, 1))
	case title:
		return s.Title
	case date:
		return s.Date
	case organization:
		return s.Organization
	}

	return ""
}

func (s scope) total(p place) string {
	at, total, seen := slices.Index(s.Columns, p.of), 0.0, 0
	var format *model.Format
	for _, row := range s.rows {
		if at >= len(row) {
			continue
		}
		switch value := row[at].Value.(type) {
		case int64:
			total += float64(value)
		case float64:
			total += value
		default:
			continue
		}
		seen++
		format = cmp.Or(format, row[at].Format)
	}
	if seen == 0 {
		return ""
	}
	if p.word == average {
		total /= float64(seen)
	}

	return s.Reader.Number(result.Tidy(total), format)
}

// fill writes a text with its values. Whoever calls it knows that its places are good.
func (s scope) fill(text string) string {
	return places.ReplaceAllStringFunc(text, func(found string) string {
		p, _ := read(found[2:len(found)-2], s.Columns)

		return s.text(p)
	})
}

// check is for a text that is only filled: it has no blocks and no pictures.
func check(text string, columns []string) error {
	var unknown []string
	for _, found := range places.FindAllStringSubmatch(text, -1) {
		p, ok := read(found[1], columns)
		if !ok || p.word == each || p.word == end || p.word == code || p.word == logo {
			unknown = append(unknown, strings.TrimSpace(found[1]))
		}
	}

	return refuseUnknown(unknown)
}

func refuseUnknown(unknown []string) error {
	if len(unknown) == 0 {
		return nil
	}
	slices.Sort(unknown)

	return refuse("unknown_places", "places", slices.Compact(unknown))
}

func refuse(reason string, details ...any) error {
	return failure.New(failure.Invalid, "The template cannot be used.", failure.Details(append([]any{"reason", reason}, details...)...))
}
