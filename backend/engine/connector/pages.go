package connector

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"strconv"
	"strings"
)

// The ways that services give a long list.
const (
	OnePage    = "none"
	ByPage     = "page"
	ByOffset   = "offset"
	ByCursor   = "cursor" // the answer has what to send to get the next one
	ByLink     = "link"   // the answer has the address of the next one
	ByLastItem = "last"   // the id of the last record goes in the next request
)

// Paging says how a service gives a long list.
type Paging struct {
	Kind      string
	Param     string // that has the page, the offset or the cursor
	SizeParam string
	Size      int
	First     int // the number of the first page
	// Next is where the cursor or the address is in the answer. The address may also be in the
	// header Link.
	Next string
	// More is where the answer says that there is another page.
	More string
	// Total is where the answer says how many pages there are.
	Total string
	// ID is the field of the last record, for ByLastItem.
	ID string
}

// mostPages stops a service that never ends.
const mostPages = 20_000

// Each gives the records of every page. Records is where they are in the answer. It begins at
// a page that it gave before, and stops when each returns false, giving where it was.
func (s *Session) Each(ctx context.Context, call *Call, records string, paging Paging, from string, each func(page any, records []any) (bool, error)) (string, error) {
	base := *call
	base.Query = maps.Clone(call.Query)
	if base.Query == nil {
		base.Query = url.Values{}
	}
	if object, ok := call.JSON.(map[string]any); ok {
		base.JSON = maps.Clone(object)
	}
	if paging.SizeParam != "" && paging.Size > 0 {
		set(&base, paging.SizeParam, paging.Size)
	}
	before := map[string]bool{}
	for at, page := from, 1; ; page++ {
		request := base
		request.Query = maps.Clone(base.Query)
		if object, ok := base.JSON.(map[string]any); ok {
			request.JSON = maps.Clone(object)
		}
		if err := s.place(&request, paging, at); err != nil {
			return "", err
		}
		answer, whole, err := s.ask(ctx, &request)
		if err != nil {
			return "", err
		}
		found, ok := List(answer, records)
		if !ok && !(answer == nil || At(answer, records) == nil && empties(answer, records)) {
			return "", fail(Unexpected, "records")
		}
		if ok && len(found) == 1 && found[0] == nil {
			found = nil
		}
		next := paging.next(answer, whole, found, at)
		goOn, err := each(answer, found)
		if err != nil {
			return "", err
		}
		if next == "" {
			return "", nil
		}
		if before[next] || page == mostPages {
			return "", fail(Unexpected, "pages")
		}
		before[next] = true
		if !goOn {
			return next, nil
		}
		at = next
	}
}

// empties accepts an answer that leaves the list out when there is nothing in it, but not one
// where the way to it is gone.
func empties(answer any, records string) bool {
	parent, _, _ := cutLast(records)

	return records != "" && At(answer, parent) != nil
}

func cutLast(path string) (parent, name string, nested bool) {
	i := strings.LastIndexByte(path, '.')
	if i < 0 {
		return "", path, false
	}

	return path[:i], path[i+1:], true
}

// set puts a part of the paging where the rest of the question is.
func set(call *Call, name string, value any) {
	if object, ok := call.JSON.(map[string]any); ok {
		object[name] = value

		return
	}
	call.Query.Set(name, fmt.Sprint(value))
}

func (s *Session) place(call *Call, paging Paging, at string) error {
	switch paging.Kind {
	case ByPage:
		if at == "" {
			at = strconv.Itoa(paging.First)
		}
		set(call, paging.Param, at)
	case ByOffset:
		if offset, err := strconv.Atoi(at); err == nil {
			set(call, paging.Param, offset)
		}
	case ByCursor, ByLastItem:
		if at != "" {
			set(call, paging.Param, at)
		}
	case ByLink:
		if at == "" {
			return nil
		}
		// An address in an answer must not take the credential to somebody else.
		home, err := url.Parse(call.URL)
		if err != nil {
			return fail(Refused, "address")
		}
		to, err := home.Parse(at)
		if err != nil || to.Host != home.Host || to.Scheme != home.Scheme || to.User != nil {
			return fail(Refused, "next")
		}
		call.URL, call.Query = to.String(), nil
	}

	return nil
}

// next is empty at the end.
func (p *Paging) next(answer any, whole *Answer, records []any, at string) string {
	if more, ok := At(answer, p.More).(bool); p.More != "" && ok && !more {
		return ""
	}
	switch p.Kind {
	case ByPage:
		number, err := strconv.Atoi(at)
		if err != nil {
			number = p.First
		}
		if total, err := strconv.Atoi(plain(At(answer, p.Total))); p.Total != "" && err == nil {
			if number+1-p.First >= total {
				return ""
			}
		} else if len(records) == 0 || p.Size > 0 && p.SizeParam != "" && len(records) < p.Size && p.More == "" {
			return ""
		}

		return strconv.Itoa(number + 1)
	case ByOffset:
		if len(records) == 0 || p.Size > 0 && p.SizeParam != "" && len(records) < p.Size && p.More == "" {
			return ""
		}
		offset, _ := strconv.Atoi(at)

		return strconv.Itoa(offset + len(records))
	case ByCursor:
		return plain(At(answer, p.Next))
	case ByLastItem:
		if len(records) == 0 || p.Size > 0 && len(records) < p.Size && p.More == "" {
			return ""
		}

		return plain(At(records[len(records)-1], p.ID))
	case ByLink:
		if p.Next != "" {
			return plain(At(answer, p.Next))
		}

		return linked(whole.Header.Values("Link"))
	}

	return ""
}

// linked reads the next address of a header Link.
func linked(headers []string) string {
	for _, header := range headers {
		for part := range strings.SplitSeq(header, ",") {
			address, parameters, _ := strings.Cut(strings.TrimSpace(part), ";")
			if strings.Contains(strings.ReplaceAll(parameters, `"`, ""), "rel=next") && strings.HasPrefix(address, "<") {
				return strings.Trim(address, "<>")
			}
		}
	}

	return ""
}
