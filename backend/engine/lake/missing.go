package lake

import (
	"bufio"
	"compress/gzip"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
)

// MissingFile is where the engine leaves the keys of a delivery that the lake does not have.
const MissingFile = "missing.json.gz"

// Missing reads them, a few at a time.
type Missing struct {
	table *Table
	file  *os.File
	lines *jsontext.Decoder
}

func OpenMissing(path string, table *Table) (*Missing, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	plain, err := gzip.NewReader(file)
	if err != nil {
		return nil, errors.Join(err, file.Close())
	}

	return &Missing{table: table, file: file, lines: jsontext.NewDecoder(bufio.NewReader(plain))}, nil
}

func (m *Missing) Close() error { return m.file.Close() }

// Skip goes over the ones that were read before.
func (m *Missing) Skip(keys int) error {
	for range keys {
		if err := m.lines.SkipValue(); err != nil {
			return err
		}
	}

	return nil
}

// Next gives up to so many keys, and none when there are no more.
func (m *Missing) Next(most int) ([][]Mark, error) {
	var keys [][]Mark
	for len(keys) < most {
		var line map[string]string
		if err := json.UnmarshalDecode(m.lines, &line); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, err
		}
		key := make([]Mark, len(m.table.Key))
		for i, name := range m.table.Key {
			key[i] = Mark{Text: line[name], IsText: true}
			if kind := m.table.column(name).Type; kind == Integer || kind == Bigint {
				number, err := strconv.ParseInt(line[name], 10, 64)
				if err != nil {
					return nil, fmt.Errorf("the key %q: %w", name, err)
				}
				key[i] = Mark{Number: number}
			}
		}
		keys = append(keys, key)
	}

	return keys, nil
}
