package connector

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
)

// ftp is what is needed of FTP to read one file: RFC 959, with the encryption of RFC 4217 and the
// size and the moment of RFC 3659.
type ftp struct {
	text *textproto.Conn
	// dial goes to the port that the server opens for the file, through the same guard.
	dial   func(ctx context.Context, network, address string) (net.Conn, error)
	secure *tls.Config // or nil
	roots  *x509.CertPool
	server string // its IP
}

// longestTalk is how much a server may say besides the file.
const longestTalk = 1 << 20

func (s *Session) overFTP(ctx context.Context, address *url.URL, last mark) (*remote, error) {
	c := &ftp{dial: s.Guard.DialContext, roots: s.roots}
	user, password := "anonymous", "anonymous"
	port := "21"
	if s.Fields["auth"] == BasicKey {
		user, password = s.Fields["username"], s.Fields["key"]
		if address.Scheme == "ftp" {
			c.dial = s.Guard.DialPlain
		}
	}
	connection, hangUp, err := connect(ctx, c.dial, address, port)
	if err != nil {
		return nil, err
	}
	found, err := c.find(ctx, connection, address, user, password, last)
	if err != nil || found.content == nil {
		hangUp()

		return found, err
	}
	content := found.content.(*ftpFile)
	content.hangUp = hangUp

	return found, nil
}

func (c *ftp) find(ctx context.Context, connection net.Conn, address *url.URL, user, password string, last mark) (*remote, error) {
	var err error
	if c.server, _, err = net.SplitHostPort(connection.RemoteAddr().String()); err != nil {
		return nil, err
	}
	// The path is from the folder where the user begins. Two bars are for the root of the server.
	path := strings.TrimPrefix(address.Path, "/")
	if address.Scheme == "ftps" {
		// The connection of the file has to continue the session of this one, at many servers.
		c.secure = &tls.Config{ServerName: address.Hostname(), RootCAs: c.roots, ClientSessionCache: tls.NewLRUClientSessionCache(2)}
	}
	isSecure := c.secure != nil && address.Port() == "990" // from the first byte
	if isSecure {
		connection = tls.Client(connection, c.secure)
	}
	c.talk(connection)
	if _, err := c.answer(2); err != nil {
		return nil, err
	}
	if c.secure != nil && !isSecure {
		if _, err := c.ask(2, "AUTH TLS"); err != nil {
			return nil, fail(Refused, "insecure") // nothing was sent yet
		}
		c.talk(tls.Client(connection, c.secure))
	}
	if err := c.enter(user, password); err != nil {
		return nil, err
	}
	if c.secure != nil {
		for _, command := range []string{"PBSZ 0", "PROT P"} {
			if _, err := c.ask(2, command); err != nil {
				return nil, err
			}
		}
	}
	if _, err := c.ask(2, "TYPE I"); err != nil {
		return nil, err
	}
	found := &remote{mark: mark{Size: -1}}
	// Not every server has these two.
	if text, err := c.ask(2, "SIZE "+path); err == nil {
		if size, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64); err == nil && size >= 0 {
			found.Size = size
		}
	} else if !isReply(err) {
		return nil, err
	}
	if text, err := c.ask(2, "MDTM "+path); err == nil && len(text) < 64 {
		found.Modified = strings.TrimSpace(text)
	} else if err != nil && !isReply(err) {
		return nil, err
	}
	if found.is(last) {
		return found, nil
	}
	content, err := c.retrieve(ctx, path)
	if err != nil {
		return nil, err
	}
	found.content = content

	return found, nil
}

// talk begins to use a connection for the commands. What came before the encryption is forgotten.
func (c *ftp) talk(connection net.Conn) {
	c.text = textproto.NewConn(struct {
		io.Reader
		io.Writer
		io.Closer
	}{io.LimitReader(connection, longestTalk), connection, connection})
}

// answer reads one, which begins with the digit.
func (c *ftp) answer(digit int) (string, error) {
	_, text, err := c.text.ReadResponse(digit)

	return text, ftpFailure(err)
}

func (c *ftp) ask(digit int, command string) (string, error) {
	if strings.ContainsAny(command, "\r\n\x00") {
		return "", fail(Refused, "address")
	}
	if err := c.text.PrintfLine("%s", command); err != nil {
		return "", err
	}

	return c.answer(digit)
}

func (c *ftp) enter(user, password string) error {
	const needsPassword = "331"

	_, err := c.ask(2, "USER "+user)
	if refused, ok := errors.AsType[*Failure](err); ok && refused.Reason == needsPassword {
		_, err = c.ask(2, "PASS "+password)
	}

	return err
}

func isReply(err error) bool {
	_, ok := errors.AsType[*Failure](err)

	return ok
}

// ftpFailure tells what a reply means. Its words may have the name of the file, or anything.
func ftpFailure(err error) error {
	said, ok := errors.AsType[*textproto.Error](err)
	if !ok {
		return err
	}
	code := Rejected
	switch {
	case said.Code == 530:
		code = Unauthorized
	case said.Code == 550:
		code = Missing
	case said.Code >= 400 && said.Code < 500:
		code = Unavailable
	}

	return fail(code, strconv.Itoa(said.Code))
}

// port asks where the file comes. The server may name another machine too, which is not heard: it
// could be any one, and most of the time it is the address of the server inside of its network.
func (c *ftp) port(ctx context.Context) (net.Conn, error) {
	text, err := c.ask(2, "EPSV")
	port := 0
	if err == nil {
		// Entering Extended Passive Mode (|||6446|)
		if _, after, ok := strings.Cut(text, "|||"); ok {
			number, _, _ := strings.Cut(after, "|")
			port, _ = strconv.Atoi(number)
		}
	} else if !isReply(err) {
		return nil, err
	} else {
		// Entering Passive Mode (10,0,0,1,25,46)
		if text, err = c.ask(2, "PASV"); err != nil {
			return nil, err
		}
		_, after, _ := strings.Cut(text, "(")
		inside, _, _ := strings.Cut(after, ")")
		if parts := strings.Split(inside, ","); len(parts) == 6 {
			high, highErr := strconv.Atoi(strings.TrimSpace(parts[4]))
			low, lowErr := strconv.Atoi(strings.TrimSpace(parts[5]))
			if highErr == nil && lowErr == nil {
				port = high<<8 + low
			}
		}
	}
	if port < 1 || port > 65535 {
		return nil, fail(Unexpected, "port")
	}

	return c.dial(ctx, "tcp", net.JoinHostPort(c.server, strconv.Itoa(port)))
}

func (c *ftp) retrieve(ctx context.Context, path string) (*ftpFile, error) {
	connection, err := c.port(ctx)
	if err != nil {
		return nil, err
	}
	file := &ftpFile{c: c, stop: context.AfterFunc(ctx, func() { connection.Close() }), Conn: connection}
	if _, err := c.ask(1, "RETR "+path); err != nil {
		file.stop()
		connection.Close()

		return nil, err
	}
	if c.secure != nil {
		file.Conn = tls.Client(connection, c.secure)
	}

	return file, nil
}

// ftpFile ends only when the server says that it sent all of it: a connection that breaks looks
// the same as the end of the file.
type ftpFile struct {
	net.Conn
	c      *ftp
	stop   func() bool
	hangUp func() bool
	ended  bool
}

func (f *ftpFile) Read(p []byte) (int, error) {
	if f.ended {
		return 0, io.EOF
	}
	n, err := f.Conn.Read(p)
	// Many servers do not say goodbye in TLS.
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		f.ended = true
		f.Conn.Close()
		if _, err := f.c.answer(2); err != nil {
			return n, err
		}
		err = io.EOF
	}

	return n, err
}

func (f *ftpFile) Close() error {
	f.stop()
	f.hangUp()
	if f.ended {
		return nil
	}

	return f.Conn.Close()
}
