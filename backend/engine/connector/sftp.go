package connector

import (
	"bufio"
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/crypto/ssh"
)

// The packets of SFTP version 3, the one that every server has, that are needed to read a file:
// draft-ietf-secsh-filexfer-02.
const (
	sftpInit    = 1
	sftpVersion = 2
	sftpOpen    = 3
	sftpRead    = 5
	sftpStat    = 17
	sftpStatus  = 101
	sftpHandle  = 102
	sftpData    = 103
	sftpAttrs   = 105
)

func (s *Session) overSFTP(ctx context.Context, address *url.URL, last mark) (*remote, error) {
	connection, hangUp, err := connect(ctx, s.Guard.DialContext, address, "22")
	if err != nil {
		return nil, err
	}
	found, err := s.findSFTP(connection, address, last)
	if err != nil || found.content == nil {
		hangUp()

		return found, err
	}
	found.content.(*sftpFile).hangUp = hangUp

	return found, nil
}

func (s *Session) findSFTP(connection net.Conn, address *url.URL, last mark) (*remote, error) {
	c, err := s.enterSFTP(connection, address.Hostname())
	if err != nil {
		return nil, err
	}
	// As in other programs, /~/ is the folder where the user begins.
	path := strings.TrimPrefix(address.Path, "/~/")
	about, err := c.call(sftpStat, text(nil, path), sftpAttrs)
	if err != nil {
		return nil, err
	}
	found := &remote{mark: mark{Size: -1}}
	if found.Size, found.Modified, err = attributes(about); err != nil {
		return nil, err
	}
	if found.is(last) {
		return found, nil
	}
	const toRead, noAttributes = 1, 0

	opened, err := c.call(sftpOpen, binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(text(nil, path), toRead), noAttributes), sftpHandle)
	if err != nil {
		return nil, err
	}
	handle, _, ok := cutText(opened)
	if !ok {
		return nil, fail(Unexpected, "sftp")
	}
	found.content = &sftpFile{sftp: c, handle: handle, size: found.Size, arrived: map[uint32][]byte{}}

	return found, nil
}

// enterSFTP signs in to the server that was there the first time. The password only leaves after
// the server proved which one it is.
func (s *Session) enterSFTP(connection net.Conn, host string) (*sftp, error) {
	shown, isStranger := "", false
	configuration := &ssh.ClientConfig{User: s.Fields["username"], HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
		shown = ssh.FingerprintSHA256(key)
		if known := s.Fields[HostKey]; known != "" && known != shown {
			isStranger = true

			return fail(Unauthorized, "host_key")
		}

		return nil
	}}
	if s.Fields["auth"] == SSHKey {
		key, err := ssh.ParsePrivateKey([]byte(s.Fields["privateKey"]))
		if err != nil {
			return nil, fail(Unauthorized, "private_key")
		}
		configuration.Auth = []ssh.AuthMethod{ssh.PublicKeys(key)}
	} else {
		password := s.Fields["key"]
		configuration.Auth = []ssh.AuthMethod{ssh.Password(password), ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
			return slices.Repeat([]string{password}, len(questions)), nil
		})}
	}
	encrypted, channels, requests, err := ssh.NewClientConn(connection, host, configuration)
	switch {
	case isStranger:
		return nil, fail(Unauthorized, "host_key")
	case err != nil && strings.Contains(err.Error(), "unable to authenticate"):
		return nil, fail(Unauthorized, "")
	case err != nil:
		return nil, err
	}
	session, err := ssh.NewClient(encrypted, channels, requests).NewSession()
	if err != nil {
		return nil, err
	}
	in, err := session.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := session.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := session.RequestSubsystem("sftp"); err != nil {
		return nil, fail(Rejected, "sftp")
	}
	c := &sftp{in: in, out: bufio.NewReader(out)}
	if _, err := in.Write([]byte{0, 0, 0, 5, sftpInit, 0, 0, 0, 3}); err != nil {
		return nil, err
	}
	if kind, _, _, err := c.receive(); err != nil || kind != sftpVersion {
		return nil, orUnexpected(err)
	}
	if s.Fields == nil {
		s.Fields = map[string]string{}
	}
	s.Fields[HostKey] = shown // Connect keeps it with what was typed

	return c, nil
}

func orUnexpected(err error) error {
	if err != nil {
		return err
	}

	return fail(Unexpected, "sftp")
}

type sftp struct {
	in  io.Writer
	out io.Reader
	id  uint32
}

func (c *sftp) send(kind byte, content []byte) (uint32, error) {
	c.id++
	packet := binary.BigEndian.AppendUint32(nil, uint32(5+len(content)))
	packet = binary.BigEndian.AppendUint32(append(packet, kind), c.id)
	_, err := c.in.Write(append(packet, content...))

	return c.id, err
}

func (c *sftp) receive() (kind byte, id uint32, content []byte, err error) {
	const longest = 256 << 10 // the one of the servers

	var head [9]byte
	if _, err := io.ReadFull(c.out, head[:]); err != nil {
		return 0, 0, nil, err
	}
	length := binary.BigEndian.Uint32(head[:4])
	if length < 5 || length > longest {
		return 0, 0, nil, fail(Unexpected, "sftp")
	}
	content = make([]byte, length-5)
	_, err = io.ReadFull(c.out, content)

	return head[4], binary.BigEndian.Uint32(head[5:]), content, err
}

// call asks for one thing, and waits for it.
func (c *sftp) call(kind byte, content []byte, wants byte) ([]byte, error) {
	id, err := c.send(kind, content)
	if err != nil {
		return nil, err
	}
	is, of, answer, err := c.receive()
	switch {
	case err != nil:
		return nil, err
	case of != id:
		return nil, fail(Unexpected, "sftp")
	case is == sftpStatus:
		return nil, sftpFailure(answer)
	case is != wants:
		return nil, fail(Unexpected, "sftp")
	}

	return answer, nil
}

func sftpFailure(status []byte) error {
	if len(status) < 4 {
		return fail(Unexpected, "sftp")
	}
	switch code := binary.BigEndian.Uint32(status); code {
	case 1: // the end of a file that has less than it said
		return fail(Unavailable, "")
	case 2:
		return fail(Missing, "file")
	case 3:
		return fail(Forbidden, "")
	default:
		return fail(Rejected, strconv.FormatUint(uint64(code), 10))
	}
}

func text(to []byte, value string) []byte {
	return append(binary.BigEndian.AppendUint32(to, uint32(len(value))), value...)
}

func cutText(from []byte) (value, rest []byte, ok bool) {
	if len(from) < 4 {
		return nil, nil, false
	}
	length := binary.BigEndian.Uint32(from)
	if from = from[4:]; uint64(length) > uint64(len(from)) {
		return nil, nil, false
	}

	return from[:length], from[length:], true
}

// attributes gives the size of a file, and when it was changed if the server says it.
func attributes(from []byte) (size int64, modified string, err error) {
	const hasSize, hasOwner, hasPermissions, hasTimes = 1, 2, 4, 8

	bad := fail(Unexpected, "sftp")
	if len(from) < 12 {
		return 0, "", bad
	}
	has := binary.BigEndian.Uint32(from)
	size = int64(binary.BigEndian.Uint64(from[4:]))
	if has&hasSize == 0 || size < 0 {
		return 0, "", bad
	}
	at := 12
	if has&hasOwner != 0 {
		at += 8
	}
	if has&hasPermissions != 0 {
		at += 4
	}
	if at += 4; has&hasTimes != 0 && len(from) >= at+4 { // after the last access
		modified = strconv.FormatUint(uint64(binary.BigEndian.Uint32(from[at:])), 10)
	}

	return size, modified, nil
}

// sftpFile asks for many pieces ahead: one at a time, a server that is far away would take a
// minute for each few megabytes.
type sftpFile struct {
	*sftp
	hangUp      func() bool
	handle      []byte
	size, asked int64
	waiting     []piece // in the order of the file
	arrived     map[uint32][]byte
	now         []byte // what Read did not give yet
}

type piece struct {
	id     uint32
	at     int64
	length int
}

func (f *sftpFile) want(at int64, length int) (piece, error) {
	content := append(binary.BigEndian.AppendUint32(nil, uint32(len(f.handle))), f.handle...)
	content = binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint64(content, uint64(at)), uint32(length))
	id, err := f.send(sftpRead, content)

	return piece{id, at, length}, err
}

func (f *sftpFile) Read(p []byte) (int, error) {
	const ahead, longest = 32, 32 << 10 // what every server gives in a packet

	for len(f.now) == 0 {
		for len(f.waiting) < ahead && f.asked < f.size {
			one, err := f.want(f.asked, int(min(longest, f.size-f.asked)))
			if err != nil {
				return 0, err
			}
			f.waiting = append(f.waiting, one)
			f.asked += int64(one.length)
		}
		if len(f.waiting) == 0 {
			return 0, io.EOF
		}
		first := f.waiting[0]
		content, err := f.wait(first.id)
		if err != nil {
			return 0, err
		}
		if len(content) == 0 || len(content) > first.length {
			return 0, fail(Unexpected, "sftp")
		}
		f.waiting = f.waiting[1:]
		if got := len(content); got < first.length {
			rest, err := f.want(first.at+int64(got), first.length-got)
			if err != nil {
				return 0, err
			}
			f.waiting = slices.Insert(f.waiting, 0, rest)
		}
		f.now = content
	}
	n := copy(p, f.now)
	f.now = f.now[n:]

	return n, nil
}

// wait gives a piece. The others may come before it.
func (f *sftpFile) wait(id uint32) ([]byte, error) {
	for {
		if content, ok := f.arrived[id]; ok {
			delete(f.arrived, id)

			return content, nil
		}
		kind, of, answer, err := f.receive()
		if err != nil {
			return nil, err
		}
		if kind == sftpStatus {
			return nil, sftpFailure(answer)
		}
		content, _, ok := cutText(answer)
		if kind != sftpData || !ok || !slices.ContainsFunc(f.waiting, func(p piece) bool { return p.id == of }) {
			return nil, fail(Unexpected, "sftp")
		}
		f.arrived[of] = content
	}
}

func (f *sftpFile) Close() error {
	f.hangUp()

	return nil
}
