package connector

import (
	"bufio"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"app/engine/network"
)

// shelf is what a server of files has: one file, that a test changes.
type shelf struct {
	mu       sync.Mutex
	content  string
	changed  int // the moment, as a number
	sent     int // how many times the file left
	entered  int
	refusals int
	breaks   bool // it stops in the middle of the file
}

func (s *shelf) put(content string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.content = content
	s.changed++
}

func (s *shelf) look(at func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	at()
}

// counts are how many times the file left, somebody signed in, and somebody was refused.
func (s *shelf) counts() (sent, entered, refusals int) {
	s.look(func() { sent, entered, refusals = s.sent, s.entered, s.refusals })

	return sent, entered, refusals
}

func listen(t *testing.T, serve func(net.Conn)) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			go serve(connection)
		}
	}()

	return listener.Addr().String()
}

// ftpAt is a server of FTP. With a certificate it takes nobody without encryption, and old is for one
// that does not know EPSV, SIZE and MDTM.
func ftpAt(t *testing.T, s *shelf, secure *tls.Config, old bool) string {
	return listen(t, func(connection net.Conn) {
		defer connection.Close()
		in, isSecure := bufio.NewReader(connection), false
		say := func(text string, args ...any) { fmt.Fprintf(connection, text+"\r\n", args...) }
		var data net.Listener
		user, isIn := "", false
		say("220-Hello\r\n220 there")
		for {
			line, err := in.ReadString('\n')
			if err != nil {
				return
			}
			command, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
			switch {
			case command == "AUTH" && secure != nil:
				say("234 go on")
				connection = tls.Server(connection, secure)
				in, isSecure = bufio.NewReader(connection), true
			case secure != nil && !isSecure:
				say("534 not without encryption")
			case command == "USER":
				user = rest
				say("331 and the password?")
			case command == "PASS":
				if isIn = user == "ana" && rest == secret || user == "anonymous"; !isIn {
					s.look(func() { s.refusals++ })
					say("530 no")

					continue
				}
				s.look(func() { s.entered++ })
				say("230 in")
			case !isIn:
				say("530 who are you")
			case command == "PBSZ" || command == "PROT" || command == "TYPE":
				say("200 fine")
			case command == "SIZE" && !old:
				s.look(func() { say("213 %d", len(s.content)) })
			case command == "MDTM" && !old:
				s.look(func() { say("213 202601010000%02d", s.changed) })
			case command == "EPSV" && !old, command == "PASV":
				data, _ = net.Listen("tcp", "127.0.0.1:0")
				port := data.Addr().(*net.TCPAddr).Port
				if command == "EPSV" {
					say("229 Entering Extended Passive Mode (|||%d|)", port)
				} else {
					say("227 Entering Passive Mode (10,9,8,7,%d,%d)", port>>8, port&255) // where it thinks that it is
				}
			case command == "RETR" && rest != "sales/by city.csv":
				say("550 no such file")
			case command == "RETR":
				say("150 here it comes")
				to, err := data.Accept()
				if err != nil {
					return
				}
				data.Close()
				if isSecure {
					to = tls.Server(to, secure)
				}
				content, breaks := "", false
				s.look(func() { content, breaks, s.sent = s.content, s.breaks, s.sent+1 })
				if breaks {
					content = content[:len(content)/2]
				}
				io.WriteString(to, content)
				to.Close()
				if breaks {
					say("426 something happened")
				} else {
					say("226 done")
				}
			default:
				say("502 what is that")
			}
		}
	})
}

// sftpAt is a server of SFTP. It gives less than it is asked for, and not in the order.
func sftpAt(t *testing.T, s *shelf, host ssh.Signer, allowed ssh.PublicKey) string {
	configuration := &ssh.ServerConfig{
		PasswordCallback: func(who ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
			if who.User() != "ana" || string(password) != secret {
				s.look(func() { s.refusals++ })

				return nil, errors.New("no")
			}

			return nil, nil
		},
		PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if !bytes.Equal(key.Marshal(), allowed.Marshal()) {
				return nil, errors.New("no")
			}

			return nil, nil
		},
	}
	configuration.AddHostKey(host)

	return listen(t, func(connection net.Conn) {
		defer connection.Close()
		_, channels, requests, err := ssh.NewServerConn(connection, configuration)
		if err != nil {
			return
		}
		s.look(func() { s.entered++ })
		go ssh.DiscardRequests(requests)
		for asked := range channels {
			channel, requests, err := asked.Accept()
			if err != nil {
				return
			}
			go func() {
				for request := range requests {
					request.Reply(request.Type == "subsystem", nil)
				}
			}()
			go s.sftp(channel)
		}
	})
}

func (s *shelf) sftp(channel ssh.Channel) {
	defer channel.Close()
	number := binary.BigEndian.AppendUint32
	say := func(kind byte, id uint32, content []byte) {
		channel.Write(append(number(append(number(nil, uint32(5+len(content))), kind), id), content...))
	}
	c := &sftp{out: channel}
	var kept func()
	for {
		kind, id, content, err := c.receive()
		if err != nil {
			return
		}
		switch kind {
		case sftpInit:
			say(sftpVersion, 3, nil)
		case sftpStat, sftpOpen:
			path, _, _ := cutText(content)
			if string(path) != "/sales/by city.csv" {
				say(sftpStatus, id, number(nil, 2))

				continue
			}
			if kind == sftpOpen {
				s.look(func() { s.sent++ })
				say(sftpHandle, id, text(nil, "h"))

				continue
			}
			s.look(func() {
				about := binary.BigEndian.AppendUint64(number(nil, 1|2|4|8), uint64(len(s.content)))
				for _, value := range []int{500, 500, 0o644, 7, s.changed} {
					about = number(about, uint32(value))
				}
				say(sftpAttrs, id, about)
			})
		case sftpRead:
			_, rest, _ := cutText(content)
			at, length := binary.BigEndian.Uint64(rest), binary.BigEndian.Uint32(rest[8:])
			s.look(func() {
				piece := s.content[at:min(int(at)+int(length), len(s.content))]
				if len(piece) > 1000 {
					piece = piece[:len(piece)*2/3]
				}
				answer := func() { say(sftpData, id, text(nil, piece)) }
				if kept == nil && at%(32<<10) == 0 && int(at)+len(piece) < len(s.content)/2 {
					kept = answer // the next one, which was asked for already, goes first

					return
				}
				answer()
				if kept != nil {
					kept()
					kept = nil
				}
			})
		}
	}
}

func signer(t *testing.T) (ssh.Signer, string) {
	t.Helper()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	made, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(private, "")
	if err != nil {
		t.Fatal(err)
	}

	return made, string(pem.EncodeToMemory(block))
}

func trusted(t *testing.T) (*tls.Config, *x509.CertPool) {
	t.Helper()
	server := httptest.NewTLSServer(nil)
	t.Cleanup(server.Close)
	pool := x509.NewCertPool()
	pool.AddCert(server.Certificate())

	return &tls.Config{Certificates: server.TLS.Certificates}, pool
}

var byCity = map[string]any{"table": "sales", "known": []any{"Cidade", "Valor"}, "columns": []any{
	map[string]any{"name": "city", "from": "Cidade", "type": "text"}, map[string]any{"name": "amount", "from": "Valor", "type": "integer"},
}}

func since(version string) func(*Request) { return func(r *Request) { r.Version = version } }

func TestAFileFromEachKindOfServer(t *testing.T) {
	certificate, roots := trusted(t)
	host, _ := signer(t)
	mine, private := signer(t)
	long := "Cidade,Valor\n" + strings.Repeat("Recife,12345\n", 60_000)
	for name, one := range map[string]struct {
		scheme string
		at     func(*shelf) string
		fields map[string]string
		// blind is for a server that does not say when a file changed.
		blind bool
	}{
		"FTP":             {"ftp", func(s *shelf) string { return ftpAt(t, s, nil, false) }, map[string]string{"auth": BasicKey, "username": "ana", "key": secret}, false},
		"FTP for anybody": {"ftp", func(s *shelf) string { return ftpAt(t, s, nil, false) }, map[string]string{"auth": NoKey}, false},
		"an old FTP":      {"ftp", func(s *shelf) string { return ftpAt(t, s, nil, true) }, map[string]string{"auth": NoKey}, true},
		"FTPS":            {"ftps", func(s *shelf) string { return ftpAt(t, s, certificate, false) }, map[string]string{"auth": BasicKey, "username": "ana", "key": secret}, false},
		"SFTP":            {"sftp", func(s *shelf) string { return sftpAt(t, s, host, mine.PublicKey()) }, map[string]string{"auth": BasicKey, "username": "ana", "key": secret}, false},
		"SFTP with a key": {"sftp", func(s *shelf) string { return sftpAt(t, s, host, mine.PublicKey()) }, map[string]string{"auth": SSHKey, "username": "ana", "privateKey": private}, false},
	} {
		t.Run(name, func(t *testing.T) {
			there := &shelf{content: "Cidade,Valor\nRecife,20\n"}
			s := (&fake{}).session(one.fields)
			s.Fields["url"], s.Guard, s.roots = one.scheme+"://"+one.at(there)+"/sales/by%20city.csv", &network.Guard{}, roots
			if wrong := Valid(file{}.Spec(), s.Fields); wrong != "" {
				t.Fatal(wrong)
			}
			if _, err := (file{}).Check(t.Context(), s); err != nil {
				t.Fatal(err)
			}
			rows, next, err := read(t, file{}, s, byCity, nil)
			if err != nil || !slices.Equal(rows, []string{"Recife 20"}) || next.Same || next.Version == "" {
				t.Fatalf("%q %+v %v", rows, next, err)
			}
			there.look(func() { there.sent = 0 })
			rows, same, err := read(t, file{}, s, byCity, since(next.Version))
			if sent, _, _ := there.counts(); err != nil || len(rows) != 0 || !same.Same || (sent > 0) != one.blind {
				t.Errorf("%q %+v %v, and it left %d times", rows, same, err, sent)
			}
			// In many packets.
			there.put(long)
			if rows, next, err = read(t, file{}, s, byCity, since(next.Version)); !Is(err, TooLarge) { // of rows
				t.Errorf("%d %+v %v", len(rows), next, err)
			}
			s.Limits.Rows = 100_000
			if rows, _, err = read(t, file{}, s, byCity, nil); err != nil || len(rows) != 60_000 || rows[59_999] != "Recife 12345" {
				t.Errorf("%d %v", len(rows), err)
			}
			s.FileBytes = 100
			if _, _, err = read(t, file{}, s, byCity, nil); !Is(err, TooLarge) {
				t.Error(err)
			}
			s.Fields["url"] = strings.Replace(s.Fields["url"], "sales", "nothing", 1)
			if _, _, err = read(t, file{}, s, byCity, nil); !Is(err, Missing) {
				t.Error(err)
			}
			if one.fields["auth"] == BasicKey {
				s.Fields["key"] = "another"
				_, err := (file{}).Check(t.Context(), s)
				if _, _, refusals := there.counts(); !Is(err, Unauthorized) || refusals == 0 {
					t.Error(err)
				}
			}
		})
	}
}

func TestAFileThatBreaksInTheMiddleIsNotAFile(t *testing.T) {
	there := &shelf{content: "Cidade,Valor\nRecife,20\nNatal,30\n", breaks: true}
	for _, old := range []bool{true, false} {
		s := (&fake{}).session(map[string]string{"url": "ftp://" + ftpAt(t, there, nil, old) + "/sales/by city.csv"})
		s.Guard = &network.Guard{}
		if rows, _, err := read(t, file{}, s, byCity, nil); !Is(err, Unavailable) || len(rows) != 0 {
			t.Errorf("%q %v", rows, err)
		}
	}
}

// The password goes to nobody who only has the address of the server.
func TestAnotherServerAtTheSameAddress(t *testing.T) {
	there := &shelf{content: "Cidade,Valor\nRecife,20\n"}
	first, _ := signer(t)
	second, _ := signer(t)
	at := func(host ssh.Signer) string {
		return "sftp://" + sftpAt(t, there, host, host.PublicKey()) + "/sales/by%20city.csv"
	}
	s := (&fake{}).session(map[string]string{"url": at(first), "auth": BasicKey, "username": "ana", "key": secret})
	s.Guard = &network.Guard{}
	if _, err := (file{}).Check(t.Context(), s); err != nil || s.Fields[HostKey] != ssh.FingerprintSHA256(first.PublicKey()) {
		t.Fatal(err, s.Fields[HostKey])
	}
	s.Fields["url"] = at(second)
	_, _, err := read(t, file{}, s, byCity, nil)
	if _, entered, refusals := there.counts(); !Is(err, Unauthorized) || err.(*Failure).Reason != "host_key" || entered != 1 || refusals != 0 {
		t.Error(err, entered, refusals)
	}
	s.Fields[HostKey] = "" // somebody says that it is another one now
	if _, err := (file{}).Check(t.Context(), s); err != nil || s.Fields[HostKey] != ssh.FingerprintSHA256(second.PublicKey()) {
		t.Error(err)
	}
}

func TestTheNetworkOfAServerOfFiles(t *testing.T) {
	there := &shelf{content: "Cidade,Valor\nRecife,20\n"}
	host, _ := signer(t)
	certificate, _ := trusted(t)
	for address, reason := range map[string]string{
		"ftp://" + ftpAt(t, there, nil, false): "private", "sftp://" + sftpAt(t, there, host, host.PublicKey()): "private",
		"ftp://8.8.8.8": "insecure", "ftp://169.254.169.254": "private",
		// Its certificate is of nobody that is known.
		"ftps://" + ftpAt(t, there, certificate, false): "certificate",
	} {
		s := (&fake{}).session(map[string]string{"url": address + "/sales/by%20city.csv", "auth": BasicKey, "username": "ana", "key": secret})
		s.Guard = &network.Guard{BlockPrivate: reason == "private"}
		if _, err := (file{}).Check(t.Context(), s); !Is(err, Refused) || err.(*Failure).Reason != reason {
			t.Errorf("%s: %v", address, err)
		}
	}
	if _, entered, refusals := there.counts(); entered+refusals != 0 {
		t.Error("somebody got the password")
	}
}

func TestWhatTellsThatAFileIsTheSame(t *testing.T) {
	content, headers, isSmart, sent := "Cidade,Valor\nRecife,20\n", http.Header{}, false, 0
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		for name, values := range headers {
			w.Header()[name] = values
		}
		if isSmart && (r.Header.Get("If-None-Match") != "" && r.Header.Get("If-None-Match") == headers.Get("Etag") || r.Header.Get("If-Modified-Since") != "") {
			w.WriteHeader(http.StatusNotModified)

			return
		}
		sent++
		io.WriteString(w, content)
	})
	s := f.session(map[string]string{"url": f.URL + "/sales.csv"})
	same := func(version string) (bool, string) {
		t.Helper()
		_, next, err := read(t, file{}, s, byCity, since(version))
		if err != nil {
			t.Fatal(err)
		}

		return next.Same, next.Version
	}
	for name, one := range map[string]struct {
		headers http.Header
		isSmart bool
	}{
		"by its tag": {http.Header{"Etag": {`"1"`}}, true}, "by its date": {http.Header{"Last-Modified": {"Thu, 01 Jan 2026 00:00:00 GMT"}}, true},
		"by a tag that the server only shows": {http.Header{"Etag": {`"1"`}}, false}, "by its content": {http.Header{}, false},
	} {
		headers, isSmart = one.headers, one.isSmart
		_, version := same("")
		if is, _ := same(version); !is {
			t.Errorf("%s: it is read again", name)
		}
		// Another address is another file, whatever its server says of it.
		s.Fields["url"] = f.URL + "/other.csv"
		if is, _ := same(version); is {
			t.Errorf("%s: it is the same at another address", name)
		}
		s.Fields["url"] = f.URL + "/sales.csv"
	}
	headers = http.Header{"Etag": {`"1"`}}
	_, version := same("")
	headers, content = http.Header{"Etag": {`"2"`}}, "Cidade,Valor\nRecife,21\n"
	if is, _ := same(version); is {
		t.Error("what changed was not read")
	}
}

func TestWhatAFileLostIsForAPersonToDecide(t *testing.T) {
	body := "Cidade,Valor\nRecife,20\n"
	f := serve(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, body) })
	s := f.session(map[string]string{"url": f.URL})
	_, next, err := read(t, file{}, s, byCity, nil)
	if err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string]Failure{
		"Cidade,Total\nRecife,20\n": {Code: Columns, Reason: "amount"}, "Cidade,Valor\nRecife,many\n": {Code: Values, Reason: "amount"},
		"a,b\n1,2\n": {Code: Unexpected, Reason: "columns"}, "Cidade,Valor\n": {Code: Unexpected, Reason: "empty"}, "": {Code: Unexpected, Reason: "empty"},
	} {
		body = text
		rows, _, err := read(t, file{}, s, byCity, since(next.Version))
		if got, ok := errors.AsType[*Failure](err); !ok || *got != want {
			t.Errorf("%q: %q %v", text, rows, err)
		}
	}
	// One without rows is read when somebody says so.
	body = "Cidade,Valor\n"
	if rows, _, err := read(t, file{}, s, byCity, nil); err != nil || len(rows) != 0 {
		t.Errorf("%q %v", rows, err)
	}
}

func TestTheFieldsOfAServerOfFiles(t *testing.T) {
	const at = "://files.example.com/a.csv"
	for _, one := range []struct {
		wrong  string
		fields map[string]string
	}{
		{"", map[string]string{"url": "ftp" + at}}, {"", map[string]string{"url": "https" + at, "auth": BearerKey, "key": "k"}},
		{"", map[string]string{"url": "sftp" + at, "auth": SSHKey, "username": "u", "privateKey": "a\nb"}},
		{"url", map[string]string{"url": "file" + at}}, {"url", map[string]string{"url": "ftp://u:p@files.example.com/a.csv"}},
		{"url", map[string]string{"url": "ftp://files.example.com"}}, {"url", map[string]string{"url": "ftp://files.example.com/folder/"}},
		{"url", map[string]string{"url": "ftp://files.example.com/a%0D%0ADELE%20b"}},
		{"auth", map[string]string{"url": "sftp" + at}}, {"auth", map[string]string{"url": "ftp" + at, "auth": BearerKey, "key": "k"}},
		{"auth", map[string]string{"url": "https" + at, "auth": SSHKey, "privateKey": "k"}},
		{"username", map[string]string{"url": "ftps" + at, "auth": BasicKey, "key": "k"}},
		{"privateKey", map[string]string{"url": "sftp" + at, "auth": SSHKey, "username": "u"}},
		{HostKey, map[string]string{"url": "sftp" + at, "auth": BasicKey, "username": "u", "key": "k", HostKey: "aa:bb"}},
		{"username", map[string]string{"url": "ftp" + at, "auth": BasicKey, "key": "k", "username": "u\r\nDELE b"}},
	} {
		if got := Valid(file{}.Spec(), one.fields); got != one.wrong {
			t.Errorf("%v: %q", one.fields, got)
		}
	}
	if got := Valid(rest{}.Spec(), map[string]string{"url": "ftp" + at}); got != "url" {
		t.Errorf("an API is at %q", got)
	}
}

func TestAServerOfFilesThatSaysNothingIsLeft(t *testing.T) {
	address := listen(t, func(connection net.Conn) { time.Sleep(time.Minute) })
	s := (&fake{}).session(map[string]string{"url": "ftp://" + address + "/a.csv"})
	s.Guard = &network.Guard{}
	before := fetching
	fetching = 50 * time.Millisecond
	defer func() { fetching = before }()
	if _, err := (file{}).Check(t.Context(), s); !Is(err, Unavailable) || err.(*Failure).Reason != "timeout" {
		t.Error(err)
	}
}
