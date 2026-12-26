package paper

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"iter"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

// Table is a document with one table, of any length.
type Table struct {
	Title   string
	Note    string // beside the title, as the date of the data
	About   string // over the table, as the filters in effect
	Lang    string
	Page    string // "Page {page} of {pages}"
	Columns []Column
	Look    Look
}

// Look is how the author wants the pages. Without anything it is A4 as it fits.
type Look struct {
	Paper     string // a4, a3, us-letter or us-legal
	Landscape *bool  // nil to lie when there are many columns
	Size      int    // of the letters, in points; 0 for one that fits
	Accent    string // as #1d4ed8, or nothing
	Stripes   bool   // one row yes, one row no
	Logo      []byte // a PNG or JPEG for the top of each page and of the cover
	// Header and Footer are in place of the title and of the number of the page.
	Header, Footer *Band
	Cover          *Cover // the first page, which does not have them
}

// Band has the texts at the top or at the bottom of each page. {page} and {pages} are their
// numbers.
type Band struct {
	Left   string `json:"left"`
	Center string `json:"center"`
	Right  string `json:"right"`
}

type Cover struct {
	Title    string `json:"title"`
	Subtitle string `json:"subtitle"`
	Text     string `json:"text"`
}

type Column struct {
	Title string
	Right bool // as numbers are
}

type Kind string

const (
	Row   Kind = "row"
	Group Kind = "group" // the name of a group, in its only cell; it is again on each page
	Total Kind = "total" // of the group of its level
	Note  Kind = "note"  // a text in its only cell, as wide as the table
)

// Line is one line of the table. The groups are inside of each other by Level, from 0.
type Line struct {
	Kind  Kind     `json:"kind"`
	Level int      `json:"level"`
	Cells []string `json:"cells"`
	// Break is for a group that begins a page.
	Break bool `json:"break,omitzero"`
}

// longest is how much of a text goes in a cell. A line has to fit in a page.
const longest = 400

type column struct {
	Title string `json:"title"`
	Right bool   `json:"right"`
	Width int    `json:"width"`
}

// part is what the template reads.
type part struct {
	Title     string   `json:"title"`
	Note      string   `json:"note"`
	About     string   `json:"about"`
	Lang      string   `json:"lang"`
	Page      string   `json:"page"`
	Size      float64  `json:"size"`
	Landscape bool     `json:"landscape"`
	Columns   []column `json:"columns"`
	Indent    int      `json:"indent"` // of the rows, inside of the last level
	Rows      []Line   `json:"rows"`
	First     int      `json:"first"`  // lines before this part, but for the open groups
	Offset    int      `json:"offset"` // pages before it
	Total     int      `json:"total"`  // 0 when nobody counted them
	Look      sheet    `json:"look"`
	Cover     *Cover   `json:"cover"`
	Measuring bool     `json:"measuring,omitzero"`
}

// sheet is the Look in the names of Typst.
type sheet struct {
	Paper   string `json:"paper"`
	Accent  string `json:"accent"`
	Ink     string `json:"ink"` // that is read over the accent
	Stripes bool   `json:"stripes"`
	HasLogo bool   `json:"logo"`
	Header  *Band  `json:"header"`
	Footer  *Band  `json:"footer"`
}

type mark struct {
	title string
	page  int
}

// Table writes the document, and says how many pages it has.
//
// The memory of the program grows with what it lays out, so a long table is made in parts.
// Each part is first only measured: the last page of it may have room for more, so the next
// part starts with the first line of that page. Then the number of pages is known, and the
// parts are drawn and joined. No page shows where a part ends.
func (p *Press) Table(ctx context.Context, table Table, lines iter.Seq2[Line, error], to io.Writer) (pages int, err error) {
	err = p.at(ctx, func(ctx context.Context, d *desk) error {
		if err := d.logo(table.Look.Logo); err != nil {
			return err
		}
		parts, marks, total, err := d.measure(ctx, table, lines)
		if err != nil {
			return err
		}
		pages = total

		return d.join(ctx, written(table.Title, 200), parts, marks, total, to)
	})

	return pages, err
}

// First draws the first page as a PNG, of the lines that there are, and before it the cover
// when there is one. It does not say how many pages the document would have.
func (p *Press) First(ctx context.Context, table Table, lines []Line) (pages [][]byte, err error) {
	err = p.at(ctx, func(ctx context.Context, d *desk) error {
		count := 1
		if table.Look.Cover != nil {
			count = 2
		}
		lines = slices.Clone(lines)
		for i := range lines {
			lines[i] = short(lines[i], len(table.Columns))
		}
		if err := d.logo(table.Look.Logo); err != nil {
			return err
		}
		one := shape(table, lines)
		one.Rows = lines
		if err := d.write("part.json", one); err != nil {
			return err
		}
		if _, err := d.run(ctx, "compile", "--format", "png", "--ppi", "110", "--pages", fmt.Sprintf("1-%d", count), "table.typ", d.file("first-{p}.png")); err != nil {
			return err
		}
		for i := range count {
			page, err := os.ReadFile(d.file(fmt.Sprintf("first-%d.png", i+1)))
			if err != nil {
				return fmt.Errorf("paper: %w", err)
			}
			pages = append(pages, page)
		}

		return nil
	})

	return pages, err
}

func (d *desk) logo(picture []byte) error {
	if len(picture) == 0 {
		return nil
	}
	if err := os.WriteFile(d.file("logo"), picture, 0o600); err != nil {
		return fmt.Errorf("paper: %w", err)
	}

	return nil
}

func (d *desk) measure(ctx context.Context, table Table, lines iter.Seq2[Line, error]) (parts int, marks []mark, pages int, err error) {
	next, stop := iter.Pull2(lines)
	defer stop()
	var (
		now    []Line // of this part
		open   []Line // the groups that began in the parts before and did not end
		read   int
		before int // lines in the parts before
		isLast bool
		first  *part
	)
	for !isLast {
		for len(now) < d.press.partLines && !isLast {
			line, err, ok := next()
			if err != nil {
				return 0, nil, 0, err
			}
			if !ok {
				isLast = true

				break
			}
			if read++; read > d.press.limits.Lines {
				return 0, nil, 0, ErrTooLarge
			}
			now = append(now, short(line, len(table.Columns)))
		}
		if first == nil {
			first = shape(table, now)
		}

		one := *first
		one.Rows, one.First, one.Offset, one.Measuring = slices.Concat(open, now), before-len(open), pages, true
		covers := 0
		if parts > 0 {
			one.Cover, one.About = nil, ""
		} else if one.Cover != nil {
			covers = 1
		}
		if err := d.write("part.json", one); err != nil {
			return 0, nil, 0, err
		}
		answer, err := d.run(ctx, "query", "table.typ", "<starts>", "--field", "value", "--one")
		if err != nil {
			return 0, nil, 0, err
		}
		var starts []int
		if err := json.Unmarshal(answer, &starts); err != nil {
			return 0, nil, 0, fmt.Errorf("paper: %w", err)
		}
		count, drawn := len(now), max(len(starts), 1)
		if !isLast {
			if len(starts) < 2+covers {
				return 0, nil, 0, errors.New("paper: a part of a table is less than two pages")
			}
			// The names of the groups are never alone at the end of a page, so the ones before
			// the first line of the last page are in it too.
			count, drawn = starts[len(starts)-1]-len(open), len(starts)-1
			for count > 0 && now[count-1].Kind == Group {
				count--
			}
		}
		for i, line := range now[:count] {
			if line.Kind == Group && line.Level == 0 {
				// The name stays with the first line of the group.
				at := i
				for at < count-1 && now[at].Kind == Group {
					at++
				}
				marks = append(marks, mark{line.Cells[0], pages + pageOf(starts, at+len(open))})
			}
		}

		one.Rows, one.Measuring = slices.Concat(open, now[:count]), false
		if err := d.write(partName(parts), one); err != nil {
			return 0, nil, 0, err
		}
		parts, pages = parts+1, pages+drawn
		if pages > d.press.limits.Pages {
			return 0, nil, 0, ErrTooLarge
		}
		for _, line := range now[:count] {
			switch line.Kind {
			case Group:
				line.Break = false // it began in its part
				open = append(upTo(open, line.Level), line)
			case Total:
				open = upTo(open, line.Level)
			}
		}
		before += count
		now = slices.Clone(now[count:])
	}

	return parts, marks, pages, nil
}

func partName(i int) string { return "part-" + strconv.Itoa(i) + ".json" }

// upTo leaves the groups that hold the one of a level.
func upTo(open []Line, level int) []Line {
	return slices.DeleteFunc(slices.Clone(open), func(l Line) bool { return l.Level >= level })
}

// pageOf is the page, from 1, of a line that is not the name of a group.
func pageOf(starts []int, at int) int {
	page := 1
	for i, start := range starts {
		if start <= at {
			page = i + 1
		}
	}

	return page
}

func (d *desk) join(ctx context.Context, title string, parts int, marks []mark, pages int, to io.Writer) error {
	files := make([]string, parts)
	size := int64(0)
	for i := range files {
		text, err := os.ReadFile(d.file(partName(i)))
		if err != nil {
			return fmt.Errorf("paper: %w", err)
		}
		var one part
		if err := json.Unmarshal(text, &one); err != nil {
			return fmt.Errorf("paper: %w", err)
		}
		one.Total = pages
		if err := d.write("part.json", one); err != nil {
			return err
		}
		files[i] = d.file(fmt.Sprintf("part-%d.pdf", i))
		if _, err := d.run(ctx, "compile", "--no-pdf-tags", "table.typ", files[i]); err != nil {
			return err
		}
		info, err := os.Stat(files[i])
		if err != nil {
			return fmt.Errorf("paper: %w", err)
		}
		if size += info.Size(); size > d.press.limits.Bytes {
			return ErrTooLarge
		}
	}

	config := model.NewDefaultConfiguration()
	config.CreateBookmarks = false
	joined := d.file("joined.pdf")
	if err := api.MergeCreateFile(ctx, files, joined, false, config); err != nil {
		return fmt.Errorf("paper: %w", err)
	}
	if found, err := api.PageCountFile(ctx, joined); err != nil || found != pages {
		return fmt.Errorf("paper: the document has %d pages, and %d were measured: %w", found, pages, err)
	}
	if err := d.finish(ctx, joined, title, marks); err != nil {
		return fmt.Errorf("paper: %w", err)
	}

	return d.send(joined, d.press.limits.Bytes, to)
}

// finish gives the title and the bookmarks, which do not survive the joining.
func (d *desk) finish(ctx context.Context, path, title string, marks []mark) error {
	if err := api.AddPropertiesFile(ctx, path, "", map[string]string{"Title": title}, nil); err != nil {
		return err
	}
	if len(marks) == 0 {
		return nil
	}
	bookmarks := make([]pdfcpu.Bookmark, len(marks))
	for i, mark := range marks {
		bookmarks[i] = pdfcpu.Bookmark{Title: mark.title, PageFrom: mark.page}
	}

	return api.AddBookmarksFile(ctx, path, "", bookmarks, true, nil)
}

// shape decides the paper and the widths from the first lines. They are the same in all the
// parts, or a column would jump.
func shape(table Table, lines []Line) *part {
	size, count, look := 8.0, len(table.Columns), table.Look
	switch {
	case look.Size > 0:
		size = float64(look.Size)
	case count > 16:
		size = 5.5
	case count > 9:
		size = 6.5
	}
	one := &part{
		Title: written(table.Title, 200), Note: written(table.Note, 200), About: written(table.About, 1000), Lang: table.Lang, Page: table.Page,
		Size: size, Landscape: count > 6, Columns: make([]column, count), Rows: []Line{},
		Look: sheet{cmp.Or(look.Paper, "a4"), look.Accent, InkOver(look.Accent), look.Stripes, len(look.Logo) > 0, look.Header.written(), look.Footer.written()},
	}
	if look.Landscape != nil {
		one.Landscape = *look.Landscape
	}
	if look.Cover != nil {
		one.Cover = &Cover{written(look.Cover.Title, 200), written(look.Cover.Subtitle, 200), written(look.Cover.Text, 2000)}
	}
	lengths := make([][]int, count)
	for _, line := range lines {
		if line.Kind == Note {
			continue
		}
		if line.Kind == Group {
			one.Indent = max(one.Indent, line.Level+1)

			continue
		}
		for i, cell := range line.Cells {
			lengths[i] = append(lengths[i], utf8.RuneCountInString(cell))
		}
	}
	for i, c := range table.Columns {
		// One cell in ten may take two lines, so that one long text does not take the page.
		width := 0
		if slices.Sort(lengths[i]); len(lengths[i]) > 0 {
			width = lengths[i][(len(lengths[i])-1)*9/10]
		}
		one.Columns[i] = column{written(c.Title, 100), c.Right, min(max(width, utf8.RuneCountInString(c.Title)*2/3, 5), 45) + 2}
	}

	return one
}

func (b *Band) written() *Band {
	if b == nil {
		return nil
	}

	return &Band{written(b.Left, 200), written(b.Center, 200), written(b.Right, 200)}
}

// InkOver is black or white, the one that is read better over a color.
func InkOver(color string) string {
	var red, green, blue int
	if _, err := fmt.Sscanf(color, "#%02x%02x%02x", &red, &green, &blue); err != nil {
		return "#000000"
	}
	if red*299+green*587+blue*114 < 150_000 {
		return "#ffffff"
	}

	return "#000000"
}

// written is a text that fits, without the broken letters that a database may keep.
func written(text string, most int) string {
	text = strings.Map(func(letter rune) rune {
		if unicode.IsControl(letter) && letter != '\n' {
			return -1
		}

		return letter // and U+FFFD in the place of a broken one
	}, text)
	if utf8.RuneCountInString(text) > most {
		text = string([]rune(text)[:most]) + "…"
	}

	return text
}

// short makes the line fit: as many cells as there are columns, and not a page of text.
func short(line Line, columns int) Line {
	if line.Kind == Group || line.Kind == Note {
		columns = 1
	}
	cells := make([]string, columns)
	copy(cells, line.Cells)
	for i, cell := range cells {
		cells[i] = written(cell, longest)
	}
	line.Cells = cells

	return line
}
