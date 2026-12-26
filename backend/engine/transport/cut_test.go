package transport

import (
	"bufio"
	"bytes"
	"database/sql/driver"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"reflect"
	"strings"
	"testing"
)

// drawn reads all the rows as database/sql does.
func drawn(rows driver.Rows) (all [][]driver.Value, err error) {
	for {
		row := make([]driver.Value, len(rows.Columns()))
		if err := rows.Next(row); err != nil {
			return all, err
		}
		all = append(all, row)
	}
}

// isCut says whether an answer that did not come whole says so. The end of the rows is io.EOF.
func isCut(err error) bool { return err != nil && err != io.EOF }

func TestAnAnswerOfSybaseThatIsCutIsNotAnAnswer(t *testing.T) {
	long := strings.Repeat("ação ", 60)
	names, row := []byte{}, []byte{sybaseRow}
	columns := []struct {
		kind       byte
		size, cell string
		want       any
	}{
		{0x32, "", "\x01", true},
		{0x6a, "\x05\x09\x02", "\x05\x01\x00\x00\x04\xd2", "-12.34"},
		{0x6c, "\x05\x09\x02", "\x02\x00\x01", "0.01"},
		{0x38, "", "\x07\x00\x00\x00", int64(7)},
		{0x26, "\x08", "\x08\x07\x00\x00\x00\x00\x00\x00\x00", int64(7)},
		{0x43, "", "\x07\x00\x00\x00\x00\x00\x00\x00", uint64(7)},
		{0x3e, "", "\x00\x00\x00\x00\x00\x00\xf8\x3f", 1.5},
		{0x6d, "\x04", "\x04\x00\x00\xc0\x3f", float32(1.5)},
		{0x3c, "", "\x00\x00\x00\x00\x10\x27\x00\x00", "1.0000"},
		{0x31, "", "\x01\x00\x00\x00", "1900-01-02"},
		{0x33, "", "\x96\x00\x00\x00", "00:00:00.5"},
		{0x3d, "", "\x01\x00\x00\x00\x96\x00\x00\x00", "1900-01-02 00:00:00.5"},
		{0x3a, "", "\x01\x00\x01\x00", "1900-01-02 00:01:00"},
		{0x6f, "\x08", "\x00", nil},
		{0xbc, "\x08\x06", "\x08\x40\x42\x0f\x00\x00\x00\x00\x00", "00:00:01"},
		{0x27, "\xff", "\x02oi", "oi"},
		{0xaf, "\xff\xff\x00\x00", string(binary.LittleEndian.AppendUint32(nil, uint32(len(long)))) + long, long},
		{0x23, "\xff\xff\x00\x00\x01\x00t", "\x10" + strings.Repeat("p", 24) + string(binary.LittleEndian.AppendUint32(nil, uint32(len(long)))) + long, long},
	}
	names = binary.LittleEndian.AppendUint16(names, uint16(len(columns)))
	var want []driver.Value
	for _, column := range columns {
		names = append(names, "\x01a\x00\x00\x00\x00\x00"+string([]byte{column.kind})+column.size+"\x00"...)
		row = append(row, column.cell...)
		want = append(want, column.want)
	}
	said := binary.LittleEndian.AppendUint16([]byte{sybaseColumns}, uint16(len(names)))
	said = append(append(append(said, names...), row...), sybaseDone, 0, 0, 0, 0, 1, 0, 0, 0)
	packet := func(body []byte) []byte {
		return append(binary.BigEndian.AppendUint16([]byte{4, sybaseLast}, uint16(len(body)+sybaseHeader)), append(make([]byte, 4), body...)...)
	}
	read := func(sent []byte) ([][]driver.Value, error) {
		c := &sybaseConnection{from: &sybasePackets{from: bufio.NewReader(bytes.NewReader(sent))}}
		rows := &sybaseRows{connection: c, ctx: t.Context()}
		if err := rows.begin(); err != nil {
			return nil, err
		}

		return drawn(rows)
	}

	if got, err := read(packet(said)); err != io.EOF || !reflect.DeepEqual(got, [][]driver.Value{want}) {
		t.Fatalf("%v, %v\nwant %v", got, err, want)
	}
	for end := range len(packet(said)) {
		if _, err := read(packet(said)[:end]); !isCut(err) {
			t.Errorf("the connection fell after %d bytes, and it says %v", end, err)
		}
	}
	for end := range said {
		if _, err := read(packet(said[:end])); !isCut(err) {
			t.Errorf("the server said %d bytes, and it says %v", end, err)
		}
	}
}

func TestAnAnswerOfVerticaThatIsCutIsNotAnAnswer(t *testing.T) {
	column := func(name, table string, kind uint32) string {
		return name + "\x00" + table + "\x00\x01\x00" + string(binary.BigEndian.AppendUint32(nil, kind)) + strings.Repeat("\x00", 12)
	}
	none := strings.Repeat("\x00", 8)
	heads := "\x00\x05\x00\x00\x00\x01\x00\x00\x00\x09box\x00" + column("a", none, verticaTruth) + column("b", none, verticaInteger) +
		column("c", none, verticaFloat) + column("d", "\x00\x00\x00\x00\x00\x00\x00\x01public\x00t\x00", 9) +
		"e\x00" + none + "\x00\x01\x01\x00\x00\x00\x00" + strings.Repeat("\x00", 12)
	cell := func(text string) string {
		return string(binary.BigEndian.AppendUint32(nil, uint32(len(text)))) + text
	}
	cells := "\x00\x05" + cell("t") + cell("7") + cell("1.5") + cell("ação") + "\xff\xff\xff\xff"
	want := []driver.Value{true, int64(7), 1.5, "ação", nil}
	said := func(heads, cells string) []byte {
		var all []byte
		for _, one := range []message{{'2', nil}, {'T', []byte(heads)}, {'D', []byte(cells)}, {'C', []byte("SELECT\x00")}, {'Z', []byte("I")}} {
			all = append(binary.BigEndian.AppendUint32(append(all, one.kind), uint32(len(one.body)+4)), one.body...)
		}

		return all
	}
	read := func(sent []byte) ([][]driver.Value, error) {
		rows := &verticaRows{connection: &verticaConnection{server: &vertica{}, from: bufio.NewReader(bytes.NewReader(sent))}}
		var err error
		if rows.first, err = rows.row(); err != nil {
			return nil, err
		}

		return drawn(rows)
	}

	whole := said(heads, cells)
	if got, err := read(whole); err != io.EOF || !reflect.DeepEqual(got, [][]driver.Value{want}) {
		t.Fatalf("%v, %v\nwant %v", got, err, want)
	}
	for end := range whole {
		if _, err := read(whole[:end]); !isCut(err) {
			t.Errorf("the connection fell after %d bytes, and it says %v", end, err)
		}
	}
	for end := range heads {
		if _, err := read(said(heads[:end], cells)); !isCut(err) {
			t.Errorf("the columns have %d bytes, and it says %v", end, err)
		}
	}
	for end := range cells {
		if _, err := read(said(heads, cells[:end])); !isCut(err) {
			t.Errorf("the row has %d bytes, and it says %v", end, err)
		}
	}
	if _, err := read(append(said(heads, cells)[:len(whole)-6], said("\x00\x00", cells)...)); !isCut(err) {
		t.Errorf("the columns changed in the middle, and it says %v", err)
	}

	parameters := "\x00\x02\x00\x00\x00\x01\x00\x00\x00\x09box\x00" + "\x00\x00\x00\x00\x06\x00\x00\x00\x00\x00\x00" + "\x01\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00"
	if kinds, err := verticaParameters([]byte(parameters)); err != nil || !reflect.DeepEqual(kinds, []uint32{6, 9}) {
		t.Errorf("%v, %v", kinds, err)
	}
	for end := range parameters {
		if kinds, err := verticaParameters([]byte(parameters[:end])); err == nil {
			t.Errorf("%d bytes of the parameters are %v", end, kinds)
		}
	}
	refused := "SERROR\x00C42601\x00Msyntax error\x00\x00"
	for end := range refused {
		if _, answered := errors.AsType[*ServerError](verticaError([]byte(refused[:end]))); !answered {
			t.Errorf("%d bytes of an error are none", end)
		}
	}
}

// fallen is a connection through a tunnel that is not there any more.
type fallen struct{ net.Conn }

func (fallen) Write([]byte) (int, error) { return 0, io.EOF }

// Otherwise it is not one to connect again after.
func TestATunnelThatFellIsNotTheEndOfTheRows(t *testing.T) {
	for name, err := range map[string]error{
		"Vertica": (&verticaConnection{network: fallen{}}).send(message{'Q', []byte("SELECT 1")}),
		"SAP ASE": (&sybaseConnection{network: fallen{}, packet: 512}).send(1, []byte("SELECT 1")),
	} {
		if !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
