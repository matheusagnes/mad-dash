package connector

import (
	"cmp"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// fileAddresses are the kinds of address that a spreadsheet may be at.
var fileAddresses = []string{"https", "http", "sftp", "ftps", "ftp"}

// SSHKey is a way to sign in to SFTP besides the ones of an API.
const SSHKey = "sshKey"

// HostKey is the field with the key of an SFTP server. The first one that it shows is kept, and
// no other is taken for the same server after that.
const HostKey = "hostKey"

// fetching is how long a file may take to come. The tests change it.
var fetching = 2 * time.Minute

// mark tells a file from the one that comes after it at the same address.
type mark struct {
	Of       string `json:"of"` // the address, for another one to be another file
	ETag     string `json:"etag,omitzero"`
	Modified string `json:"modified,omitzero"` // as the server writes it
	Size     int64  `json:"size"`              // or -1
	Sum      string `json:"sum"`
}

func markOf(version string) mark {
	found := mark{}
	if json.Unmarshal([]byte(version), &found) != nil {
		return mark{}
	}

	return found
}

func (m mark) String() string {
	written, _ := json.Marshal(m)

	return string(written)
}

// is tells, before the file comes, whether it is the last one.
func (m mark) is(last mark) bool {
	if last.Sum == "" {
		return false
	}
	if m.ETag != "" || last.ETag != "" {
		return m.ETag == last.ETag
	}

	return m.Modified != "" && m.Modified == last.Modified && m.Size >= 0 && m.Size == last.Size
}

// remote is a file at a server. It has no content when it is the one that was read the last time.
type remote struct {
	mark
	content io.ReadCloser
}

// fetched is a file that came to the disk.
type fetched struct {
	*os.File
	mark
	same bool // as the last one, so there is nothing in it
}

func (f *fetched) done() {
	f.Close()
	os.Remove(f.Name())
}

// fetch brings the file of the connection. Whoever gets it calls done.
func (s *Session) fetch(ctx context.Context, last mark) (*fetched, error) {
	address, err := url.Parse(s.Fields["url"])
	if err != nil {
		return nil, fail(Refused, "address")
	}
	sum := sha256.Sum256([]byte(s.Fields["url"]))
	of := hex.EncodeToString(sum[:8])
	if last.Of != of {
		last = mark{}
	}
	ask := s.overHTTP
	switch address.Scheme {
	case "ftp", "ftps":
		ask = s.overFTP
	case "sftp":
		ask = s.overSFTP
	}
	limited, cancel := context.WithTimeout(ctx, fetching)
	defer cancel()
	found, err := ask(limited, address, last)
	if err != nil {
		return nil, late(ctx, limited, err)
	}
	found.Of = of
	if found.content == nil {
		return &fetched{mark: last, same: true}, nil
	}
	defer found.content.Close()
	if found.Size > s.FileBytes {
		return nil, fail(TooLarge, "")
	}
	temporary, err := os.CreateTemp("", "sheet-*")
	if err != nil {
		return nil, err
	}
	file, hash := &fetched{File: temporary, mark: found.mark}, sha256.New()
	size, err := io.Copy(io.MultiWriter(temporary, hash), io.LimitReader(found.content, s.FileBytes+1))
	switch {
	case err != nil:
		err = late(ctx, limited, err)
	case size > s.FileBytes:
		err = fail(TooLarge, "")
	case found.Size >= 0 && size != found.Size:
		err = fail(Unavailable, "") // somebody is writing it right now
	}
	if err != nil {
		file.done()

		return nil, err
	}
	file.Sum = hex.EncodeToString(hash.Sum(nil))
	file.same = file.Sum == last.Sum

	return file, nil
}

// late keeps the failures that already say what they are about.
func late(ctx, limited context.Context, err error) error {
	if _, ok := errors.AsType[*Failure](err); ok {
		return err
	}
	if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return fail(Refused, "certificate")
	}
	if limited.Err() != nil {
		err = limited.Err() // the connection was closed, and says only that
	}

	return unreachable(ctx, err)
}

func (s *Session) overHTTP(ctx context.Context, address *url.URL, last mark) (*remote, error) {
	header := http.Header{"Accept": {"*/*"}}
	if last.ETag != "" {
		header.Set("If-None-Match", last.ETag)
	} else if last.Modified != "" {
		header.Set("If-Modified-Since", last.Modified)
	}
	response, err := s.open(ctx, &Call{URL: address.String(), Sign: signed(s), Header: header})
	if err != nil {
		return nil, err
	}
	if response.StatusCode == http.StatusNotModified {
		response.Body.Close()

		return &remote{}, nil
	}
	if err := judge(&Answer{Status: response.StatusCode, Header: response.Header}); err != nil {
		response.Body.Close()

		return nil, err
	}
	const longest = 256

	found := &remote{mark{ETag: response.Header.Get("ETag"), Modified: response.Header.Get("Last-Modified"), Size: response.ContentLength}, response.Body}
	if len(found.ETag) > longest {
		found.ETag = ""
	}
	if len(found.Modified) > longest {
		found.Modified = ""
	}
	if found.is(last) {
		// The server does not know how to answer only that.
		response.Body.Close()
		found.content = nil
	}

	return found, nil
}

// connect reaches the server of an address that is not of HTTP. The end of the context closes the
// connection, and so does the function, which says whether it was still open.
func connect(ctx context.Context, dial func(ctx context.Context, network, address string) (net.Conn, error), address *url.URL, port string) (net.Conn, func() bool, error) {
	connection, err := dial(ctx, "tcp", net.JoinHostPort(address.Hostname(), cmp.Or(address.Port(), port)))
	if err != nil {
		return nil, nil, err
	}
	stop := context.AfterFunc(ctx, func() { connection.Close() })

	return connection, func() bool {
		defer connection.Close()

		return stop()
	}, nil
}

// wrongAccess gives the field that does not go with the kind of the address, or nothing.
func wrongAccess(fields map[string]string) string {
	address, err := url.Parse(fields["url"])
	if err != nil {
		return "url"
	}
	auth := cmp.Or(fields["auth"], NoKey)
	switch address.Scheme {
	case "sftp":
		if auth != BasicKey && auth != SSHKey {
			return "auth"
		}
	case "ftp", "ftps":
		if auth != BasicKey && auth != NoKey {
			return "auth"
		}
	default:
		if auth == SSHKey {
			return "auth"
		}

		return ""
	}
	switch known := fields[HostKey]; {
	case strings.TrimLeft(address.Path, "/") == "" || strings.HasSuffix(address.Path, "/") || strings.ContainsAny(address.Path, "\r\n\x00") || address.RawQuery != "" || address.Fragment != "":
		return "url" // of a folder, or with a # that is part of a name
	case auth != NoKey && fields["username"] == "":
		return "username"
	case auth == SSHKey && fields["privateKey"] == "":
		return "privateKey"
	case known != "" && !strings.HasPrefix(known, "SHA256:"):
		return HostKey
	}

	return ""
}
