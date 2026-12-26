package lake

import (
	"bufio"
	"compress/gzip"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
)

// File has rows on their way to the lake: a JSON object in each line, compressed. It only has
// its name when it is whole.
type File struct {
	path    string
	columns []Column
	names   [][]byte
	hide    *Hider

	file  *os.File
	gzip  *gzip.Writer
	lines *bufio.Writer
	line  []byte
	Rows  int64
}

const unfinished = ".unfinished"

func Create(path string, columns []Column, hide *Hider) (*File, error) {
	names := make([][]byte, len(columns))
	for i, column := range columns {
		name, err := jsontext.AppendQuote(nil, column.Name)
		if err != nil {
			return nil, fmt.Errorf("the column %q: %w", column.Name, err)
		}
		names[i] = append(name, ':')
	}
	file, err := os.Create(path + unfinished)
	if err != nil {
		return nil, err
	}
	// The files live for a minute, on the same machine.
	compressed, err := gzip.NewWriterLevel(file, gzip.BestSpeed)
	if err != nil {
		return nil, err
	}

	return &File{
		path: path, columns: columns, names: names, hide: hide,
		file: file, gzip: compressed, lines: bufio.NewWriterSize(compressed, 64<<10),
	}, nil
}

// Add writes the cells of a row, in the order of the columns. The rows of a person who was erased
// are left out.
func (f *File) Add(row []any) error {
	if f.hide.erased(f.columns, row) {
		return nil
	}
	line := append(f.line[:0], '{')
	for i, column := range f.columns {
		cell := f.hide.treat(column, value(column.Type, row[i]))
		if cell == nil {
			continue // what is not there is null
		}
		if len(line) > 1 {
			line = append(line, ',')
		}
		line = append(line, f.names[i]...)
		var err error
		if line, err = appendCell(line, cell); err != nil {
			return fmt.Errorf("the column %q: %w", column.Name, err)
		}
	}
	f.line = append(line, '}', '\n')
	f.Rows++
	_, err := f.lines.Write(f.line)

	return err
}

func appendCell(line []byte, cell any) ([]byte, error) {
	switch cell := cell.(type) {
	case string:
		return jsontext.AppendQuote(line, cell)
	case int64:
		return strconv.AppendInt(line, cell, 10), nil
	case bool:
		return strconv.AppendBool(line, cell), nil
	case float64:
		if math.IsNaN(cell) || math.IsInf(cell, 0) {
			return append(line, "null"...), nil
		}

		return strconv.AppendFloat(line, cell, 'g', -1, 64), nil
	}

	return nil, fmt.Errorf("a %T cannot be copied", cell)
}

// AppendRow writes a row as Add does, of columns that hide nothing.
func AppendRow(line []byte, columns []Column, row []any) ([]byte, error) {
	line = append(line, '{')
	for i, column := range columns {
		cell := value(column.Type, row[i])
		if cell == nil {
			continue
		}
		if line[len(line)-1] != '{' {
			line = append(line, ',')
		}
		var err error
		if line, err = jsontext.AppendQuote(line, column.Name); err == nil {
			line, err = appendCell(append(line, ':'), cell)
		}
		if err != nil {
			return nil, fmt.Errorf("the column %q: %w", column.Name, err)
		}
	}

	return append(line, '}'), nil
}

// Done gives the file its name.
func (f *File) Done() error {
	err := errors.Join(f.lines.Flush(), f.gzip.Close(), f.file.Sync(), f.file.Close())
	if err != nil {
		return errors.Join(err, os.Remove(f.path+unfinished))
	}

	return os.Rename(f.path+unfinished, f.path)
}

// Discard is for a file that will not be used. After Done it does nothing.
func (f *File) Discard() {
	f.file.Close()
	os.Remove(f.path + unfinished)
}
