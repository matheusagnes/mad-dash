package transport

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/tls"
	"crypto/x509"
	"database/sql/driver"
	"encoding/binary"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"

	"app/engine/failure"
	"app/engine/guard"
	"app/engine/params"
	"app/engine/sqltext"
)

// SAP ASE, which was Sybase, talks TDS 5.0. It is not the TDS of SQL Server, and the drivers of that one
// do not reach it. This has only what a question needs: signing in, one text of SQL and its rows.
const (
	sybaseLogin  = 2
	sybaseNormal = 15
	sybaseCancel = 6
	sybaseLast   = 1 // of a message, in the status of a packet
	sybaseHeader = 8
	sybasePacket = 512 // until the server says another

	sybaseMore   = 1 // another result comes
	sybaseFailed = 2

	sybaseBadLogin = 4002
)

// The tokens of its messages.
const (
	sybaseParameters2 = 0x20
	sybaseLanguage    = 0x21
	sybaseOrder2      = 0x22
	sybaseColumns2    = 0x61
	sybaseDynamic2    = 0x62
	sybaseMessage     = 0x65
	sybaseLogout      = 0x71
	sybaseStatus      = 0x79
	sybaseWelcome     = 0xad
	sybaseRow         = 0xd1
	sybaseValues      = 0xd7
	sybaseCan         = 0xe2
	sybaseChange      = 0xe3
	sybaseNotice      = 0xe5
	sybaseParameters  = 0xec
	sybaseColumns     = 0xee
	sybaseDone        = 0xfd
	sybaseDoneProc    = 0xfe
	sybaseDoneInProc  = 0xff
)

// What this side asks for and does not take: the types it reads and names of any length, and no
// cursors, pieces of large values nor orders to change this side.
const (
	sybaseAsks    = "000060098185e81a0101ffffff02"
	sybaseRefuses = "0000000000082000001200000000"
)

var sybaseCharsets = map[string]*charmap.Charmap{
	"iso_1": charmap.Windows1252, "cp1252": charmap.Windows1252, "iso15": charmap.ISO8859_15, "cp437": charmap.CodePage437,
	"cp850": charmap.CodePage850, "cp852": charmap.CodePage852, "cp855": charmap.CodePage855, "cp858": charmap.CodePage858,
	"cp860": charmap.CodePage860, "cp866": charmap.CodePage866, "cp1250": charmap.Windows1250, "cp1251": charmap.Windows1251,
	"cp1253": charmap.Windows1253, "cp1254": charmap.Windows1254, "cp1255": charmap.Windows1255, "cp1256": charmap.Windows1256,
	"cp1257": charmap.Windows1257, "cp1258": charmap.Windows1258, "iso88592": charmap.ISO8859_2, "iso88595": charmap.ISO8859_5,
	"iso88599": charmap.ISO8859_9, "koi8": charmap.KOI8R,
}

func openSybase(source Source, settings Settings) (engine, error) {
	server := &sybase{source: source, dial: settings.Dial, timeout: settings.Connect, most: settings.Answer}
	if !source.PlainText {
		server.encryption = &tls.Config{ServerName: source.Host, MinVersion: tls.VersionTLS12, InsecureSkipVerify: source.AnyCertificate}
	}
	// It cuts a long text at this many bytes and says nothing, so one more than what is too large.
	longest := math.MaxInt32
	if settings.Answer > 0 {
		longest = settings.Answer + 1
	}
	opened := openStandard(server, settings, func(ctx context.Context, connection driver.Conn) (driver.Conn, error) {
		// The guard reads the query before the server does, and both must see the same names and strings.
		statement := "set quoted_identifier on set ansinull on set dateformat ymd set datefirst 7 set textsize " + strconv.Itoa(longest)
		if source.Database != "" {
			statement = "use [" + strings.ReplaceAll(source.Database, "]", "]]") + "] " + statement
		}

		return connection, connection.(*sybaseConnection).do(ctx, statement)
	})
	opened.versionQuery = "SELECT @@version"
	opened.accept = func(query string) (string, error) {
		windows, err := calls(query, Sybase, "over")
		if windows {
			err = failure.New(failure.EngineTooOld, "SAP ASE does not have what this calculation needs.", failure.Details("engine", Sybase))
		}
		if err == nil && source.ReadOnly {
			err = guard.Validate(query, Sybase)
		}

		return query, err
	}
	if source.ReadOnly {
		opened.undo = true
		opened.lost = func(err error) bool { return errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed) }
	}

	return opened, nil
}

// sybase is a server to connect to.
type sybase struct {
	source     Source
	dial       DialFunc
	encryption *tls.Config
	timeout    time.Duration
	most       int
}

func (s *sybase) Driver() driver.Driver { return nil }

func (s *sybase) Connect(ctx context.Context) (driver.Conn, error) {
	c, err := s.enter(ctx, true)
	if errors.Is(err, errOldSybase) {
		// One from before 2008 takes the password only as it is, and closes the door on anything else.
		c, err = s.enter(ctx, false)
	}
	if err != nil {
		return nil, err
	}

	return c, nil
}

func (s *sybase) enter(ctx context.Context, secret bool) (*sybaseConnection, error) {
	network, err := s.dial(ctx, "tcp", s.source.address(Ports[Sybase]))
	if err != nil {
		return nil, err
	}
	raw := network
	defer context.AfterFunc(ctx, func() { raw.Close() })()
	if s.encryption != nil {
		encrypted := tls.Client(network, s.encryption)
		if err := encrypted.HandshakeContext(ctx); err != nil {
			raw.Close()

			return nil, err
		}
		network = encrypted
	}
	c := &sybaseConnection{network: network, packet: sybasePacket, most: s.most}
	c.from = &sybasePackets{from: bufio.NewReader(network)}
	if err := c.signIn(s.source, secret); err != nil {
		raw.Close()

		return nil, err
	}

	return c, nil
}

// sybaseConnection is used by one query at a time.
type sybaseConnection struct {
	network net.Conn
	from    *sybasePackets
	sending sync.Mutex // what stops a query is sent while it may still be going
	packet  int
	most    int
	charset *charmap.Charmap // nil for Unicode
	broken  bool
	counts  bool // the last query had a limit, which is of the session

	columns    []sybaseColumn
	parameters []sybaseColumn
	reader     sybaseReader
}

// sybasePackets joins the pieces in which messages come.
type sybasePackets struct {
	from io.Reader
	left int
}

func (p *sybasePackets) Read(into []byte) (int, error) {
	for p.left == 0 {
		var head [sybaseHeader]byte
		if _, err := io.ReadFull(p.from, head[:]); err != nil {
			return 0, err
		}
		if p.left = int(binary.BigEndian.Uint16(head[2:])) - sybaseHeader; p.left < 0 {
			return 0, errSybase
		}
	}
	n, err := p.from.Read(into[:min(len(into), p.left)])
	p.left -= n

	return n, err
}

func (c *sybaseConnection) send(kind byte, body []byte) error {
	c.sending.Lock()
	defer c.sending.Unlock()
	for first := true; first || len(body) > 0; first = false {
		size := min(len(body), c.packet-sybaseHeader)
		status := byte(0)
		if size == len(body) {
			status = sybaseLast
		}
		packet := binary.BigEndian.AppendUint16([]byte{kind, status}, uint16(size+sybaseHeader))
		packet = append(append(packet, 0, 0, 0, 0), body[:size]...)
		if _, err := c.network.Write(packet); err != nil {
			return unfinished(err) // a tunnel that fell says it here too
		}
		body = body[size:]
	}

	return nil
}

var (
	errSybase    = errors.New("the server does not talk as SAP ASE does")
	errOldSybase = errors.New("the server does not know how to take a password in secret")
)

func (c *sybaseConnection) signIn(source Source, secret bool) error {
	const letters = 30
	var hello []byte
	add := func(text string, most int) {
		written := text[:min(len(text), most)]
		hello = append(append(append(hello, written...), make([]byte, most-len(written))...), byte(len(written)))
	}
	if len(source.Username) > letters {
		return &ServerError{Engine: Sybase, Code: strconv.Itoa(sybaseBadLogin), Message: "a user has up to 30 letters"}
	}
	password, how := "", byte(1|32|128) // a key of the server, and a number that is used once
	if !secret {
		if len(source.Password) > letters {
			return errors.New("the server is old, and a password has up to 30 letters in it")
		}
		password, how = source.Password, 0
	}
	add("mad-dash", letters)
	add(source.Username, letters)
	add(password, letters)
	add("0", letters)
	hello = append(hello, 3, 1, 6, 10, 9, 1, 0) // how the numbers and dates of this side are written, and that it says when the database changes
	hello = append(hello, make([]byte, 9)...)
	add("mad-dash", letters)
	add("", letters)
	remote := make([]byte, 256) // the password again, for the servers that this one asks
	copy(remote[2:], password)
	remote[1] = byte(len(password))
	remote[255] = byte(len(password) + min(len(password), 1)*2)
	hello = append(append(hello, remote...), 5, 0, 0, 0)
	add("mad-dash", 10)
	hello = append(hello, 1, 0, 0, 0, 0, 13, 17)
	add("us_english", letters)
	hello = append(append(hello, 1, 0, 0, how), make([]byte, 10)...)
	add("utf8", letters)
	hello = append(hello, 1)
	add("2048", 6)
	hello = append(hello, 0, 0, 0, 0)
	asks, _ := hex.DecodeString(sybaseAsks)
	refuses, _ := hex.DecodeString(sybaseRefuses)
	hello = append(hello, sybaseCan)
	hello = binary.LittleEndian.AppendUint16(hello, uint16(4+len(asks)+len(refuses)))
	hello = append(append(hello, 1, byte(len(asks))), asks...)
	hello = append(append(hello, 2, byte(len(refuses))), refuses...)

	if err := c.send(sybaseLogin, hello); err != nil {
		return err
	}
	c.broken = true // until it lets us in
	asked := false
	for {
		var welcomed bool
		var challenge []any
		var failed error
		for {
			token, err := c.next()
			if err != nil {
				return err
			}
			switch token.kind {
			case sybaseWelcome:
				welcomed = len(token.body) > 0 && token.body[0] == 5
			case sybaseValues:
				challenge = token.cells
			case sybaseNotice:
				failed = cmp.Or(failed, token.err)
			}
			if token.kind == sybaseDone && token.status&sybaseMore == 0 {
				break
			}
		}
		switch {
		case failed != nil:
			return failed
		case welcomed:
			c.broken = false

			return nil
		case !secret || asked:
			return &ServerError{Engine: Sybase, Code: strconv.Itoa(sybaseBadLogin), Message: "the login was refused"}
		}
		answer, err := sybaseSecret(challenge, source.Password)
		if err != nil {
			return err
		}
		if err := c.send(sybaseNormal, answer); err != nil {
			return err
		}
		asked = true
	}
}

// sybaseSecret writes the password so that only the server reads it, and only once.
func sybaseSecret(challenge []any, password string) ([]byte, error) {
	if len(challenge) < 3 || challenge[0] != int64(1) {
		return nil, errOldSybase
	}
	key, _ := challenge[1].(string)
	once, _ := challenge[2].(string)
	block, _ := pem.Decode([]byte(key))
	if block == nil || once == "" {
		return nil, errOldSybase
	}
	public, err := x509.ParsePKCS1PublicKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	secret, err := rsa.EncryptOAEP(sha1.New(), rand.Reader, public, []byte(once+password), nil)
	if err != nil {
		return nil, err
	}
	written := append(binary.LittleEndian.AppendUint32(nil, uint32(len(secret))), secret...)
	described := []byte{0, 0, 0, 0, 0, 0, 0xe1, 0xff, 0xff, 0xff, 0x7f, 0} // no name nor flags, a binary of any size
	message := func(kind byte, parameters ...[]byte) (out []byte) {
		out = []byte{sybaseMessage, 3, 1, kind, 0, sybaseParameters}
		all := binary.LittleEndian.AppendUint16(nil, uint16(len(parameters)))
		all = append(all, bytes.Join(parameters, nil)...)

		return append(binary.LittleEndian.AppendUint16(out, uint16(len(all))), all...)
	}
	out := append(message(0x1f, described), sybaseValues)
	out = append(out, written...)
	// The same for the servers that this one asks, any of them.
	anyServer := []byte{0, 0, 0, 0, 0, 0, 0x27, 0xff, 0}
	out = append(append(out, message(0x20, anyServer, described)...), sybaseValues, 0)

	return append(out, written...), nil
}

// sybaseToken is one thing that the server said.
type sybaseToken struct {
	kind   byte
	status uint16
	body   []byte
	cells  []any
	err    error
}

// next reads one, and does what it says about the connection.
func (c *sybaseConnection) next() (sybaseToken, error) {
	r := &c.reader
	r.from, r.err, r.most = c.from, nil, c.most
	token := sybaseToken{kind: r.byte()}
	switch token.kind {
	case sybaseDone, sybaseDoneProc, sybaseDoneInProc:
		token.status = r.short()
		r.take(6) // of the transaction, and how many rows
	case sybaseStatus:
		r.take(4)
	case sybaseLogout:
		r.take(1)
	case sybaseMessage:
		r.take(int(r.byte()))
	case sybaseOrder2, sybaseDynamic2:
		r.take(int(r.long()))
	case sybaseRow:
		token.cells = c.cells(c.columns)
	case sybaseValues:
		token.cells = c.cells(c.parameters)
	case sybaseColumns2:
		c.columns = r.columns(r.take(int(r.long())), true, false)
	case sybaseParameters2:
		c.parameters = r.columns(r.take(int(r.long())), true, true)
	case sybaseColumns:
		c.columns = r.columns(r.take(int(r.short())), false, false)
	case sybaseParameters:
		c.parameters = r.columns(r.take(int(r.short())), false, true)
	case sybaseChange:
		c.changed(r.take(int(r.short())))
	case sybaseNotice:
		token.err = c.notice(r.take(int(r.short())))
	case sybaseWelcome, sybaseCan, 0xa4, 0xa5, 0xa7, 0xa9, 0xab, 0xae: // the others are of tables, orders and formats that nobody asked for
		token.body = r.take(int(r.short()))
	default:
		if r.err == nil {
			r.err = errSybase
		}
	}

	return token, unfinished(r.err)
}

func (c *sybaseConnection) changed(body []byte) {
	r := sybaseReader{from: bytes.NewReader(body)}
	switch kind, to := r.byte(), string(r.take(int(r.byte()))); kind {
	case 3:
		if to == "" { // it has no Unicode, and says the one that it goes on with as the old one
			to = string(r.take(int(r.byte())))
		}
		if c.charset = nil; to != "utf8" {
			c.charset = cmp.Or(sybaseCharsets[to], charmap.Windows1252)
		}
	case 4:
		if size, err := strconv.Atoi(to); err == nil && size >= sybasePacket && size <= math.MaxUint16 {
			c.packet = size
		}
	}
}

func (c *sybaseConnection) notice(body []byte) error {
	r := sybaseReader{from: bytes.NewReader(body)}
	number := r.long()
	r.byte()
	severity := r.byte()
	r.take(int(r.byte()))
	r.take(3)
	text := c.text(string(r.take(int(r.short()))))
	if r.err != nil {
		return errSybase
	}
	if severity <= 10 { // it only tells something
		return nil
	}

	return &ServerError{Engine: Sybase, Code: strconv.Itoa(int(number)), Message: strings.TrimSpace(text)}
}

func (c *sybaseConnection) text(value string) string {
	if c.charset != nil {
		if read, err := c.charset.NewDecoder().String(value); err == nil {
			return read
		}
	}
	if !utf8.ValidString(value) {
		return strings.ToValidUTF8(value, "\uFFFD")
	}

	return value
}

// fail remembers that the connection has no use after an error that is not an answer of the server.
func (c *sybaseConnection) fail(err error) error {
	if _, answered := errors.AsType[*ServerError](err); err != nil && !answered {
		c.broken = true
	}

	return err
}

func (c *sybaseConnection) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if c.broken {
		return nil, driver.ErrBadConn
	}
	values := make([]string, len(args))
	for i, arg := range args {
		var err error
		if values[i], err = sybaseLiteral(arg.Value); err != nil {
			return nil, fmt.Errorf("parameter %d: %w", i+1, err)
		}
	}
	query, err := params.Written(query, Sybase, values)
	if err != nil {
		return nil, err
	}
	if c.charset != nil {
		if query, err = c.charset.NewEncoder().String(query); err != nil {
			return nil, errors.New("the question has letters that the character set of the server does not have")
		}
	}
	query, from, most := sqltext.RowsAsked(query)
	if most >= 0 {
		query = fmt.Sprintf("set rowcount %d\n%s", max(1, from+most), query) // zero is no limit
		if most == 0 {
			from++
		}
	} else if c.counts {
		c.counts = false
		if err := c.do(ctx, "set rowcount 0"); err != nil {
			return nil, err
		}
	}
	c.counts = most >= 0
	rows := &sybaseRows{connection: c, ctx: ctx, skip: from}
	rows.leave = context.AfterFunc(ctx, func() {
		c.network.SetDeadline(time.Now().Add(time.Second))
		c.send(sybaseCancel, nil)
		c.network.SetDeadline(time.Unix(1, 0))
	})
	body := binary.LittleEndian.AppendUint32([]byte{sybaseLanguage}, uint32(len(query))+1)
	if err = c.fail(c.send(sybaseNormal, append(append(body, 0), query...))); err == nil {
		err = rows.begin()
	}
	if err != nil {
		rows.finish()

		return nil, cmp.Or(ctx.Err(), err)
	}

	return rows, nil
}

func (c *sybaseConnection) do(ctx context.Context, statement string) error {
	rows, err := c.QueryContext(ctx, statement, nil)
	if err != nil {
		return err
	}

	return rows.Close()
}

func (c *sybaseConnection) BeginTx(ctx context.Context, _ driver.TxOptions) (driver.Tx, error) {
	return c, c.do(ctx, "begin transaction")
}

func (c *sybaseConnection) Begin() (driver.Tx, error) {
	return c.BeginTx(context.Background(), driver.TxOptions{})
}

func (c *sybaseConnection) Commit() error { return c.end("commit") }

func (c *sybaseConnection) Rollback() error { return c.end("rollback") }

func (c *sybaseConnection) end(how string) error {
	if c.broken {
		return driver.ErrBadConn
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	return c.do(ctx, "if @@trancount > 0 "+how+" transaction")
}

func (c *sybaseConnection) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("statements are not kept")
}

func (c *sybaseConnection) IsValid() bool { return !c.broken }

func (c *sybaseConnection) Close() error {
	if !c.broken {
		c.network.SetDeadline(time.Now().Add(time.Second))
		c.send(sybaseNormal, []byte{sybaseLogout, 0})
	}

	return c.network.Close()
}

type sybaseRows struct {
	connection *sybaseConnection
	ctx        context.Context
	leave      func() bool
	columns    []sybaseColumn
	first      []any // a row that came before anybody asked
	skip       int
	ended      bool
	err        error // of the server
}

// begin reads until the first row: most of what can go wrong does so before it.
func (r *sybaseRows) begin() error {
	var err error
	if r.first, err = r.row(); err == io.EOF {
		return nil
	}

	return err
}

// row gives the next one, or io.EOF. Only the first result has rows here.
func (r *sybaseRows) row() ([]any, error) {
	for !r.ended {
		token, err := r.connection.next()
		if err != nil {
			return nil, r.connection.fail(err)
		}
		switch token.kind {
		case sybaseColumns, sybaseColumns2:
			if r.columns != nil {
				return nil, r.connection.fail(errors.New("the query has more than one answer"))
			}
			r.columns = r.connection.columns
		case sybaseRow:
			if r.skip--; r.skip < 0 {
				return token.cells, nil
			}
		case sybaseNotice:
			r.err = cmp.Or(r.err, token.err)
		case sybaseDone:
			if token.status&sybaseFailed != 0 && r.err == nil {
				r.err = &ServerError{Engine: Sybase, Message: "the query was refused"}
			}
			r.ended = token.status&sybaseMore == 0
		}
	}
	if r.err != nil {
		return nil, r.err
	}

	// The answer to a stop looks like the end of the rows.
	return nil, cmp.Or(r.ctx.Err(), io.EOF)
}

func (r *sybaseRows) finish() {
	if !r.leave() { // it was stopped, and what is left of the answer may still come
		r.connection.broken = true
	}
}

func (r *sybaseRows) Columns() []string {
	names := make([]string, len(r.columns))
	for i, column := range r.columns {
		names[i] = r.connection.text(column.name)
	}

	return names
}

func (r *sybaseRows) ColumnTypeDatabaseTypeName(i int) string { return r.columns[i].called() }

func (r *sybaseRows) Next(into []driver.Value) error {
	row := r.first
	if r.first = nil; row == nil {
		var err error
		if row, err = r.row(); err != nil {
			return err
		}
	}
	for i := range min(len(into), len(row)) {
		into[i] = row[i]
	}

	return nil
}

func (r *sybaseRows) Close() error {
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

// sybaseLiteral writes a value in the text of a query. In a string a slash before the end of a line
// joins it to the next one.
func sybaseLiteral(value any) (string, error) {
	switch v := value.(type) {
	case nil:
		return "null", nil
	case string:
		if strings.ContainsRune(v, 0) {
			return "", errors.New("a text cannot have the character zero")
		}

		return "'" + strings.NewReplacer("'", "''", "\\\n", "\\'+'\n", "\\\r", "\\'+'\r").Replace(v) + "'", nil
	case bool:
		if v {
			return "1", nil
		}

		return "0", nil
	case int64:
		return strconv.FormatInt(v, 10), nil
	case float64:
		return strconv.FormatFloat(v, 'e', -1, 64), nil
	}

	return "", fmt.Errorf("a %T cannot be sent to the database", value)
}

// sybaseReader reads what is inside of a message. After an error it gives nothing else.
type sybaseReader struct {
	from io.Reader
	most int
	err  error
}

// take does not trust the size: there is only room for what comes.
func (r *sybaseReader) take(size int) []byte {
	if r.err != nil || size == 0 {
		return nil
	}
	if size < 0 {
		r.err = errSybase

		return nil
	}
	if r.most > 0 && size > r.most+1<<20 {
		r.err = ErrTooLarge

		return nil
	}
	var some bytes.Buffer
	if _, r.err = io.CopyN(&some, r.from, int64(size)); r.err != nil {
		return nil
	}

	return some.Bytes()
}

func (r *sybaseReader) byte() byte {
	if some := r.take(1); some != nil {
		return some[0]
	}

	return 0
}

func (r *sybaseReader) short() uint16 {
	if some := r.take(2); some != nil {
		return binary.LittleEndian.Uint16(some)
	}

	return 0
}

func (r *sybaseReader) long() uint32 {
	if some := r.take(4); some != nil {
		return binary.LittleEndian.Uint32(some)
	}

	return 0
}

type sybaseColumn struct {
	name  string
	user  uint32 // what it was declared as
	kind  byte
	size  int
	scale int
}

// How the size of a cell is written.
const (
	sybaseShort = -1 // one byte
	sybaseLong  = -2 // four
	sybaseLarge = -3 // where the text is, and then four
)

// sybaseKinds are the types on the wire, with the size of the ones that have always the same.
var sybaseKinds = map[byte]struct {
	name string
	size int
}{
	0x22: {"IMAGE", sybaseLarge}, 0x23: {"TEXT", sybaseLarge}, 0xae: {"UNITEXT", sybaseLarge},
	0x25: {"VARBINARY", sybaseShort}, 0x2d: {"BINARY", sybaseShort}, 0xe1: {"VARBINARY", sybaseLong},
	0x27: {"VARCHAR", sybaseShort}, 0x2f: {"CHAR", sybaseShort}, 0xaf: {"VARCHAR", sybaseLong},
	0x30: {"TINYINT", 1}, 0x34: {"SMALLINT", 2}, 0x38: {"INT", 4}, 0xbf: {"BIGINT", 8}, 0x26: {"INT", sybaseShort},
	0x40: {"TINYINT", 1}, 0x41: {"UNSIGNED SMALLINT", 2}, 0x42: {"UNSIGNED INT", 4}, 0x43: {"UNSIGNED BIGINT", 8}, 0x44: {"UNSIGNED INT", sybaseShort},
	0x32: {"BIT", 1}, 0x3b: {"REAL", 4}, 0x3e: {"FLOAT", 8}, 0x6d: {"FLOAT", sybaseShort},
	0x3c: {"MONEY", 8}, 0x7a: {"SMALLMONEY", 4}, 0x6e: {"MONEY", sybaseShort}, 0x6a: {"DECIMAL", sybaseShort}, 0x6c: {"NUMERIC", sybaseShort},
	0x31: {"DATE", 4}, 0x7b: {"DATE", sybaseShort}, 0x33: {"TIME", 4}, 0x93: {"TIME", sybaseShort},
	0x3d: {"DATETIME", 8}, 0x3a: {"SMALLDATETIME", 4}, 0x6f: {"DATETIME", sybaseShort}, 0xbb: {"BIGDATETIME", sybaseShort}, 0xbc: {"BIGTIME", sybaseShort},
}

// sybaseNames are for the types that are the same on the wire.
var sybaseNames = map[uint32]string{1: "CHAR", 24: "CHAR", 34: "UNICHAR", 35: "UNIVARCHAR", 80: "TIMESTAMP BINARY"}

func (c *sybaseColumn) called() string {
	if name := sybaseNames[c.user]; name != "" {
		return name
	}
	switch {
	case c.kind == 0x26 && c.size != 4:
		return map[int]string{1: "TINYINT", 2: "SMALLINT", 8: "BIGINT"}[c.size]
	case c.kind == 0x44 && c.size != 4:
		return map[int]string{1: "TINYINT", 2: "UNSIGNED SMALLINT", 8: "UNSIGNED BIGINT"}[c.size]
	case c.size != 4:
	case c.kind == 0x6d:
		return "REAL"
	case c.kind == 0x6e:
		return "SMALLMONEY"
	case c.kind == 0x6f:
		return "SMALLDATETIME"
	}

	return sybaseKinds[c.kind].name
}

// columns reads what the rows, or the values that the server sends, are made of.
func (r *sybaseReader) columns(body []byte, wide, values bool) []sybaseColumn {
	from := sybaseReader{from: bytes.NewReader(body)}
	var columns []sybaseColumn
	for range from.short() {
		column := sybaseColumn{name: string(from.take(int(from.byte())))}
		if wide && !values {
			for range 3 { // its database, owner and table
				from.take(int(from.byte()))
			}
			if own := from.take(int(from.byte())); column.name == "" {
				column.name = string(own)
			}
		}
		from.byte()
		if wide {
			from.take(3)
		}
		column.user, column.kind = from.long(), from.byte()
		kind, known := sybaseKinds[column.kind]
		if !known {
			from.err = cmp.Or(from.err, fmt.Errorf("the column %q has a type that is not read here (%d)", column.name, column.kind))
		}
		switch column.size = kind.size; kind.size {
		case sybaseShort:
			column.size = int(from.byte())
		case sybaseLong:
			from.long()
		case sybaseLarge:
			from.long()
			from.take(int(from.short())) // its table
		}
		switch column.kind {
		case 0x6a, 0x6c:
			from.byte()
			column.scale = int(from.byte())
		case 0xbb, 0xbc:
			from.byte()
		}
		from.take(int(from.byte())) // its language
		if from.err != nil {
			r.err = cmp.Or(r.err, from.err)

			return nil
		}
		columns = append(columns, column)
	}

	return columns
}

func (c *sybaseConnection) cells(columns []sybaseColumn) []any {
	r := &c.reader
	if len(columns) == 0 {
		r.err = cmp.Or(r.err, errSybase)
	}
	cells := make([]any, len(columns))
	for i := range columns {
		column := &columns[i]
		size := sybaseKinds[column.kind].size
		switch size {
		case sybaseShort:
			size = int(r.byte())
		case sybaseLong:
			size = int(r.long())
		case sybaseLarge:
			if place := int(r.byte()); place > 0 {
				r.take(place + 8)
				size = int(r.long())
			} else {
				size = 0
			}
		}
		if r.err != nil {
			return nil
		}
		if size == 0 {
			continue
		}
		raw := r.take(size)
		if r.err != nil {
			return nil
		}
		cells[i] = c.cell(column, raw)
	}

	return cells
}

const (
	sybaseTicks = 300     // in a second
	sybaseYears = 693_961 // the days from the year 0 to 1900
)

var sybaseBegins = time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)

// cell reads a value of the size that it came with, or gives nothing for one that is not of its type.
func (c *sybaseConnection) cell(column *sybaseColumn, raw []byte) any {
	number := func() int64 {
		switch len(raw) {
		case 1:
			return int64(raw[0])
		case 2:
			return int64(int16(binary.LittleEndian.Uint16(raw)))
		case 4:
			return int64(int32(binary.LittleEndian.Uint32(raw)))
		case 8:
			return int64(binary.LittleEndian.Uint64(raw))
		}

		return 0
	}
	day := func(days, ticks int64) time.Time {
		return sybaseBegins.AddDate(0, 0, int(days)).Add((time.Duration(ticks) * time.Second / sybaseTicks).Round(time.Millisecond))
	}
	const toDay, toMoment = "2006-01-02", "2006-01-02 15:04:05.999999"
	switch column.kind {
	case 0x30, 0x34, 0x38, 0xbf, 0x26:
		return number()
	case 0x40, 0x41, 0x42, 0x43, 0x44:
		switch value := number(); len(raw) {
		case 2:
			return int64(uint16(value))
		case 4:
			return int64(uint32(value))
		default:
			return uint64(value)
		}
	case 0x32:
		return raw[0] != 0
	case 0x3b, 0x3e, 0x6d:
		if len(raw) == 4 {
			return math.Float32frombits(binary.LittleEndian.Uint32(raw))
		}

		return math.Float64frombits(uint64(number()))
	case 0x3c, 0x7a, 0x6e:
		value := number()
		if len(raw) == 8 { // the high half comes first
			value = value<<32 | int64(uint64(value)>>32)
		}

		return big.NewRat(value, 10_000).FloatString(4)
	case 0x6a, 0x6c:
		value := new(big.Int).SetBytes(raw[1:])
		if raw[0] != 0 {
			value.Neg(value)
		}
		scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(column.scale)), nil)

		return new(big.Rat).SetFrac(value, scale).FloatString(column.scale)
	case 0x31, 0x7b:
		return day(number(), 0).Format(toDay)
	case 0x33, 0x93:
		return day(0, number()).Format("15:04:05.999")
	case 0x3d, 0x3a, 0x6f:
		if len(raw) == 4 {
			return day(int64(binary.LittleEndian.Uint16(raw)), int64(binary.LittleEndian.Uint16(raw[2:]))*60*sybaseTicks).Format(toMoment)
		}
		if len(raw) == 8 {
			return day(int64(int32(binary.LittleEndian.Uint32(raw))), int64(binary.LittleEndian.Uint32(raw[4:]))).Format(toMoment)
		}
	case 0xbb, 0xbc:
		const daily = 86_400_000_000
		value := number()
		if column.kind == 0xbc {
			return sybaseBegins.Add(time.Duration(value%daily) * time.Microsecond).Format("15:04:05.999999")
		}

		return sybaseBegins.AddDate(0, 0, int(value/daily)-sybaseYears).Add(time.Duration(value%daily) * time.Microsecond).Format(toMoment)
	case 0x27, 0x2f, 0xaf, 0x23:
		return c.text(string(raw))
	case 0xae:
		return sybaseWide(raw)
	case 0xe1:
		if slices.Contains([]uint32{34, 35, 36}, column.user) {
			return sybaseWide(raw)
		}
	}

	return string(raw)
}

func sybaseWide(raw []byte) string {
	units := make([]uint16, len(raw)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(raw[2*i:])
	}

	return string(utf16.Decode(units))
}
