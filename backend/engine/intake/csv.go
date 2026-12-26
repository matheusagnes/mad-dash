package intake

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"iter"
	"strings"
	"unicode/utf8"
)

// line is a row of a file. The blank ones are counted, and not given.
type line struct {
	number   int // as a spreadsheet shows it
	cells    []string
	formulas int
}

var byteOrderMark = []byte("\ufeff")

// textRows reads a CSV. It takes what spreadsheets and people write: any line ending, and
// quotes in the middle of a text.
func textRows(ctx context.Context, open func() io.Reader) iter.Seq2[line, error] {
	return func(yield func(line, error) bool) {
		in := bufio.NewReader(whileWanted{ctx, open()})
		if start, _ := in.Peek(len(byteOrderMark)); bytes.Equal(start, byteOrderMark) {
			in.Discard(len(byteOrderMark))
		}
		delimiter := delimiter(whileWanted{ctx, open()})
		for number := 1; ; number++ {
			cells, err := record(in, delimiter)
			if err == io.EOF {
				return
			}
			if err != nil {
				yield(line{}, asRefusal(err, number))

				return
			}
			if len(cells) == 1 && strings.TrimSpace(cells[0]) == "" {
				continue
			}
			for _, cell := range cells {
				if !utf8.ValidString(cell) {
					yield(line{}, refuse("encoding"))

					return
				}
			}
			if !yield(line{number: number, cells: cells}, nil) {
				return
			}
		}
	}
}

var errUnclosed = errors.New("a quotation mark is never closed")

func asRefusal(err error, row int) error {
	if err == errUnclosed {
		return refuse("unclosed_quote", "row", row)
	}

	return err
}

// record reads one row, or gives io.EOF when there are no more.
func record(in *bufio.Reader, delimiter byte) ([]string, error) {
	var cells []string
	var cell []byte
	quoted, started := false, false
	for {
		b, err := in.ReadByte()
		if err == io.EOF {
			switch {
			case quoted:
				return nil, errUnclosed
			case !started:
				return nil, io.EOF
			}

			return append(cells, string(cell)), nil
		}
		if err != nil {
			return nil, err
		}
		started = true
		switch {
		case b == '"' && quoted:
			if next, _ := in.Peek(1); len(next) == 1 && next[0] == '"' {
				in.Discard(1)
				cell = append(cell, b)
			} else {
				quoted = false
			}
		case quoted:
			cell = append(cell, b)
		case b == '"' && len(bytes.TrimSpace(cell)) == 0:
			quoted, cell = true, cell[:0]
		case b == delimiter:
			cells, cell = append(cells, string(cell)), cell[:0]
		case b == '\r' || b == '\n':
			if next, _ := in.Peek(1); b == '\r' && len(next) == 1 && next[0] == '\n' {
				in.Discard(1)
			}

			return append(cells, string(cell)), nil
		default:
			cell = append(cell, b)
		}
	}
}

// delimiter is the one that makes the most columns of the first line with anything in it.
func delimiter(file io.Reader) byte {
	const most = 64 << 10

	start, _ := io.ReadAll(io.LimitReader(file, most))
	counts := map[byte]int{}
	quoted := false
	for _, b := range bytes.TrimSpace(bytes.TrimPrefix(start, byteOrderMark)) {
		if b == '"' {
			quoted = !quoted
		}
		if quoted {
			continue
		}
		if b == '\n' || b == '\r' {
			break
		}
		counts[b]++
	}
	best := byte(',')
	for _, candidate := range []byte{';', '\t'} {
		if counts[candidate] > counts[best] {
			best = candidate
		}
	}

	return best
}
