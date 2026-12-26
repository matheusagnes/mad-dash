package intake

import (
	"context"
	"encoding/binary"
	"io"
	"iter"
	"math"
	"strconv"
	"time"
	"unicode/utf16"
)

// oldBook is a workbook of Excel 97 to 2003: a list of records inside of a file that is a small
// disk. All of it is in memory, and the file is not larger than an upload may be.
type oldBook struct {
	stream  []byte
	names   []string
	starts  map[string]int // where each sheet begins
	since   time.Time
	strings []string
	formats map[uint16]shown
	styles  []uint16
}

// The records that matter. The others are about how things look.
const (
	recordFormula    = 0x0006
	recordEOF        = 0x000a
	recordDates      = 0x0022
	recordPassword   = 0x002f
	recordContinue   = 0x003c
	recordSheet      = 0x0085
	recordNumbers    = 0x00bd
	recordStyle      = 0x00e0
	recordStrings    = 0x00fc
	recordShared     = 0x00fd
	recordNumber     = 0x0203
	recordLabel      = 0x0204
	recordTruth      = 0x0205
	recordText       = 0x0207 // of the formula before it
	recordSmall      = 0x027e
	recordFormat     = 0x041e
	recordBegin      = 0x0809
	biff8            = 0x0600
	mostOfOneRecord  = 8224
	compoundSector   = 512
	compoundNothing  = 0xfffffffa // the first of the numbers that are not a sector
	compoundDocument = 0xe11ab1a1e011cfd0
)

func openOldBook(ctx context.Context, file io.ReaderAt, size int64) (*oldBook, error) {
	content := make([]byte, size)
	if _, err := io.ReadFull(whileWanted{ctx, io.NewSectionReader(file, 0, size)}, content); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}

		return nil, refuse("invalid_file")
	}
	stream := streamOf(content, "Workbook")
	if stream == nil {
		return nil, refuse("invalid_file")
	}
	b := &oldBook{
		stream: stream, starts: map[string]int{}, formats: map[uint16]shown{}, since: excelBegins,
	}

	return b, b.readGlobals(ctx)
}

// streamOf finds a stream in the disk, or gives nil.
func streamOf(file []byte, wanted string) []byte {
	if len(file) < compoundSector || binary.LittleEndian.Uint64(file) != compoundDocument {
		return nil
	}
	number := func(from []byte, at int) uint32 { return binary.LittleEndian.Uint32(from[at:]) }
	shift := binary.LittleEndian.Uint16(file[0x1e:])
	if shift != 9 && shift != 12 {
		return nil
	}
	size := 1 << shift
	sector := func(n uint32) []byte {
		at := (int(n) + 1) * size
		if n >= compoundNothing || at < 0 || at+size > len(file) {
			return nil
		}

		return file[at : at+size]
	}

	// Which sector comes after each one is in sectors too, and the first 109 of those are said at
	// the beginning of the file.
	var next []uint32
	taken := map[uint32]bool{}
	table := func(n uint32) bool {
		content := sector(n)
		if content == nil || len(next) >= len(file)/size { // there is no sector left to say anything of
			return true
		}
		if taken[n] {
			return false
		}
		taken[n] = true
		for i := 0; i < len(content); i += 4 {
			next = append(next, number(content, i))
		}

		return true
	}
	for i := range 109 {
		if !table(number(file, 0x4c+4*i)) {
			return nil
		}
	}
	for n, seen := number(file, 0x44), 0; n < compoundNothing && seen < len(file)/size; seen++ {
		content := sector(n)
		if content == nil {
			return nil
		}
		for i := 0; i < size-4; i += 4 {
			if !table(number(content, i)) {
				return nil
			}
		}
		n = number(content, size-4)
	}
	// A chain is never longer than the file, even when it goes back to its beginning.
	chain := func(n uint32, next []uint32, most int, piece func(uint32) []byte) []byte {
		var out []byte
		for ; n < compoundNothing && int(n) < len(next); n = next[n] {
			some := piece(n)
			if some == nil || len(out) > most {
				return nil
			}
			out = append(out, some...)
		}

		return out
	}

	directory := chain(number(file, 0x30), next, len(file), sector)
	const entry = 128
	var root, found []byte
	for at := 0; at+entry <= len(directory); at += entry {
		one := directory[at : at+entry]
		length := int(binary.LittleEndian.Uint16(one[0x40:]))
		if length < 2 || length > 64 {
			continue
		}
		units := make([]uint16, length/2-1)
		for i := range units {
			units[i] = binary.LittleEndian.Uint16(one[2*i:])
		}
		switch kind := one[0x42]; {
		case kind == 5:
			root = one
		case kind == 2 && string(utf16.Decode(units)) == wanted:
			found = one
		}
	}
	if found == nil {
		return nil
	}
	length := int(number(found, 0x78))
	var out []byte
	if length >= int(number(file, 0x38)) {
		out = chain(number(found, 0x74), next, len(file), sector)
	} else if root != nil { // the small ones are together in a stream of the root
		small := chain(number(root, 0x74), next, len(file), sector)
		var after []uint32
		links := chain(number(file, 0x3c), next, len(file), sector)
		for i := 0; i+4 <= len(links); i += 4 {
			after = append(after, number(links, i))
		}
		out = chain(number(found, 0x74), after, len(file), func(n uint32) []byte {
			at := int(n) * 64
			if at+64 > len(small) {
				return nil
			}

			return small[at : at+64]
		})
	}
	if length < 0 || length > len(out) {
		return nil
	}

	return out[:length]
}

// biff is a record, by the name of the format.
type biff struct {
	kind uint16
	data []byte
}

// records gives the ones after a place until the sheet, or the first part, ends.
func (b *oldBook) records(ctx context.Context, at int) iter.Seq2[biff, error] {
	return func(yield func(biff, error) bool) {
		depth := 0
		for read := 0; at >= 0 && at+4 <= len(b.stream); read++ {
			if read%1024 == 0 && ctx.Err() != nil {
				yield(biff{}, ctx.Err())

				return
			}
			kind, size := binary.LittleEndian.Uint16(b.stream[at:]), int(binary.LittleEndian.Uint16(b.stream[at+2:]))
			if size > mostOfOneRecord || at+4+size > len(b.stream) {
				break
			}
			one := biff{kind, b.stream[at+4 : at+4+size]}
			at += 4 + size
			switch kind { // a chart inside of a sheet has records of its own
			case recordBegin:
				depth++
			case recordEOF:
				if depth--; depth <= 0 {
					return
				}
			}
			if (depth == 1 || kind == recordBegin) && !yield(one, nil) {
				return
			}
		}
		yield(biff{}, refuse("invalid_file"))
	}
}

func (b *oldBook) readGlobals(ctx context.Context) error {
	var texts [][]byte // of the strings, in the pieces of their records
	last := uint16(0)
	begun := false
	for one, err := range b.records(ctx, 0) {
		if err != nil {
			return err
		}
		data := one.data
		if !begun {
			if one.kind != recordBegin || len(data) < 2 || binary.LittleEndian.Uint16(data) != biff8 {
				return refuse("old_version")
			}
			begun = true
		}
		short := func(size int) bool { return len(data) < size }
		switch one.kind {
		case recordPassword:
			return refuse("password")
		case recordDates:
			if !short(2) && data[0] == 1 {
				b.since = time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)
			}
		case recordFormat:
			if short(5) {
				return refuse("invalid_file")
			}
			texts := &pieces{all: [][]byte{data[2:]}}
			b.formats[binary.LittleEndian.Uint16(data)] = look(texts.text())
		case recordStyle:
			if short(4) {
				return refuse("invalid_file")
			}
			b.styles = append(b.styles, binary.LittleEndian.Uint16(data[2:]))
		case recordSheet:
			if short(8) {
				return refuse("invalid_file")
			}
			if data[5] != 0 {
				break // a chart that has a sheet for itself, or a macro
			}
			name := (&pieces{all: [][]byte{append([]byte{data[6], 0}, data[7:]...)}}).text()
			if b.names = append(b.names, name); len(b.names) > mostSheets {
				return refuse("too_many_sheets")
			}
			b.starts[name] = int(binary.LittleEndian.Uint32(data))
		case recordStrings:
			texts = [][]byte{data}
		case recordContinue:
			if last == recordStrings {
				texts = append(texts, data)

				continue // so that the next one is of the strings too
			}
		}
		last = one.kind
	}
	if texts == nil {
		return nil
	}
	if len(texts[0]) < 8 {
		return refuse("invalid_file")
	}
	count := int(binary.LittleEndian.Uint32(texts[0][4:]))
	texts[0] = texts[0][8:]
	from := &pieces{all: texts}
	for i := 0; i < count && !from.over(); i++ {
		if i%1024 == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		b.strings = append(b.strings, from.text())
	}
	if from.broken {
		return refuse("invalid_file")
	}

	return nil
}

// pieces are the parts of a text that did not fit in a record. A text that goes on in the next one
// says there again how wide its letters are.
type pieces struct {
	all    [][]byte
	broken bool
}

func (p *pieces) over() bool {
	for len(p.all) > 0 && len(p.all[0]) == 0 {
		p.all = p.all[1:]
	}

	return len(p.all) == 0
}

func (p *pieces) take(size int) []byte {
	var out []byte
	for size > 0 {
		if p.over() {
			p.broken = true

			return make([]byte, len(out)+size)
		}
		n := min(size, len(p.all[0]))
		out = append(out, p.all[0][:n]...)
		p.all[0] = p.all[0][n:]
		size -= n
	}

	return out
}

func (p *pieces) text() string {
	left := int(binary.LittleEndian.Uint16(p.take(2)))
	flags := p.take(1)[0]
	styles, spoken := 0, 0
	if flags&8 != 0 {
		styles = int(binary.LittleEndian.Uint16(p.take(2)))
	}
	if flags&4 != 0 {
		spoken = int(binary.LittleEndian.Uint32(p.take(4)))
	}
	units := make([]uint16, 0, left)
	for left > 0 && !p.broken {
		if len(p.all) == 0 {
			p.broken = true

			break
		}
		if len(p.all[0]) == 0 {
			if p.over() {
				p.broken = true

				break
			}
			flags = p.take(1)[0]
		}
		wide := 1 + int(flags&1)
		n := min(left, len(p.all[0])/wide)
		if n == 0 { // half of a letter
			p.broken = true

			break
		}
		for i, some := 0, p.take(n*wide); i < n; i++ {
			unit := uint16(some[i*wide])
			if wide == 2 {
				unit |= uint16(some[i*wide+1]) << 8
			}
			units = append(units, unit)
		}
		left -= n
	}
	if spoken < 0 || spoken > mostOfOneRecord*len(p.all)+mostOfOneRecord {
		p.broken = true
	}
	if !p.broken {
		p.take(4*styles + spoken)
	}

	return string(utf16.Decode(units))
}

func (b *oldBook) style(data []byte) shown {
	at := int(binary.LittleEndian.Uint16(data))
	if at >= len(b.styles) {
		return asNumber
	}
	if how, ok := b.formats[b.styles[at]]; ok {
		return how
	}

	return builtIn(strconv.Itoa(int(b.styles[at])))
}

func (b *oldBook) sheets() []string { return b.names }

// rows puts together the cells of each row, which come in order in every file of Excel.
func (b *oldBook) rows(ctx context.Context, sheet string, columns int) iter.Seq2[line, error] {
	return func(yield func(line, error) bool) {
		row, waits := line{}, -1
		fail := func(reason string, details ...any) { yield(line{}, refuse(reason, details...)) }
		put := func(number, column int, value string) bool {
			if number+1 != row.number {
				if number+1 < row.number {
					fail("invalid_file")

					return false
				}
				if len(row.cells) > 0 && !yield(row, nil) {
					return false
				}
				row = line{number: number + 1}
			}
			if value == "" {
				return true
			}
			if column >= columns {
				fail("too_many_columns", "columns", column+1, "limit", columns)

				return false
			}
			for len(row.cells) <= column {
				row.cells = append(row.cells, "")
			}
			row.cells[column] = value

			return true
		}
		for one, err := range b.records(ctx, b.starts[sheet]) {
			if err != nil {
				yield(line{}, err)

				return
			}
			data := one.data
			size, isCell := map[uint16]int{
				recordShared: 10, recordNumber: 14, recordLabel: 9, recordTruth: 8, recordSmall: 10, recordNumbers: 6, recordFormula: 20,
			}[one.kind]
			if isCell && len(data) < size {
				fail("invalid_file")

				return
			}
			value, number, column := "", 0, 0
			if isCell {
				number, column = int(binary.LittleEndian.Uint16(data)), int(binary.LittleEndian.Uint16(data[2:]))
			}
			real := func(at int, style []byte) string {
				return written(math.Float64frombits(binary.LittleEndian.Uint64(data[at:])), b.style(style), b.since)
			}
			switch one.kind {
			case recordShared:
				at := int(binary.LittleEndian.Uint32(data[6:]))
				if at >= len(b.strings) {
					fail("invalid_file")

					return
				}
				value = b.strings[at]
			case recordNumber:
				value = real(6, data[4:])
			case recordLabel:
				value = (&pieces{all: [][]byte{data[6:]}}).text()
			case recordTruth:
				if data[7] != 0 {
					fail("cell_error", "row", number+1)

					return
				}
				value = strconv.FormatBool(data[6] != 0)
			case recordSmall:
				value = written(small(binary.LittleEndian.Uint32(data[6:])), b.style(data[4:]), b.since)
			case recordNumbers: // many cells, and the last column at the end
				for at := 4; at+6 <= len(data)-2; at += 6 {
					text := written(small(binary.LittleEndian.Uint32(data[at+2:])), b.style(data[at:]), b.since)
					if !put(number, column, text) {
						return
					}
					column++
				}

				continue
			case recordFormula:
				if result := data[6:14]; result[6] != 0xff || result[7] != 0xff {
					value = real(6, data[4:])
				} else if result[0] == 0 { // the text is in the next record
					waits = column
				} else if result[0] == 1 {
					value = strconv.FormatBool(result[2] != 0)
				} else if result[0] == 2 {
					fail("cell_error", "row", number+1)

					return
				}
				if !put(number, column, value) {
					return
				}
				row.formulas++

				continue
			case recordText:
				if waits < 0 {
					continue
				}
				if len(data) < 3 {
					fail("invalid_file")

					return
				}
				value, number, column, waits = (&pieces{all: [][]byte{data}}).text(), row.number-1, waits, -1
			default:
				continue
			}
			if !put(number, column, value) {
				return
			}
		}
		if len(row.cells) > 0 {
			yield(row, nil)
		}
	}
}

// small is a number in 30 bits: a whole one or the first half of a real one, and maybe a hundred
// times larger than what it says.
func small(bits uint32) float64 {
	value := math.Float64frombits(uint64(bits&^3) << 32)
	if bits&2 != 0 {
		value = float64(int32(bits) >> 2)
	}
	if bits&1 != 0 {
		value /= 100
	}

	return value
}
