package connector

import (
	"context"
	"strconv"
	"strings"
	"time"
)

// changes is a list that is asked for in the order in which its records changed, for the services
// that number the pages. By number, a record that somebody changes while the list is read leaves
// a hole where another falls, and some services stop at ten thousand. So each page is the first
// one of what changed since the last record of the one before, which comes twice.
type changes struct {
	field string // when a record changed
	size  int    // of a page
	// step is how exact the question can be. Zero is a second.
	step time.Duration
	// call asks for a page of what changed since a moment. The first one is zero, and the others are
	// only for when a whole page changed at the same time.
	call func(s *Session, since time.Time, page int) *Call
}

func (c *changes) read(ctx context.Context, s *Session, r *Request, records string, each func(record any) error) (string, error) {
	since, page, err := c.from(r)
	if err != nil {
		return "", err
	}
	step := max(c.step, time.Millisecond)
	if c.step == 0 {
		step = time.Second
	}
	for range pagesAtOnce {
		found := 0
		last := time.Time{}
		if _, err := s.Each(ctx, c.call(s, since, page), records, Paging{Kind: OnePage}, "", func(_ any, list []any) (bool, error) {
			found = len(list)
			for _, record := range list {
				at, ok := momentOf(At(record, c.field), time.UTC)
				if !ok || at.Before(last) {
					return false, fail(Unexpected, "order")
				}
				last = at
				if err := each(record); err != nil {
					return false, err
				}
			}

			return true, nil
		}); err != nil {
			return "", err
		}
		if found < c.size {
			return "", nil
		}
		if last = last.UTC().Truncate(step); last.After(since) {
			since, page = last, 0
		} else {
			page++
		}
	}

	return since.Format(time.RFC3339Nano) + " " + strconv.Itoa(page), nil
}

func (c *changes) from(r *Request) (time.Time, int, error) {
	if r.Page == "" {
		return r.Since, 0, nil
	}
	moment, number, _ := strings.Cut(r.Page, " ")
	since, err := time.Parse(time.RFC3339Nano, moment)
	page, wrong := strconv.Atoi(number)
	if err != nil || wrong != nil {
		return since, 0, fail(Unexpected, "pages")
	}

	return since, page, nil
}

// words are the names of a list of the service, by id. When the credential may not see it, the ids
// stay where the names would be.
func words(ctx context.Context, s *Session, call *Call, records string, paging Paging, name func(record any) string) (map[string]string, error) {
	found := map[string]string{}
	_, err := s.Each(ctx, call, records, paging, "", func(_ any, list []any) (bool, error) {
		for _, one := range list {
			if text := name(one); text != "" {
				found[plain(At(one, "id"))] = text
			}
		}

		return true, nil
	})
	if err != nil && !Is(err, Forbidden) {
		return nil, err
	}

	return found, nil
}

// field reads one name, for words.
func field(path string) func(any) string {
	return func(record any) string { return plain(At(record, path)) }
}

// either is the first of the paths that has something.
func either(paths ...string) func(record, item any) any {
	return func(_, item any) any {
		for _, path := range paths {
			if plain(At(item, path)) != "" {
				return At(item, path)
			}
		}

		return nil
	}
}

// when gives a value only in the records that a rule takes.
func when(rule func(record, item any) any, path string) func(record, item any) any {
	return func(record, item any) any {
		if yes, _ := rule(record, item).(bool); !yes {
			return nil
		}

		return At(item, path)
	}
}
