package connector

import (
	"net/http"
	"net/url"
	"path"
)

// Ask is a request that changes nothing at the service.
type Ask struct {
	Method string
	// Base is the address of the API, and Path what goes after it. A * is one part of the path.
	Base, Path string
}

// Lock keeps the session to the requests that the service was declared with, when its permission
// also lets somebody change things there.
func (s *Session) Lock(spec *Spec) {
	if login := spec.Auth.OAuth; login != nil && login.WritesToo {
		s.locked = login
	}
}

func (s *Session) allows(method string, to *url.URL) bool {
	if s.locked == nil {
		return true
	}
	asks := append([]Ask{{http.MethodPost, s.locked.Token, ""}, {http.MethodPost, s.locked.Revoke, ""}}, s.locked.Asks...)
	address := to.Scheme + "://" + to.Host + to.EscapedPath()
	for _, ask := range asks {
		if ask.Base == "" || ask.Method != method {
			continue
		}
		if same, err := path.Match(s.Base(ask.Base)+ask.Path, address); err == nil && same {
			return true
		}
	}

	return false
}
