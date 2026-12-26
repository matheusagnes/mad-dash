package sheet

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"slices"
	"strconv"
	"unicode/utf16"
)

// What a sheet of Excel 97 to 2003 may have.
const (
	OldLines   = 65536
	OldColumns = 256
)

// oldBook is a workbook of Excel 97 to 2003. The file says at its beginning how large it is, so all
// of it is in memory until the end.
type oldBook struct {
	to      io.Writer
	name    string
	styled  bool
	header  []Cell
	sheets  []*oldSheet
	texts   []string
	places  map[string]int
	uses    int
	written int // the bytes of the texts
	formats []look
}

type oldSheet struct {
	cells         bytes.Buffer
	line, columns int
}

var errOldBook = errors.New("sheet: an XLS has no more than 256 columns")

func newOldBook(to io.Writer, name string, styled bool) *oldBook {
	return &oldBook{to: to, name: name, styled: styled, sheets: []*oldSheet{{}}, places: map[string]int{}}
}

// Waiting is how many bytes are still in memory.
func (b *oldBook) Waiting() int64 {
	size := b.written
	for _, sheet := range b.sheets {
		size += sheet.cells.Len()
	}

	return int64(size)
}

// old writes a record, with its values one after the other.
func old(to *bytes.Buffer, kind uint16, values ...any) {
	var data bytes.Buffer
	for _, value := range values {
		if text, ok := value.(string); ok {
			units := utf16.Encode([]rune(text))
			binary.Write(&data, binary.LittleEndian, uint8(1))
			binary.Write(&data, binary.LittleEndian, units)

			continue
		}
		binary.Write(&data, binary.LittleEndian, value)
	}
	binary.Write(to, binary.LittleEndian, []uint16{kind, uint16(data.Len())})
	to.Write(data.Bytes())
}

func (b *oldBook) Header(names []string) error {
	cells := make([]Cell, len(names))
	for i, name := range names {
		cells[i].Value = name
	}

	b.header = cells

	return b.row(cells, true)
}

func (b *oldBook) Row(cells []Cell) error    { return b.row(cells, false) }
func (b *oldBook) Strong(cells []Cell) error { return b.row(cells, true) }
func (b *oldBook) Text(text string) error    { return b.row([]Cell{{Value: text}}, false) }

func (b *oldBook) row(cells []Cell, bold bool) error {
	if len(cells) > OldColumns {
		return errOldBook
	}
	to := b.sheets[len(b.sheets)-1]
	if to.line == OldLines {
		to = &oldSheet{}
		if b.sheets = append(b.sheets, to); b.header != nil {
			b.row(b.header, true)
		}
	}
	to.columns = max(to.columns, len(cells))
	for i, cell := range cells {
		if b.styled {
			cell = shown(cell)
		}
		at := []uint16{uint16(to.line), uint16(i), b.style(cell, bold)}
		if isNumber(cell.Value) {
			number, _ := cell.Value.(float64)
			if whole, ok := cell.Value.(int64); ok {
				number = float64(whole)
			}
			old(&to.cells, 0x0203, at, math.Float64bits(number))

			continue
		}
		text := short(cell.String())
		if text == "" {
			continue
		}
		place, isKnown := b.places[text]
		if !isKnown {
			place = len(b.texts)
			b.places[text] = place
			b.texts = append(b.texts, text)
			b.written += 2 * len(text)
		}
		b.uses++
		old(&to.cells, 0x00fd, at, uint32(place))
	}
	to.line++

	return nil
}

// The first styles are of Excel, and the 16 is the usual one of a cell.
const oldStyle = 15

func (b *oldBook) style(cell Cell, bold bool) uint16 {
	wanted := look{bold: bold}
	if b.styled && cell.Format != nil && isNumber(cell.Value) {
		wanted.format = numberFormat(cell.Format)
	}
	if wanted == (look{}) {
		return oldStyle
	}
	at := slices.Index(b.formats, wanted)
	if at < 0 {
		at = len(b.formats)
		b.formats = append(b.formats, wanted)
	}

	return uint16(oldStyle + 1 + at)
}

// strings are all the texts, in as many records as they need. One that goes on in the next record says
// again how wide its letters are.
func (b *oldBook) strings(to *bytes.Buffer) {
	const most = 8224
	kind := uint16(0x00fc)
	var data bytes.Buffer
	binary.Write(&data, binary.LittleEndian, []uint32{uint32(b.uses), uint32(len(b.texts))})
	flush := func() {
		old(to, kind, data.Bytes())
		data.Reset()
		kind = 0x003c
	}
	for _, text := range b.texts {
		units := utf16.Encode([]rune(text))
		if data.Len()+5 > most {
			flush()
		}
		binary.Write(&data, binary.LittleEndian, uint16(len(units)))
		data.WriteByte(1)
		for len(units) > 0 {
			n := min(len(units), (most-data.Len())/2)
			binary.Write(&data, binary.LittleEndian, units[:n])
			if units = units[n:]; len(units) > 0 {
				flush()
				data.WriteByte(1)
			}
		}
	}
	flush()
}

func (b *oldBook) Close() error {
	var book bytes.Buffer
	begin := func(to *bytes.Buffer, part uint16) {
		old(to, 0x0809, []uint16{0x0600, part, 0x0dbb, 0x07cc}, []uint32{0x41, 0x06})
	}
	begin(&book, 0x0005)
	old(&book, 0x0042, uint16(1200)) // the texts are in Unicode
	old(&book, 0x003d, []uint16{0, 0, 0x4000, 0x2000, 0x38, 0, 0, 1, 0x258})
	const calibri = "Calibri"
	for i := range 6 { // Excel has no font with the number 4, so the sixth is the 6
		weight := uint16(400)
		if i == 5 {
			weight = 700
		}
		old(&book, 0x0031, []uint16{220, 0, 0x7fff, weight, 0}, []uint8{0, 0, 0, 0, uint8(len(calibri))}, calibri)
	}
	for i, one := range b.formats {
		if one.format != "" {
			units := utf16.Encode([]rune(one.format))
			old(&book, 0x041e, []uint16{uint16(164 + i), uint16(len(units))}, one.format)
		}
	}
	style := func(font, format, kind uint16) {
		old(&book, 0x00e0, []uint16{font, format, kind, 0x0020, 0, 0, 0, 0, 0, 0x20c0})
	}
	for range oldStyle {
		style(0, 0, 0xfff5)
	}
	style(0, 0, 0x0001)
	for i, one := range b.formats {
		font, format := uint16(0), uint16(0)
		if one.bold {
			font = 6
		}
		if one.format != "" {
			format = uint16(164 + i)
		}
		style(font, format, 0x0001)
	}
	old(&book, 0x0293, uint16(0x8000), []uint8{0, 0xff})
	places := make([]int, len(b.sheets))
	for i := range b.sheets {
		end := ""
		if i > 0 {
			end = " (" + strconv.Itoa(i+1) + ")"
		}
		name := sheetName(b.name, end)
		places[i] = book.Len() + 4
		old(&book, 0x0085, uint32(0), []uint8{0, 0, uint8(len(utf16.Encode([]rune(name))))}, name)
	}
	b.strings(&book)
	old(&book, 0x000a)
	for i, sheet := range b.sheets {
		binary.LittleEndian.PutUint32(book.Bytes()[places[i]:], uint32(book.Len()))
		begin(&book, 0x0010)
		old(&book, 0x0200, []uint32{0, uint32(sheet.line)}, []uint16{0, uint16(sheet.columns), 0})
		sheet.cells.WriteTo(&book)
		seen := uint16(0x00b6)
		if i == 0 {
			seen |= 0x0600 // the one to see
		}
		old(&book, 0x023e, seen, []uint16{0, 0, 0x40, 0, 0, 0}, uint32(0))
		old(&book, 0x000a)
	}

	return compound(b.to, "Workbook", book.Bytes())
}

// compound puts one stream in a file that is a small disk.
func compound(to io.Writer, name string, content []byte) error {
	const (
		size, each    = 512, 128 // the bytes of a sector, and how many numbers one has
		end, isOfList = 0xfffffffe, 0xfffffffd
		free          = 0xffffffff
		least         = 4096 // a smaller stream would go somewhere else
	)
	if len(content) < least {
		content = append(content, make([]byte, least-len(content))...)
	}
	sectors := (len(content) + size - 1) / size
	// The directory is one sector, after the content. The list of what follows each sector counts
	// itself, and the list of the lists too.
	lists, more := 0, 0
	for {
		all := sectors + 1 + lists + more
		wanted := (all + each - 1) / each
		further := 0
		if wanted > 109 {
			further = (wanted - 109 + each - 2) / (each - 1)
		}
		if wanted == lists && further == more {
			break
		}
		lists, more = wanted, further
	}
	directory := sectors
	firstList, firstMore := directory+1, directory+1+lists

	var file bytes.Buffer
	put := func(values ...any) {
		for _, value := range values {
			binary.Write(&file, binary.LittleEndian, value)
		}
	}
	put(uint64(0xe11ab1a1e011cfd0), make([]byte, 16), []uint16{0x3e, 3, 0xfffe, 9, 6}, make([]byte, 10))
	put(uint32(lists), uint32(directory), uint32(0), uint32(least), uint32(end), uint32(0))
	if more > 0 {
		put(uint32(firstMore), uint32(more))
	} else {
		put(uint32(end), uint32(0))
	}
	listed := func(i int) uint32 {
		if i < lists {
			return uint32(firstList + i)
		}

		return free
	}
	for i := range 109 {
		put(listed(i))
	}
	file.Write(content)
	file.Write(make([]byte, sectors*size-len(content)))

	entry := func(name string, kind uint8, child, start uint32, length int) {
		units := make([]uint16, 32)
		n := copy(units, utf16.Encode([]rune(name)))
		written := uint16(2 * (n + 1))
		if name == "" {
			written = 0
		}
		put(units, written, kind, uint8(1), uint32(free), uint32(free), child, make([]byte, 36), start, uint32(length), uint32(0))
	}
	entry("Root Entry", 5, 1, end, 0)
	entry(name, 2, free, 0, len(content))
	entry("", 0, free, 0, 0)
	entry("", 0, free, 0, 0)

	all := sectors + 1 + lists + more
	for i := range lists * each {
		switch {
		case i >= all:
			put(uint32(free))
		case i >= firstMore:
			put(uint32(0xfffffffc))
		case i >= firstList:
			put(uint32(isOfList))
		case i == directory || i == sectors-1:
			put(uint32(end))
		default:
			put(uint32(i + 1))
		}
	}
	for i := range more {
		for j := range each - 1 {
			put(listed(109 + i*(each-1) + j))
		}
		if i == more-1 {
			put(uint32(end))
		} else {
			put(uint32(firstMore + i + 1))
		}
	}
	_, err := to.Write(file.Bytes())

	return err
}
