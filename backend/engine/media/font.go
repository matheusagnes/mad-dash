package media

import (
	"bytes"
	"encoding/binary"
	"strings"
	"unicode"
	"unicode/utf16"
)

// Font reads a TrueType or an OpenType font, which browsers and the makers of PDF take. The
// browser checks the rest of it before using it.
func Font(content []byte) (*File, error) {
	kind := ""
	switch {
	case bytes.HasPrefix(content, []byte("\x00\x01\x00\x00")):
		kind = TTF
	case bytes.HasPrefix(content, []byte("OTTO")):
		kind = OTF
	default:
		return nil, refuse("type", "The file is not a TrueType or an OpenType font.")
	}
	broken := refuse("broken", "The font cannot be read.")
	if len(content) < 12 {
		return nil, broken
	}
	tables := map[string][]byte{}
	count := int(binary.BigEndian.Uint16(content[4:]))
	if count == 0 || 12+16*count > len(content) {
		return nil, broken
	}
	for i := range count {
		entry := content[12+16*i:]
		start, size := uint64(binary.BigEndian.Uint32(entry[8:])), uint64(binary.BigEndian.Uint32(entry[12:]))
		if start+size > uint64(len(content)) {
			return nil, broken
		}
		tables[string(entry[:4])] = content[start : start+size]
	}
	for _, needed := range []string{"cmap", "head", "hhea", "hmtx", "maxp", "name"} {
		if tables[needed] == nil {
			return nil, broken
		}
	}
	name := family(tables["name"])
	if name == "" {
		return nil, broken
	}

	return &File{Type: kind, Name: name, Content: content}, nil
}

// family is the name of the font: the one that Windows reads, which every font has.
func family(table []byte) string {
	if len(table) < 6 {
		return ""
	}
	count, texts := int(binary.BigEndian.Uint16(table[2:])), int(binary.BigEndian.Uint16(table[4:]))
	best, rank := "", 0
	for i := range count {
		if 6+12*(i+1) > len(table) {
			break
		}
		record := table[6+12*i:]
		field := func(n int) int { return int(binary.BigEndian.Uint16(record[2*n:])) }
		start := texts + field(5)
		if field(0) != 3 || start+field(4) > len(table) {
			continue
		}
		// 16 is the whole family, and 1 may have the weight in it.
		points := map[int]int{16: 2, 1: 1}[field(3)]
		if points <= rank {
			continue
		}
		units := make([]uint16, field(4)/2)
		for j := range units {
			units[j] = binary.BigEndian.Uint16(table[start+2*j:])
		}
		text := strings.TrimSpace(strings.Map(func(r rune) rune {
			if unicode.IsPrint(r) {
				return r
			}

			return -1
		}, string(utf16.Decode(units))))
		if runes := []rune(text); len(runes) > 60 {
			text = string(runes[:60])
		}
		if text != "" {
			best, rank = text, points
		}
	}

	return best
}
