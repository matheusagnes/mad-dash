package transport

import (
	"bufio"
	"bytes"
	"math"
	"reflect"
	"strings"
	"testing"
)

func TestTheTextsOfSybaseStayTexts(t *testing.T) {
	for value, want := range map[any]string{
		"it's": "'it''s'", `a\`: `'a\'`, "a\\\nb": "'a\\'+'\nb'", "?": "'?'", nil: "null",
		true: "1", int64(-3): "-3", 0.5: "5e-01",
	} {
		if got, err := sybaseLiteral(value); err != nil || got != want {
			t.Errorf("%v is %s (%v), want %s", value, got, err, want)
		}
	}
	for _, value := range []any{"a\x00b", []byte("x")} {
		if got, err := sybaseLiteral(value); err == nil {
			t.Errorf("%v is %s", value, got)
		}
	}
}

func TestTheCellsOfSybase(t *testing.T) {
	c := &sybaseConnection{}
	for _, cell := range []struct {
		column sybaseColumn
		raw    string
		want   any
	}{
		{sybaseColumn{kind: 0x26}, "\xff\xff", int64(-1)},
		{sybaseColumn{kind: 0x30}, "\xff", int64(255)},
		{sybaseColumn{kind: 0x43}, strings.Repeat("\xff", 8), uint64(math.MaxUint64)},
		{sybaseColumn{kind: 0x6c, scale: 2}, "\x01\x04\xd2", "-12.34"},
		{sybaseColumn{kind: 0x6c, scale: 3}, "\x00\x01", "0.001"},
		{sybaseColumn{kind: 0x6e}, "\x00\x00\x00\x00\x10\x27\x00\x00", "1.0000"},
		{sybaseColumn{kind: 0x6e}, "\xff\xff\xff\xff\xf0\xd8\xff\xff", "-1.0000"},
		{sybaseColumn{kind: 0x7b}, "\xff\xff\xff\xff", "1899-12-31"},
		{sybaseColumn{kind: 0x6f}, "\x01\x00\x00\x00\x96\x00\x00\x00", "1900-01-02 00:00:00.5"},
		{sybaseColumn{kind: 0xe1, user: 35}, "o\x00i\x00", "oi"},
	} {
		if got := c.cell(&cell.column, []byte(cell.raw)); !reflect.DeepEqual(got, cell.want) {
			t.Errorf("%#x with %q is %#v, want %#v", cell.column.kind, cell.raw, got, cell.want)
		}
	}
}

// What a server says is never more than what it sends.
func FuzzTheMessagesOfSybase(f *testing.F) {
	f.Add([]byte("\xee\x0b\x00\x01\x00\x01a\x00\x07\x00\x00\x00\x38\x00\xd1\x01\x00\x00\x00\xfd\x00\x00\x00\x00\x00\x00\x00\x00"))
	f.Add([]byte("\xe3\x08\x00\x03\x04utf8\x00\xe5\xff\xff"))
	f.Fuzz(func(t *testing.T, sent []byte) {
		c := &sybaseConnection{most: 1 << 16}
		var packets bytes.Buffer
		for part := range bytes.Lines(sent) {
			if len(part) < 60_000 {
				packets.Write([]byte{4, 0, byte((len(part) + sybaseHeader) >> 8), byte(len(part) + sybaseHeader), 0, 0, 0, 0})
				packets.Write(part)
			}
		}
		c.from = &sybasePackets{from: bufio.NewReader(&packets)}
		for range 1000 {
			if _, err := c.next(); err != nil {
				return
			}
		}
	})
}

func TestTheKeysOfSybaseAreAsked(t *testing.T) {
	foreign := catalogs[Sybase].foreign
	for _, part := range []string{"WHEN 16 THEN col_name(r.tableid, fokey16)", "WHEN 1 THEN col_name(r.reftabid, refkey1)", "SELECT 1 AS k UNION ALL SELECT 2"} {
		if !strings.Contains(foreign, part) {
			t.Errorf("%s is not in %s", part, foreign)
		}
	}
	if primary := catalogs[Sybase].primary; !strings.Contains(primary, "index_col(o.name, i.indid, 1), index_col(o.name, i.indid, 2)") {
		t.Error(primary)
	}
}
