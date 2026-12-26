package connector

import (
	"net/http"
	"net/url"
	"path"
)

// Ask is a request that a service was declared with. It changes nothing there, except at a Destination,
// where it only reaches what was made for the rows.
type Ask struct {
	Method string
	// Base is the address of the API, and Path what goes after it. A * is one part of the path.
	Base, Path string
}

// Lock keeps the session to the requests that the service was declared with, if it has a list.
func (s *Session) Lock(spec *Spec) {
	if spec.Auth.Asks == nil {
		return
	}
	s.asks = spec.Auth.Asks
	if login := spec.Auth.OAuth; login != nil {
		s.asks = append([]Ask{{http.MethodPost, login.Token, ""}, {http.MethodPost, login.Revoke, ""}}, s.asks...)
	}
}

func (s *Session) allows(method string, to *url.URL) bool {
	if s.asks == nil {
		return true
	}
	address := to.Scheme + "://" + to.Host + to.EscapedPath()
	for _, ask := range s.asks {
		if ask.Base == "" || ask.Method != method {
			continue
		}
		if same, err := path.Match(s.Base(ask.Base)+ask.Path, address); err == nil && same {
			return true
		}
	}

	return false
}
