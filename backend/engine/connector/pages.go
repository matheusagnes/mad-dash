package connector

import (
	"context"
	"fmt"
	"maps"
	"math"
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
	// Number sends the page or the cursor as a number, for a service that takes no text there.
	Number bool
	// More is where the answer says that there is another page.
	More string
	// At is where the answer says the number of its page, for a service that does not say how it calls
	// the first one. The first request goes without it.
	At string
	// Total is where the answer says how many pages there are.
	Total string
	// Count is where the answer says how many records there are, and Given how many go in a page,
	// for a service that may give less than what was asked for.
	Count, Given string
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
		if paging.Kind == ByLastItem && !ascending(found, paging.ID) {
			return "", fail(Unexpected, "order") // the ones before the first would be left out
		}
		next := paging.next(answer, whole, found, at)
		goOn, err := each(answer, found)
		if err != nil {
			return "", err
		}
		if next == "" {
			return "", nil
		}
		if !goOn {
			return next, nil
		}
		if before[next] || page == mostPages {
			return "", fail(Unexpected, "pages")
		}
		before[next] = true
		at = next
	}
}

// ascending tells whether the records go from the lowest number to the highest, when they have numbers.
func ascending(records []any, id string) bool {
	last := int64(math.MinInt64)
	for _, record := range records {
		number, err := strconv.ParseInt(plain(At(record, id)), 10, 64)
		if err != nil {
			return true
		}
		if number < last {
			return false
		}
		last = number
	}

	return true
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
		// The question may be some levels down, as the variables of GraphQL.
		for {
			first, rest, nested := strings.Cut(name, ".")
			if !nested {
				break
			}
			deeper, _ := object[first].(map[string]any)
			deeper = maps.Clone(deeper)
			if deeper == nil {
				deeper = map[string]any{}
			}
			object[first] = deeper
			object, name = deeper, rest
		}
		object[name] = value

		return
	}
	call.Query.Set(name, fmt.Sprint(value))
}

func (s *Session) place(call *Call, paging Paging, at string) error {
	switch paging.Kind {
	case ByPage:
		if at == "" && paging.At != "" {
			return nil
		}
		if at == "" {
			at = strconv.Itoa(paging.First)
		}
		if number, err := strconv.Atoi(at); paging.Number && err == nil {
			set(call, paging.Param, number)
		} else {
			set(call, paging.Param, at)
		}
	case ByOffset:
		if offset, err := strconv.Atoi(at); err == nil {
			set(call, paging.Param, offset)
		}
	case ByCursor, ByLastItem:
		if number, err := strconv.ParseInt(at, 10, 64); paging.Number && err == nil {
			set(call, paging.Param, number)
		} else if at != "" {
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
	if given, err := strconv.Atoi(plain(At(answer, p.Given))); p.Given != "" && err == nil && given > 0 {
		sized := *p
		sized.Size, p = given, &sized
	}
	switch p.Kind {
	case ByPage:
		if first, err := strconv.Atoi(plain(At(answer, p.At))); at == "" && p.At != "" && err == nil {
			p.First = first
		}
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
		if len(records) == 0 || p.Size > 0 && p.SizeParam != "" && len(records) < p.Size && p.More == "" && p.Count == "" {
			return ""
		}
		offset, _ := strconv.Atoi(at)
		offset += len(records)
		if count, err := strconv.Atoi(plain(At(answer, p.Count))); p.Count != "" && err == nil && offset >= count {
			return ""
		}

		return strconv.Itoa(offset)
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
