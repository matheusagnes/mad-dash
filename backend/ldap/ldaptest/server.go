// Package ldaptest is a small LDAP server for the tests: it knows how to bind, and how to
// search with the filters that people write in the settings.
package ldaptest

import (
	"net"
	"strings"
	"sync"
	"testing"

	ber "github.com/go-asn1-ber/asn1-ber"
	"github.com/go-ldap/ldap/v3"
)

// Entry is somebody, or a group.
type Entry struct {
	DN         string
	Password   string
	Attributes map[string][]string
}

type Server struct {
	URL string

	mutex   sync.Mutex
	entries []Entry
	binds   []string
	refuse  bool
}

// New starts a server that only answers searches to who entered.
func New(t testing.TB, entries ...Entry) *Server {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := &Server{URL: "ldap://" + listener.Addr().String(), entries: entries}
	t.Cleanup(func() { listener.Close() })
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			go server.serve(connection)
		}
	}()

	return server
}

// Set changes what the directory has.
func (s *Server) Set(entries ...Entry) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	s.entries = entries
}

// Break makes every answer a failure of the server.
func (s *Server) Break(broken bool) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	s.refuse = broken
}

// Binds are the DNs that tried to enter.
func (s *Server) Binds() []string {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	return append([]string(nil), s.binds...)
}

func (s *Server) serve(connection net.Conn) {
	defer connection.Close()
	in := false
	for {
		packet, err := ber.ReadPacket(connection)
		if err != nil || len(packet.Children) < 2 {
			return
		}
		id, request := packet.Children[0].Value, packet.Children[1]
		answer := func(operation *ber.Packet) {
			message := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSequence, nil, "")
			message.AppendChild(ber.NewInteger(ber.ClassUniversal, ber.TypePrimitive, ber.TagInteger, id, ""))
			message.AppendChild(operation)
			_, _ = connection.Write(message.Bytes())
		}
		switch request.Tag {
		case ldap.ApplicationBindRequest:
			code := s.bind(request.Children[1].Data.String(), request.Children[2].Data.String())
			in = code == ldap.LDAPResultSuccess
			answer(result(ldap.ApplicationBindResponse, code))
		case ldap.ApplicationSearchRequest:
			code := uint16(ldap.LDAPResultInsufficientAccessRights)
			if in {
				var found []Entry
				found, code = s.search(request)
				for _, entry := range found {
					answer(written(entry.only(request.Children[7])))
				}
			}
			answer(result(ldap.ApplicationSearchResultDone, code))
		default:
			return
		}
	}
}

func (s *Server) bind(dn, password string) uint16 {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	s.binds = append(s.binds, dn)
	if s.refuse {
		return ldap.LDAPResultUnavailable
	}
	// As the protocol says, and a trap for who forgets it.
	if password == "" {
		return ldap.LDAPResultSuccess
	}
	for _, entry := range s.entries {
		if strings.EqualFold(entry.DN, dn) && entry.Password == password {
			return ldap.LDAPResultSuccess
		}
	}

	return ldap.LDAPResultInvalidCredentials
}

func (s *Server) search(request *ber.Packet) ([]Entry, uint16) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	base := strings.ToLower(request.Children[0].Data.String())
	most, _ := request.Children[3].Value.(int64)
	var found []Entry
	for _, entry := range s.entries {
		if !strings.HasSuffix(strings.ToLower(entry.DN), base) || !matches(entry, request.Children[6]) {
			continue
		}
		if most > 0 && int64(len(found)) == most {
			return found, ldap.LDAPResultSizeLimitExceeded
		}
		found = append(found, entry)
	}

	return found, ldap.LDAPResultSuccess
}

func matches(entry Entry, filter *ber.Packet) bool {
	switch filter.Tag {
	case ldap.FilterAnd:
		for _, one := range filter.Children {
			if !matches(entry, one) {
				return false
			}
		}

		return true
	case ldap.FilterOr:
		for _, one := range filter.Children {
			if matches(entry, one) {
				return true
			}
		}

		return false
	case ldap.FilterPresent:
		return len(entry.values(filter.Data.String())) > 0
	case ldap.FilterEqualityMatch:
		for _, value := range entry.values(filter.Children[0].Data.String()) {
			if strings.EqualFold(value, filter.Children[1].Data.String()) {
				return true
			}
		}
	}

	return false
}

func (e Entry) values(name string) []string {
	for known, values := range e.Attributes {
		if strings.EqualFold(known, name) {
			return values
		}
	}

	return nil
}

// only leaves what was asked for, as a directory does.
func (e Entry) only(asked *ber.Packet) Entry {
	if len(asked.Children) == 0 {
		return e
	}
	left := Entry{DN: e.DN, Attributes: map[string][]string{}}
	for _, one := range asked.Children {
		name := one.Data.String()
		if name == "*" {
			return e
		}
		for known, values := range e.Attributes {
			if strings.EqualFold(known, name) {
				left.Attributes[known] = values
			}
		}
	}

	return left
}

func written(entry Entry) *ber.Packet {
	packet := ber.Encode(ber.ClassApplication, ber.TypeConstructed, ldap.ApplicationSearchResultEntry, nil, "")
	packet.AppendChild(text(entry.DN))
	attributes := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSequence, nil, "")
	for name, values := range entry.Attributes {
		attribute := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSequence, nil, "")
		attribute.AppendChild(text(name))
		set := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSet, nil, "")
		for _, value := range values {
			set.AppendChild(text(value))
		}
		attribute.AppendChild(set)
		attributes.AppendChild(attribute)
	}
	packet.AppendChild(attributes)

	return packet
}

func result(operation ber.Tag, code uint16) *ber.Packet {
	packet := ber.Encode(ber.ClassApplication, ber.TypeConstructed, operation, nil, "")
	packet.AppendChild(ber.NewInteger(ber.ClassUniversal, ber.TypePrimitive, ber.TagEnumerated, int64(code), ""))
	packet.AppendChild(text(""))
	packet.AppendChild(text(""))

	return packet
}

func text(value string) *ber.Packet {
	return ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, value, "")
}
