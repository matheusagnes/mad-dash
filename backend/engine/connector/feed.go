package connector

import (
	"context"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"
)

// lister is a service that gives each table as a list of records, as most of them do.
type lister struct {
	spec     Spec
	who      func(ctx context.Context, s *Session) (*Identity, error)
	accounts func(ctx context.Context, s *Session) ([]Account, error)
	feeds    []feed
}

// feed is where the rows of a table come from.
type feed struct {
	Table
	// calls are the requests for the rows. More than one is for what the service does not list
	// together, and not for a table of changes, which goes on from a page.
	calls   func(s *Session, r *Request) []*Call
	records string
	paging  Paging
	// complete puts in a request what has to be asked for before it.
	complete func(ctx context.Context, s *Session, call *Call) error
	// changes takes the place of calls and paging in a list that is read by when its records changed.
	changes *changes
	// items gives the rows that are inside of a record. Without it, the record is the row.
	items func(ctx context.Context, s *Session, record any) ([]any, error)
	// made are the values that are at the end of no path, by column.
	made values
	// learn asks for what the records do not say, before they are read.
	learn func(ctx context.Context, s *Session, r *Request) (values, error)
}

// values work out a column from a record and the item inside of it, which may be the same.
type values map[string]func(record, item any) any

func (l *lister) Spec() *Spec {
	spec := l.spec

	return &spec
}

func (l *lister) Check(ctx context.Context, s *Session) (*Identity, error) { return l.who(ctx, s) }

func (l *lister) Accounts(ctx context.Context, s *Session) ([]Account, error) {
	return l.accounts(ctx, s)
}

func (l *lister) Tables(*Account) ([]Table, error) {
	tables := make([]Table, len(l.feeds))
	for i := range l.feeds {
		tables[i] = l.feeds[i].Table
	}

	return tables, nil
}

func (l *lister) Read(ctx context.Context, s *Session, r *Request, row func([]any) error) (*Next, error) {
	i := slices.IndexFunc(l.feeds, func(f feed) bool { return f.Name == r.Table.Name })
	if i < 0 {
		return nil, fail(Missing, "table")
	}

	return l.feeds[i].read(ctx, s, r, row)
}

func (f *feed) read(ctx context.Context, s *Session, r *Request, row func([]any) error) (*Next, error) {
	made := maps.Clone(f.made)
	if f.learn != nil {
		learned, err := f.learn(ctx, s, r)
		if err != nil {
			return nil, err
		}
		if made == nil {
			made = values{}
		}
		maps.Copy(made, learned)
	}
	mapper := &Mapper{Columns: r.Columns, Zone: r.Account.Zone()}
	if r.Table.Mode == Daily {
		mapper.Fixed = map[string]any{r.Table.Date: Day(r.Since)}
	}
	day := slices.IndexFunc(r.Columns, func(c Column) bool { return r.Table.Mode == Window && c.Name == r.Table.Date })
	each := func(record any) error {
		items, err := []any{record}, error(nil)
		if f.items != nil {
			if items, err = f.items(ctx, s, record); err != nil {
				return err
			}
		}
		for _, item := range items {
			cells, err := mapper.RowOf(func(c Column) any {
				if of := made[c.Name]; of != nil {
					mapper.saw(c.Name)

					return of(record, item)
				}
				path, from := c.From, item
				if path == "" {
					path = c.Name
				}
				if above, ok := strings.CutPrefix(path, "^"); ok {
					path, from = above, record
				}
				if holds(from, path) {
					mapper.saw(c.Name)
				}

				return At(from, path)
			})
			if err != nil {
				return err
			}
			if day >= 0 {
				if at, _ := cells[day].(string); at < Day(r.Since) || at >= Day(r.Until) {
					continue // of the edge, which the days beside it have
				}
			}
			if err := row(cells); err != nil {
				return err
			}
		}

		return nil
	}
	if f.changes != nil {
		next, err := f.changes.read(ctx, s, r, f.records, each)
		if err != nil {
			return nil, err
		}

		return &Next{Page: next, Missing: mapper.Missing()}, nil
	}
	next := ""
	for _, call := range f.calls(s, r) {
		if f.complete != nil {
			if err := f.complete(ctx, s, call); err != nil {
				return nil, err
			}
		}
		pages := 0
		at, err := s.Each(ctx, call, f.records, f.paging, r.Page, func(_ any, records []any) (bool, error) {
			for _, record := range records {
				if err := each(record); err != nil {
					return false, err
				}
			}
			pages++

			return r.Table.Mode != Changed || pages < pagesAtOnce, nil
		})
		if err != nil {
			return nil, err
		}
		next = at
	}

	return &Next{Page: next, Missing: mapper.Missing()}, nil
}

// holds tells whether a record has the first name of a path, even with nothing in it.
func holds(record any, path string) bool {
	first, _, _ := strings.Cut(path, ".")
	for name := range entriesOf(record) {
		if name == first {
			return true
		}
	}

	return false
}

// inside gives the list that each record has at a path.
func inside(path string) func(context.Context, *Session, any) ([]any, error) {
	return func(_ context.Context, _ *Session, record any) ([]any, error) {
		found, _ := At(record, path).([]any)

		return found, nil
	}
}

// ask makes the calls of a table with a single list, when the only question is what changed since then.
func ask(call func(s *Session, path string) *Call, path, since, format string, fixed url.Values) func(*Session, *Request) []*Call {
	return func(s *Session, r *Request) []*Call {
		one := call(s, path)
		one.Query = maps.Clone(fixed)
		if one.Query == nil {
			one.Query = url.Values{}
		}
		if since != "" && !r.Since.IsZero() {
			one.Query.Set(since, r.Since.UTC().Format(format))
		}

		return []*Call{one}
	}
}

// oneOf is true for the values given, and nothing for a record without one.
func oneOf(path string, wanted ...string) func(record, item any) any {
	return func(record, _ any) any {
		found := plain(At(record, path))
		if found == "" {
			return nil
		}

		return slices.Contains(wanted, found)
	}
}

// named writes a code of the service as one of its words, or as it came when it is a new one.
func named(path string, names map[string]string) func(record, item any) any {
	return func(_, item any) any {
		code := plain(At(item, path))
		if name, ok := names[code]; ok {
			return name
		}

		return At(item, path)
	}
}

// joined puts the names that a list has in one text.
func joined(path, name string) func(record, item any) any {
	return func(_, item any) any {
		list, _ := At(item, path).([]any)
		var names []string
		for _, one := range list {
			if name != "" {
				one = At(one, name)
			}
			if text := plain(one); text != "" {
				names = append(names, text)
			}
		}
		if names == nil {
			return nil
		}

		return strings.Join(names, ", ")
	}
}

// typed are the fields of a connection, by name: the secret ones are the ones that end so.
func typed(names ...string) []Field {
	fields := make([]Field, len(names))
	for i, name := range names {
		clean, secret := strings.CutSuffix(name, "!")
		fields[i] = Field{Name: clean, Required: true, Secret: secret}
	}

	return fields
}

// siteName takes the name of somebody at a service from the whole address, which is what
// people copy.
func siteName(text, domain string) string {
	text = strings.ToLower(strings.TrimSpace(text))
	if _, after, ok := strings.Cut(text, "://"); ok {
		text = after
	}
	text, _, _ = strings.Cut(text, "/")

	return url.PathEscape(strings.TrimSuffix(text, "."+domain))
}

// enter trades what the person typed for a token that lasts some hours.
func enter(address string, form func(s *Session) *Call) func(context.Context, *Session, time.Time) (*Tokens, error) {
	return func(ctx context.Context, s *Session, now time.Time) (*Tokens, error) {
		call := form(s)
		if call.URL == "" {
			call.URL = s.Base(address)
		}
		plainly := *s
		plainly.Renew, plainly.Wait = nil, nil
		answer, err := plainly.Ask(ctx, call)
		if Is(err, Rejected, Forbidden, Missing) {
			return nil, fail(Unauthorized, err.(*Failure).Reason)
		}
		if err != nil {
			return nil, err
		}

		return TokensFrom(answer, 0, now)
	}
}
