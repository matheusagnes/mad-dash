package transport

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/md5"
	"crypto/sha512"
	"crypto/tls"
	"database/sql/driver"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"app/engine/guard"
	"app/engine/sqltext"
)

// Vertica talks as PostgreSQL does, with a few messages of its own: how it asks for a password, and
// how it describes parameters and columns. Its driver for Go keeps every answer whole, and tells the
// server the name of this machine and of who runs it, so this is not made with it.
const (
	verticaStartup  = 3<<16 | 5
	verticaProtocol = 3<<16 | 15
	verticaTLS      = 80877103
	verticaCancel   = 80877102
	// How it asks for the password.
	verticaClear  = 3
	verticaMD5    = 5
	verticaSHA512 = 66048
	// The types that are not a text here.
	verticaTruth   = 5
	verticaInteger = 6
	verticaFloat   = 7
)

var verticaTypes = map[uint32]string{
	verticaTruth: "BOOLEAN", verticaInteger: "INTEGER", verticaFloat: "FLOAT", 8: "CHAR", 9: "VARCHAR", 10: "DATE", 11: "TIME",
	12: "TIMESTAMP", 13: "TIMESTAMPTZ", 14: "INTERVAL", 15: "TIMETZ", 16: "NUMERIC", 17: "VARBINARY", 20: "UUID", 114: "INTERVAL YEAR TO MONTH",
	115: "LONG VARCHAR", 116: "LONG VARBINARY", 117: "BINARY",
}

func openVertica(source Source, settings Settings) (engine, error) {
	encryption, err := source.Encryption()
	if err != nil {
		return nil, err
	}
	server := &vertica{source: source, dial: settings.Dial, encryption: encryption, timeout: settings.Connect}
	if settings.Answer > 0 {
		server.most = settings.Answer + 1<<20 // a row is whole in memory before any of it is counted
	}
	opened := openStandard(server, settings, func(ctx context.Context, connection driver.Conn) (driver.Conn, error) {
		statements := []string{"SET TIME ZONE TO 'UTC'"}
		if source.Schema != "" {
			statements = append(statements, `SET SEARCH_PATH TO "`+strings.ReplaceAll(source.Schema, `"`, `""`)+`"`)
		}
		for _, statement := range statements {
			if err := connection.(*verticaConnection).do(ctx, statement); err != nil {
				return nil, err
			}
		}

		return connection, nil
	})
	opened.versionQuery = "SELECT version()"
	opened.counter = sqltext.PageRow
	opened.expired = func(err error) bool {
		refused, ok := errors.AsType[*ServerError](err)

		return ok && refused.Code == "57014"
	}
	opened.stop = func(connection any) {
		if connection, ok := connection.(*verticaConnection); ok {
			connection.stop()
		}
	}
	opened.accept = verticaTyped
	if source.ReadOnly {
		// Creating a table ends the transaction first, and is done.
		opened.undo, opened.transaction.ReadOnly = true, true
		opened.accept = func(query string) (string, error) {
			if err := guard.Validate(strings.TrimPrefix(query, "EXPLAIN "), Vertica); err != nil {
				return "", err
			}

			return verticaTyped(query)
		}
		opened.lost = func(err error) bool { return errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed) }
	}

	return opened, nil
}

// verticaTyped gives a type to the values that are only asked whether they are there. The server
// refuses one when nothing around it says its type.
func verticaTyped(query string) (string, error) {
	tokens, err := sqltext.Dialects(Vertica)[0].Tokens(query)
	if err != nil {
		return "", err
	}
	for i := len(tokens) - 2; i >= 0; i-- {
		if at := tokens[i].Offset; tokens[i].Text == "?" && tokens[i+1].Is("is") {
			query = query[:at] + "cast(? as varchar(65000))" + query[at+1:]
		}
	}

	return query, nil
}

// vertica is a server to connect to.
type vertica struct {
	source     Source
	dial       DialFunc
	encryption *tls.Config
	timeout    time.Duration
	most       int // bytes in one message
}

func (v *vertica) Driver() driver.Driver { return nil }

func (v *vertica) Connect(ctx context.Context) (driver.Conn, error) {
	network, err := v.dial(ctx, "tcp", v.source.address(Ports[Vertica]))
	if err != nil {
		return nil, err
	}
	c := &verticaConnection{server: v, network: network}
	// Whoever gives up closes the connection, which wakes up what waits for the server.
	defer context.AfterFunc(ctx, func() { network.Close() })()
	if err := c.enter(ctx); err != nil {
		network.Close()

		return nil, err
	}

	return c, nil
}

// verticaConnection is used by one query at a time.
type verticaConnection struct {
	server  *vertica
	network net.Conn
	from    *bufio.Reader
	process []byte // what stops a query of this one, from another connection
	broken  bool
	asked   int // how many queries, each with a name of its own: one without a name is not kept until its values come
}

func (c *verticaConnection) enter(ctx context.Context) error {
	if c.server.encryption != nil {
		if _, err := c.network.Write(binary.BigEndian.AppendUint32([]byte{0, 0, 0, 8}, verticaTLS)); err != nil {
			return err
		}
		var answer [1]byte
		if _, err := io.ReadFull(c.network, answer[:]); err != nil {
			return err
		}
		switch {
		case answer[0] == 'S':
			encrypted := tls.Client(c.network, c.server.encryption)
			if err := encrypted.HandshakeContext(ctx); err != nil {
				return err
			}
			c.network = encrypted
		case c.server.source.TLS.mode() != Prefer:
			return errors.New("server refused TLS connection")
		}
	}
	c.from = bufio.NewReader(c.network)

	source := c.server.source
	hello := binary.BigEndian.AppendUint32(nil, verticaStartup)
	hello = append(hello, "protocol_version\x00"...)
	hello = append(binary.BigEndian.AppendUint32(hello, verticaProtocol), 0)
	for _, pair := range [][2]string{
		{"user", source.Username}, {"database", source.Database}, {"client_type", "mad-dash"}, {"client_label", "mad-dash"},
		{"autocommit", "on"}, {"protocol_compat", "VER"},
	} {
		if strings.ContainsRune(pair[1], 0) {
			return errors.New("a name has a character that no name has")
		}
		hello = append(hello, pair[0]+"\x00"+pair[1]+"\x00"...)
	}
	if err := c.send(message{0, append(hello, 0)}); err != nil {
		return err
	}
	for {
		got, err := c.receive()
		if err != nil {
			return err
		}
		switch got.kind {
		case 'R':
			err = c.identify(got.body)
		case 'K':
			c.process = got.body
		case 'E':
			return verticaError(got.body)
		case 'Z':
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// identify answers to how the server asks for the password.
func (c *verticaConnection) identify(asked []byte) error {
	const kind = 4
	if len(asked) < kind {
		return errVertica
	}
	how, salt, password := binary.BigEndian.Uint32(asked), asked[kind:], c.server.source.Password
	switch {
	case how == 0:
		return nil
	case how == verticaClear:
		if _, encrypted := c.network.(*tls.Conn); !encrypted {
			return errors.New("the server asked for the password as it is, over a connection without encryption")
		}
	case how == verticaMD5 && len(salt) >= 4:
		first := md5.Sum([]byte(password + c.server.source.Username))
		second := md5.Sum(append(hex.AppendEncode(nil, first[:]), salt[:4]...))
		password = "md5" + hex.EncodeToString(second[:])
	case how == verticaSHA512 && len(salt) >= 8: // the salt of the session, the length of the one of the user, and that one
		first := sha512.Sum512(append([]byte(password), salt[8:]...))
		second := sha512.Sum512(append(hex.AppendEncode(nil, first[:]), salt[:4]...))
		password = "sha512" + hex.EncodeToString(second[:])
	default:
		return &ServerError{Engine: Vertica, Code: "28000", Message: fmt.Sprintf("the server asks to sign in in a way that is not a password (%d)", how)}
	}

	return c.send(message{'p', append([]byte(password), 0)})
}

type message struct {
	kind byte // zero for the first of a connection
	body []byte
}

func (c *verticaConnection) send(all ...message) error {
	var out []byte
	for _, one := range all {
		if one.kind != 0 {
			out = append(out, one.kind)
		}
		out = append(binary.BigEndian.AppendUint32(out, uint32(len(one.body)+4)), one.body...)
	}
	_, err := c.network.Write(out)

	return unfinished(err) // a tunnel that fell says it here too
}

var errVertica = errors.New("the server does not talk as Vertica does")

func (c *verticaConnection) receive() (message, error) {
	var head [5]byte
	if _, err := io.ReadFull(c.from, head[:]); err != nil {
		return message{}, unfinished(err)
	}
	size := int64(binary.BigEndian.Uint32(head[1:])) - 4
	if size < 0 {
		return message{}, errVertica
	}
	if most := int64(c.server.most); most > 0 && size > most {
		return message{}, ErrTooLarge
	}
	// What the server says of the size is only room when it comes.
	var body bytes.Buffer
	if _, err := io.CopyN(&body, c.from, size); err != nil {
		return message{}, unfinished(err)
	}

	return message{head[0], body.Bytes()}, nil
}

// unfinished tells a connection that fell from the end of the rows, which is what io.EOF says to who
// reads them.
func unfinished(err error) error {
	if err == io.EOF {
		return io.ErrUnexpectedEOF
	}

	return err
}

func (c *verticaConnection) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if c.broken {
		return nil, driver.ErrBadConn
	}
	values := make([][]byte, len(args))
	for i, arg := range args {
		if truth, ok := arg.Value.(bool); ok { // any word is true to it
			if values[i] = []byte("0"); truth {
				values[i] = []byte("1")
			}

			continue
		}
		var err error
		if values[i], err = text(arg.Value); err != nil {
			return nil, fmt.Errorf("parameter %d: %w", i+1, err)
		}
	}
	rows := &verticaRows{connection: c}
	rows.leave = context.AfterFunc(ctx, func() { c.network.SetDeadline(time.Unix(1, 0)) })
	if err := rows.begin(query, values); err != nil {
		rows.finish()
		if rows.err != nil && !c.broken {
			c.fail(rows.drain())
		}

		return nil, cmp.Or(ctx.Err(), err)
	}

	return rows, nil
}

// fail remembers that the connection has no use after an error that is not an answer of the server.
func (c *verticaConnection) fail(err error) error {
	if _, answered := errors.AsType[*ServerError](err); err != nil && !answered {
		c.broken = true
	}

	return err
}

func (c *verticaConnection) do(ctx context.Context, statement string) error {
	rows, err := c.QueryContext(ctx, statement, nil)
	if err != nil {
		return err
	}

	return rows.Close()
}

func (c *verticaConnection) BeginTx(ctx context.Context, options driver.TxOptions) (driver.Tx, error) {
	statement := "START TRANSACTION"
	if options.ReadOnly {
		statement += " READ ONLY"
	}

	return c, c.do(ctx, statement)
}

func (c *verticaConnection) Commit() error { return c.end("COMMIT") }

func (c *verticaConnection) Rollback() error { return c.end("ROLLBACK") }

func (c *verticaConnection) end(how string) error {
	if c.broken {
		return driver.ErrBadConn
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	return c.do(ctx, how)
}

func (c *verticaConnection) Begin() (driver.Tx, error) {
	return c.BeginTx(context.Background(), driver.TxOptions{})
}

func (c *verticaConnection) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("statements are not kept")
}

func (c *verticaConnection) IsValid() bool { return !c.broken }

func (c *verticaConnection) Close() error {
	if !c.broken {
		c.network.SetDeadline(time.Now().Add(time.Second))
		c.send(message{'X', nil})
	}

	return c.network.Close()
}

// stop asks the server, from another connection, to end the query of this one.
func (c *verticaConnection) stop() {
	if len(c.process) != 8 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), c.server.timeout)
	defer cancel()
	network, err := c.server.dial(ctx, "tcp", c.server.source.address(Ports[Vertica]))
	if err != nil {
		return
	}
	defer network.Close()
	network.SetDeadline(time.Now().Add(c.server.timeout))
	network.Write(append(binary.BigEndian.AppendUint32([]byte{0, 0, 0, 16}, verticaCancel), c.process...))
	io.Copy(io.Discard, io.LimitReader(network, 1)) // until it was read
}

type verticaRows struct {
	connection *verticaConnection
	leave      func() bool
	columns    []verticaColumn
	first      []byte // a row that came before anybody asked
	ended      bool
	err        error // of the server
}

type verticaColumn struct {
	name string
	kind uint32
}

// begin has two trips: the types that the server gave to the parameters go back to it.
func (r *verticaRows) begin(query string, values [][]byte) error {
	c := r.connection
	if strings.ContainsRune(query, 0) {
		return errors.New("a query cannot have the character zero")
	}
	c.asked++
	name := "md" + strconv.Itoa(c.asked) + "\x00"
	parse := append([]byte(name+query), 0, 0, 0)
	if err := c.fail(c.send(message{'P', parse}, message{'D', []byte("S" + name)}, message{'H', nil})); err != nil {
		return err
	}
	var kinds []uint32
	for described := false; !described; {
		got, err := c.receive()
		if err != nil {
			return c.fail(err)
		}
		switch got.kind {
		case 'E':
			r.err = verticaError(got.body)

			return r.err
		case 't':
			if kinds, err = verticaParameters(got.body); err != nil {
				return c.fail(err)
			}
		case 'T':
			if r.columns, err = verticaColumns(got.body); err != nil {
				return c.fail(err)
			}
			described = true
		case 'n':
			described = true
		}
	}
	if len(kinds) != len(values) {
		c.broken = true

		return fmt.Errorf("the query has %d parameters, and %d values came", len(kinds), len(values))
	}
	bind := binary.BigEndian.AppendUint16(append([]byte("\x00"+name), 0, 0), uint16(len(values)))
	for _, kind := range kinds {
		bind = binary.BigEndian.AppendUint32(bind, kind)
	}
	for _, value := range values {
		if value == nil {
			bind = binary.BigEndian.AppendUint32(bind, 1<<32-1)

			continue
		}
		bind = append(binary.BigEndian.AppendUint32(bind, uint32(len(value))), value...)
	}
	if err := c.fail(c.send(message{'B', append(bind, 0, 0)}, message{'E', []byte{0, 0, 0, 0, 0}},
		message{'C', []byte("S" + name)}, message{'S', nil})); err != nil {
		return err
	}
	// Most of what can go wrong does so before the first row.
	var err error
	if r.first, err = r.row(); err == io.EOF {
		return nil
	}

	return err
}

// row gives the next one, or io.EOF.
func (r *verticaRows) row() ([]byte, error) {
	for !r.ended {
		got, err := r.connection.receive()
		if err != nil {
			return nil, r.connection.fail(err)
		}
		switch got.kind {
		case 'D':
			return got.body, nil
		case 'T':
			if r.columns, err = verticaColumns(got.body); err != nil {
				return nil, r.connection.fail(err)
			}
		case 'E':
			r.err = verticaError(got.body)
		case 'Z':
			r.ended = true
		case 'G', 'H', 'F', 'O': // it asks for files of this machine, or to write them
			return nil, r.connection.fail(errors.New("the server asked for a file"))
		}
	}
	if r.err != nil {
		return nil, r.err
	}

	return nil, io.EOF
}

// drain leaves the connection ready for the next query, after the server refused one in its first trip.
func (r *verticaRows) drain() error {
	r.connection.network.SetDeadline(time.Now().Add(5 * time.Second))
	defer r.connection.network.SetDeadline(time.Time{})
	if r.ended {
		return nil
	}
	if err := r.connection.send(message{'S', nil}); err != nil {
		return err
	}
	for {
		if got, err := r.connection.receive(); err != nil || got.kind == 'Z' {
			return err
		}
	}
}

func (r *verticaRows) finish() {
	if !r.leave() { // it was stopped, and what is left of the answer may still come
		r.connection.broken = true
	}
}

func (r *verticaRows) Columns() []string {
	names := make([]string, len(r.columns))
	for i, column := range r.columns {
		names[i] = column.name
	}

	return names
}

func (r *verticaRows) ColumnTypeDatabaseTypeName(i int) string {
	return verticaTypes[r.columns[i].kind]
}

func (r *verticaRows) Next(into []driver.Value) error {
	row := r.first
	if r.first = nil; row == nil {
		var err error
		if row, err = r.row(); err != nil {
			return err
		}
	}
	from := verticaReader{rest: row}
	if count := int(from.short()); count != len(into) || count != len(r.columns) {
		return r.connection.fail(errVertica)
	}
	for i := range into {
		size := from.long()
		if size == 1<<32-1 {
			into[i] = nil

			continue
		}
		into[i] = verticaValue(r.columns[i].kind, string(from.take(int(size))))
	}
	if from.broken {
		return r.connection.fail(errVertica)
	}

	return nil
}

func (r *verticaRows) Close() error {
	var err error
	for err == nil {
		_, err = r.row()
	}
	r.finish()
	if err == io.EOF {
		return nil
	}

	return err
}

func verticaValue(kind uint32, text string) any {
	switch kind {
	case verticaTruth:
		return text == "t"
	case verticaInteger:
		if number, err := strconv.ParseInt(text, 10, 64); err == nil {
			return number
		}
	case verticaFloat:
		if number, err := strconv.ParseFloat(text, 64); err == nil {
			return number
		}
	}

	return text
}

// verticaReader reads the fields of a message. One that ends too early leaves it broken.
type verticaReader struct {
	rest   []byte
	broken bool
}

func (r *verticaReader) take(size int) []byte {
	if size < 0 || size > len(r.rest) {
		r.broken, r.rest = true, nil

		return nil
	}
	some := r.rest[:size]
	r.rest = r.rest[size:]

	return some
}

func (r *verticaReader) short() uint16 {
	if some := r.take(2); some != nil {
		return binary.BigEndian.Uint16(some)
	}

	return 0
}

func (r *verticaReader) long() uint32 {
	if some := r.take(4); some != nil {
		return binary.BigEndian.Uint32(some)
	}

	return 0
}

func (r *verticaReader) text() string {
	end := bytes.IndexByte(r.rest, 0)
	some := string(r.take(end)) // a text without an end breaks it
	r.take(1)

	return some
}

// theirs reads the types that people made, which columns and parameters name by their place.
func (r *verticaReader) theirs() []uint32 {
	var kinds []uint32
	for count := r.long(); count > 0 && !r.broken; count-- {
		kinds = append(kinds, r.long())
		r.text()
	}

	return kinds
}

func (r *verticaReader) kind(theirs []uint32) uint32 {
	is := r.take(1)
	kind := r.long()
	if len(is) == 1 && is[0] != 0 {
		if int(kind) >= len(theirs) {
			r.broken = true

			return 0
		}

		return theirs[kind]
	}

	return kind
}

func verticaParameters(body []byte) ([]uint32, error) {
	from := verticaReader{rest: body}
	count := from.short()
	if count == 0 && !from.broken { // and nothing comes after it
		return nil, nil
	}
	theirs := from.theirs()
	var kinds []uint32
	for range count {
		kinds = append(kinds, from.kind(theirs))
		from.take(4 + 2) // its size, and whether it may be null
	}
	if from.broken {
		return nil, errVertica
	}

	return kinds, nil
}

func verticaColumns(body []byte) ([]verticaColumn, error) {
	from := verticaReader{rest: body}
	count := from.short()
	if count == 0 && !from.broken {
		return nil, nil
	}
	theirs := from.theirs()
	var columns []verticaColumn
	for range count {
		column := verticaColumn{name: from.text()}
		if table := from.take(8); slices.ContainsFunc(table, func(b byte) bool { return b != 0 }) {
			from.text() // its schema
			from.text()
		}
		from.take(2) // its place in the table
		column.kind = from.kind(theirs)
		from.take(2 + 2 + 2 + 4 + 2) // size, whether it is null and counts by itself, the size of its type, and that it is a text
		columns = append(columns, column)
	}
	if from.broken {
		return nil, errVertica
	}

	return columns, nil
}

func verticaError(body []byte) error {
	refused := &ServerError{Engine: Vertica, Message: "the query was refused"}
	for from := (verticaReader{rest: body}); len(from.rest) > 1; {
		switch kind, text := from.take(1)[0], from.text(); kind {
		case 'M':
			refused.Message = text
		case 'C':
			refused.Code = text
		}
	}

	return refused
}
